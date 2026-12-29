package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/chris-pasquali/bookkeeping-factory/internal/tfn"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
)

// Postgres is the pilot store. Provenance and approval rows are insert-only;
// the schema rejects UPDATE and DELETE.
type Postgres struct {
	pool *pgxpool.Pool
}

var (
	_ Store           = (*Postgres)(nil)
	_ tfn.AccessSink  = (*Postgres)(nil)
	_ tfn.CipherStore = (*Postgres)(nil)
)

func OpenPostgres(ctx context.Context, url, migrationsDir string) (*Postgres, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, err
	}
	p := &Postgres{pool: pool}
	if err := p.ApplyMigrations(ctx, migrationsDir); err != nil {
		pool.Close()
		return nil, err
	}
	if err := p.seedIfEmpty(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return p, nil
}

func (p *Postgres) Close() { p.pool.Close() }

func (p *Postgres) ApplyMigrations(ctx context.Context, dir string) error {
	if dir == "" {
		dir = "migrations"
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	for _, name := range names {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		if err := execScript(ctx, p.pool, string(b)); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}

func execScript(ctx context.Context, pool *pgxpool.Pool, sql string) error {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	return conn.Conn().PgConn().Exec(ctx, sql).Close()
}

func (p *Postgres) seedIfEmpty(ctx context.Context) error {
	var n int
	if err := p.pool.QueryRow(ctx, `SELECT count(*) FROM client`).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	const tenant = "01JBKFAC000000000000000001"
	const c1 = "01JBKFAC000000000000000101"
	const c2 = "01JBKFAC000000000000000102"
	if _, err := p.pool.Exec(ctx, `INSERT INTO tenant (id, name) VALUES ($1, $2)`, tenant, "Pilot practice"); err != nil {
		return err
	}
	clients := []domain.Client{
		{ID: c1, TenantID: tenant, Name: "Pilot Co Pty Ltd", ABN: "33102417032", EntityType: "company", GSTRegistered: true, ConsentRevID: "consent-1", Status: "active"},
		{ID: c2, TenantID: tenant, Name: "Second Entity Pty Ltd", ABN: "51824753556", EntityType: "company", GSTRegistered: true, ConsentRevID: "consent-2", Status: "active"},
	}
	for _, c := range clients {
		if _, err := p.pool.Exec(ctx, `
			INSERT INTO client (id, tenant_id, name, abn, entity_type, gst_registered, consent_rev_id, status)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
			c.ID, c.TenantID, c.Name, c.ABN, c.EntityType, c.GSTRegistered, c.ConsentRevID, c.Status); err != nil {
			return err
		}
	}
	now := time.Now().UTC()
	consents := []domain.ConsentRev{
		{ID: "consent-1", ClientID: c1, Providers: []string{"local-ollama", "au-cloud"}, Jurisdictions: []string{"au", "local"}, SignedBy: "Chris", SignedAt: now, ExpiresAt: now.Add(365 * 24 * time.Hour)},
		{ID: "consent-2", ClientID: c2, Providers: []string{"local-ollama"}, Jurisdictions: []string{"local"}, SignedBy: "Chris", SignedAt: now, ExpiresAt: now.Add(365 * 24 * time.Hour)},
	}
	for _, c := range consents {
		providers, _ := json.Marshal(c.Providers)
		juris, _ := json.Marshal(c.Jurisdictions)
		if _, err := p.pool.Exec(ctx, `
			INSERT INTO consent_rev (id, client_id, providers, jurisdictions, signed_by, signed_at, expires_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7)`,
			c.ID, c.ClientID, providers, juris, c.SignedBy, c.SignedAt, c.ExpiresAt); err != nil {
			return err
		}
	}
	accounts := []domain.Account{
		{Code: "400", Name: "Advertising", Active: true, AllowedTaxCodes: []string{"GST", "FRE", "BAS Excluded"}},
		{Code: "420", Name: "Consulting", Active: true, AllowedTaxCodes: []string{"GST", "FRE", "BAS Excluded"}},
		{Code: "453", Name: "Office Expenses", Active: true, AllowedTaxCodes: []string{"GST", "FRE", "BAS Excluded"}},
		{Code: "999", Name: "Suspense", Active: true, Gated: true, AllowedTaxCodes: []string{"GST"}},
	}
	for _, id := range []string{c1, c2} {
		if err := p.ReplaceAccounts(id, accounts); err != nil {
			return err
		}
	}
	return nil
}

func (p *Postgres) GetAccount(clientID, code string) (domain.Account, bool) {
	var a domain.Account
	err := p.pool.QueryRow(context.Background(), `
		SELECT code, name, active, gated, system_account, allowed_tax_codes
		FROM account_chart WHERE client_id=$1 AND code=$2`, clientID, code).
		Scan(&a.Code, &a.Name, &a.Active, &a.Gated, &a.SystemAccount, &a.AllowedTaxCodes)
	if err != nil {
		return domain.Account{}, false
	}
	return a, true
}

func (p *Postgres) ListAccounts(clientID string) []domain.Account {
	rows, err := p.pool.Query(context.Background(), `
		SELECT code, name, active, gated, system_account, allowed_tax_codes
		FROM account_chart WHERE client_id=$1 ORDER BY code`, clientID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []domain.Account
	for rows.Next() {
		var a domain.Account
		if err := rows.Scan(&a.Code, &a.Name, &a.Active, &a.Gated, &a.SystemAccount, &a.AllowedTaxCodes); err != nil {
			return out
		}
		out = append(out, a)
	}
	if out == nil {
		return []domain.Account{}
	}
	return out
}

func (p *Postgres) ReplaceAccounts(clientID string, accounts []domain.Account) error {
	ctx := context.Background()
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `DELETE FROM account_chart WHERE client_id=$1`, clientID); err != nil {
		return err
	}
	for _, a := range accounts {
		codes := a.AllowedTaxCodes
		if codes == nil {
			codes = []string{}
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO account_chart (client_id, code, name, active, gated, system_account, allowed_tax_codes)
			VALUES ($1,$2,$3,$4,$5,$6,$7)`,
			clientID, a.Code, a.Name, a.Active, a.Gated, a.SystemAccount, codes); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (p *Postgres) UpsertItem(item domain.Item) error {
	ctx := context.Background()
	if item.ID == "" {
		return errors.New("item id is required")
	}
	if item.CreatedAt.IsZero() {
		item.CreatedAt = time.Now().UTC()
	}
	caseID := item.CaseID
	if caseID == "" {
		caseID = "case:" + item.ID
	}
	if _, err := p.pool.Exec(ctx, `
		INSERT INTO "case" (id, client_id, case_type, status)
		VALUES ($1,$2,'ap_extraction','open')
		ON CONFLICT (id) DO NOTHING`, caseID, item.ClientID); err != nil {
		return err
	}
	extraction, err := json.Marshal(item.Extraction)
	if err != nil {
		return err
	}
	checks, err := json.Marshal(item.CheckResults)
	if err != nil {
		return err
	}
	var staged []byte
	if item.StagedBill != nil {
		staged, err = json.Marshal(item.StagedBill)
		if err != nil {
			return err
		}
	}
	kind := item.Kind
	if kind == "" {
		kind = "ap_invoice"
	}
	_, err = p.pool.Exec(ctx, `
		INSERT INTO item (
			id, case_id, client_id, kind, source_ref, source_text, extraction, check_results,
			status, confidence, amount_aud, account, tax_code, staged_ledger_id, staged_bill,
			decision_reason, decision_note, review_seconds, created_at
		) VALUES (
			$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19
		)
		ON CONFLICT (id) DO UPDATE SET
			case_id=EXCLUDED.case_id,
			status=EXCLUDED.status,
			source_ref=EXCLUDED.source_ref,
			source_text=EXCLUDED.source_text,
			extraction=EXCLUDED.extraction,
			check_results=EXCLUDED.check_results,
			confidence=EXCLUDED.confidence,
			amount_aud=EXCLUDED.amount_aud,
			account=EXCLUDED.account,
			tax_code=EXCLUDED.tax_code,
			staged_ledger_id=EXCLUDED.staged_ledger_id,
			staged_bill=EXCLUDED.staged_bill,
			decision_reason=EXCLUDED.decision_reason,
			decision_note=EXCLUDED.decision_note,
			review_seconds=EXCLUDED.review_seconds`,
		item.ID, caseID, item.ClientID, kind, item.SourceRef, item.SourceText,
		json.RawMessage(extraction), json.RawMessage(checks), item.Status, item.Confidence,
		item.Extraction.TotalIncGST.StringFixed(2), item.Extraction.AccountCode, item.Extraction.TaxCode,
		nullIfEmpty(item.StagedLedgerID), rawOrNil(staged), nullIfEmpty(item.DecisionReason), nullIfEmpty(item.DecisionNote),
		item.ReviewSeconds, item.CreatedAt)
	return err
}

func (p *Postgres) GetItem(id string) (domain.Item, bool) {
	rows, err := p.pool.Query(context.Background(), itemSelect()+` WHERE id=$1`, id)
	if err != nil {
		return domain.Item{}, false
	}
	defer rows.Close()
	if !rows.Next() {
		return domain.Item{}, false
	}
	it, err := scanItem(rows)
	if err != nil {
		return domain.Item{}, false
	}
	return it, true
}

func (p *Postgres) ListItems(clientID, status string) []domain.Item {
	q := itemSelect() + ` WHERE ($1='' OR client_id=$1) AND ($2='' OR status=$2) ORDER BY id`
	return p.listItems(q, clientID, status)
}

func (p *Postgres) ListAllItems() []domain.Item {
	return p.listItems(itemSelect() + ` ORDER BY id`)
}

func (p *Postgres) listItems(q string, args ...any) []domain.Item {
	rows, err := p.pool.Query(context.Background(), q, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []domain.Item
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			return out
		}
		out = append(out, it)
	}
	if out == nil {
		return []domain.Item{}
	}
	return out
}

func itemSelect() string {
	return `SELECT id, COALESCE(case_id,''), client_id, COALESCE(kind,''), COALESCE(source_ref,''),
		COALESCE(source_text,''), extraction, check_results, COALESCE(status,''), COALESCE(confidence,0)::float8,
		COALESCE(staged_ledger_id,''), staged_bill, COALESCE(decision_reason,''), COALESCE(decision_note,''),
		COALESCE(review_seconds,0)::float8, created_at FROM item`
}

type scannable interface {
	Scan(dest ...any) error
}

func scanItem(row scannable) (domain.Item, error) {
	var it domain.Item
	var extraction, checks, staged []byte
	if err := row.Scan(
		&it.ID, &it.CaseID, &it.ClientID, &it.Kind, &it.SourceRef, &it.SourceText,
		&extraction, &checks, &it.Status, &it.Confidence, &it.StagedLedgerID, &staged,
		&it.DecisionReason, &it.DecisionNote, &it.ReviewSeconds, &it.CreatedAt,
	); err != nil {
		return domain.Item{}, err
	}
	if len(extraction) > 0 {
		_ = json.Unmarshal(extraction, &it.Extraction)
	}
	if len(checks) > 0 {
		_ = json.Unmarshal(checks, &it.CheckResults)
	}
	if len(staged) > 0 && string(staged) != "null" {
		var bill domain.BillDraft
		if err := json.Unmarshal(staged, &bill); err == nil {
			it.StagedBill = &bill
		}
	}
	if strings.HasPrefix(it.CaseID, "case:") && it.CaseID == "case:"+it.ID {
		it.CaseID = ""
	}
	return it, nil
}

func (p *Postgres) AppendProvenance(itemID, clientID string, record map[string]any) (domain.ProvenanceRecord, error) {
	payload, err := json.Marshal(record)
	if err != nil {
		return domain.ProvenanceRecord{}, err
	}
	ctx := context.Background()
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return domain.ProvenanceRecord{}, err
	}
	defer tx.Rollback(ctx)
	var prev string
	err = tx.QueryRow(ctx, `SELECT hash FROM provenance WHERE client_id=$1 ORDER BY id DESC LIMIT 1`, clientID).Scan(&prev)
	if errors.Is(err, pgx.ErrNoRows) {
		prev = ""
		err = nil
	}
	if err != nil {
		return domain.ProvenanceRecord{}, err
	}
	sum := sha256.Sum256(append([]byte(prev), payload...))
	hash := hex.EncodeToString(sum[:])
	now := time.Now().UTC()
	if _, err := tx.Exec(ctx, `
		INSERT INTO provenance (item_id, client_id, record, prev_hash, hash, created_at)
		VALUES ($1,$2,$3,$4,$5,$6)`,
		itemID, clientID, json.RawMessage(payload), prev, hash, now); err != nil {
		return domain.ProvenanceRecord{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.ProvenanceRecord{}, err
	}
	return domain.ProvenanceRecord{ItemID: itemID, ClientID: clientID, Record: record, PrevHash: prev, Hash: hash, CreatedAt: now}, nil
}

func (p *Postgres) Provenance() []domain.ProvenanceRecord {
	return p.provenanceQuery(`SELECT item_id, client_id, record, COALESCE(prev_hash,''), hash, created_at FROM provenance ORDER BY id`)
}

func (p *Postgres) ProvenanceFor(itemID string) []domain.ProvenanceRecord {
	return p.provenanceQuery(`SELECT item_id, client_id, record, COALESCE(prev_hash,''), hash, created_at FROM provenance WHERE item_id=$1 ORDER BY id`, itemID)
}

func (p *Postgres) provenanceQuery(q string, args ...any) []domain.ProvenanceRecord {
	rows, err := p.pool.Query(context.Background(), q, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []domain.ProvenanceRecord
	for rows.Next() {
		var rec domain.ProvenanceRecord
		var raw []byte
		if err := rows.Scan(&rec.ItemID, &rec.ClientID, &raw, &rec.PrevHash, &rec.Hash, &rec.CreatedAt); err != nil {
			return out
		}
		_ = json.Unmarshal(raw, &rec.Record)
		out = append(out, rec)
	}
	if out == nil {
		return []domain.ProvenanceRecord{}
	}
	return out
}

func (p *Postgres) SaveApproval(a domain.ApprovalRecord) error {
	if a.ID == "" {
		return errors.New("approval id is required")
	}
	if a.ApprovedAt.IsZero() {
		a.ApprovedAt = time.Now().UTC()
	}
	ids, err := json.Marshal(a.ItemIDs)
	if err != nil {
		return err
	}
	var caseID any
	if a.CaseID != "" {
		caseID = a.CaseID
	}
	_, err = p.pool.Exec(context.Background(), `
		INSERT INTO approval (
			id, case_id, client_id, item_ids, approver_id, approver_role, tpb_registration,
			decision, note, rendered_payload_sha256, attested, approved_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
		ON CONFLICT (id) DO NOTHING`,
		a.ID, caseID, a.ClientID, json.RawMessage(ids), a.ApproverID, a.ApproverRole, nullIfEmpty(a.TPBRegistration),
		a.Decision, a.Note, a.RenderedPayloadSHA256, a.Attested, a.ApprovedAt)
	return err
}

func (p *Postgres) ListApprovals(clientID string) []domain.ApprovalRecord {
	rows, err := p.pool.Query(context.Background(), `
		SELECT id, client_id, COALESCE(case_id,''), item_ids, approver_id, COALESCE(approver_role,''),
			COALESCE(tpb_registration,''), decision, COALESCE(note,''), rendered_payload_sha256, attested, approved_at
		FROM approval WHERE ($1='' OR client_id=$1) ORDER BY id`, clientID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []domain.ApprovalRecord
	for rows.Next() {
		a, err := scanApproval(rows)
		if err != nil {
			return out
		}
		out = append(out, a)
	}
	if out == nil {
		return []domain.ApprovalRecord{}
	}
	return out
}

func (p *Postgres) LatestApproval(clientID string, itemIDs []string) (domain.ApprovalRecord, bool) {
	var found domain.ApprovalRecord
	ok := false
	for _, a := range p.ListApprovals(clientID) {
		if !sameIDSet(a.ItemIDs, itemIDs) {
			continue
		}
		if !ok || a.ApprovedAt.After(found.ApprovedAt) {
			found = a
			ok = true
		}
	}
	return found, ok
}

func scanApproval(row scannable) (domain.ApprovalRecord, error) {
	var a domain.ApprovalRecord
	var ids []byte
	if err := row.Scan(&a.ID, &a.ClientID, &a.CaseID, &ids, &a.ApproverID, &a.ApproverRole, &a.TPBRegistration, &a.Decision, &a.Note, &a.RenderedPayloadSHA256, &a.Attested, &a.ApprovedAt); err != nil {
		return domain.ApprovalRecord{}, err
	}
	_ = json.Unmarshal(ids, &a.ItemIDs)
	return a, nil
}

func (p *Postgres) RecordTiming(itemID, clientID, reviewerID string, seconds float64) error {
	ctx := context.Background()
	if reviewerID == "" {
		reviewerID = "operator"
	}
	if _, err := p.pool.Exec(ctx, `
		INSERT INTO review_timing (item_id, client_id, reviewer_id, seconds) VALUES ($1,$2,$3,$4)`,
		itemID, clientID, reviewerID, seconds); err != nil {
		return err
	}
	_, err := p.pool.Exec(ctx, `UPDATE item SET review_seconds=$2 WHERE id=$1`, itemID, seconds)
	return err
}

func (p *Postgres) Timings() []Timing {
	rows, err := p.pool.Query(context.Background(), `
		SELECT item_id, client_id, reviewer_id, seconds::float8, recorded_at FROM review_timing ORDER BY id`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []Timing
	for rows.Next() {
		var t Timing
		if err := rows.Scan(&t.ItemID, &t.ClientID, &t.ReviewerID, &t.Seconds, &t.At); err != nil {
			return out
		}
		out = append(out, t)
	}
	if out == nil {
		return []Timing{}
	}
	return out
}

func (p *Postgres) TextsForTFNScan() []string {
	ctx := context.Background()
	var texts []string
	rows, err := p.pool.Query(ctx, `SELECT COALESCE(source_text,''), COALESCE(source_ref,''), extraction::text, check_results::text FROM item`)
	if err == nil {
		for rows.Next() {
			var source, ref, extraction, checks string
			if err := rows.Scan(&source, &ref, &extraction, &checks); err == nil {
				texts = append(texts, source, ref, extraction, checks)
			}
		}
		rows.Close()
	}
	prows, err := p.pool.Query(ctx, `SELECT record::text FROM provenance`)
	if err == nil {
		for prows.Next() {
			var rec string
			if err := prows.Scan(&rec); err == nil {
				texts = append(texts, rec)
			}
		}
		prows.Close()
	}
	return texts
}

func (p *Postgres) Client(id string) (domain.Client, bool) {
	var c domain.Client
	var consent *string
	err := p.pool.QueryRow(context.Background(), `
		SELECT id, tenant_id, name, COALESCE(abn,''), entity_type, gst_registered, COALESCE(gst_cycle,'quarterly'), COALESCE(gst_basis,'accrual'), consent_rev_id, status
		FROM client WHERE id=$1`, id).Scan(&c.ID, &c.TenantID, &c.Name, &c.ABN, &c.EntityType, &c.GSTRegistered, &c.GSTCycle, &c.GSTBasis, &consent, &c.Status)
	if err != nil {
		return domain.Client{}, false
	}
	if consent != nil {
		c.ConsentRevID = *consent
	}
	return c, true
}

func (p *Postgres) ListClients() []domain.Client {
	rows, err := p.pool.Query(context.Background(), `
		SELECT id, tenant_id, name, COALESCE(abn,''), entity_type, gst_registered, COALESCE(gst_cycle,'quarterly'), COALESCE(gst_basis,'accrual'), consent_rev_id, status
		FROM client ORDER BY id`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []domain.Client
	for rows.Next() {
		var c domain.Client
		var consent *string
		if err := rows.Scan(&c.ID, &c.TenantID, &c.Name, &c.ABN, &c.EntityType, &c.GSTRegistered, &c.GSTCycle, &c.GSTBasis, &consent, &c.Status); err != nil {
			return out
		}
		if consent != nil {
			c.ConsentRevID = *consent
		}
		out = append(out, c)
	}
	if out == nil {
		return []domain.Client{}
	}
	return out
}

func (p *Postgres) ActiveConsent(clientID string, at time.Time) (domain.ConsentRev, bool) {
	var c domain.ConsentRev
	var providers, juris []byte
	err := p.pool.QueryRow(context.Background(), `
		SELECT id, client_id, providers, jurisdictions, cross_client_opt_in, COALESCE(signed_by,''), signed_at, expires_at
		FROM consent_rev
		WHERE client_id=$1 AND (expires_at IS NULL OR expires_at > $2)
		ORDER BY signed_at DESC NULLS LAST
		LIMIT 1`, clientID, at).Scan(&c.ID, &c.ClientID, &providers, &juris, &c.CrossClientOptIn, &c.SignedBy, &c.SignedAt, &c.ExpiresAt)
	if err != nil {
		return domain.ConsentRev{}, false
	}
	_ = json.Unmarshal(providers, &c.Providers)
	_ = json.Unmarshal(juris, &c.Jurisdictions)
	return c, true
}

func (p *Postgres) RecordSensitiveAccess(token, accessor, purpose string) error {
	if accessor == "" {
		accessor = "system"
	}
	if purpose == "" {
		purpose = "reveal"
	}
	_, err := p.pool.Exec(context.Background(), `
		INSERT INTO tfn_access_log (token, accessor, purpose) VALUES ($1,$2,$3)`, token, accessor, purpose)
	return err
}

func (p *Postgres) StoreCiphertext(token string, ciphertext []byte, keyID string) error {
	_, err := p.pool.Exec(context.Background(), `
		INSERT INTO tfn_vault (token, ciphertext, key_id) VALUES ($1,$2,$3)
		ON CONFLICT (token) DO NOTHING`, token, ciphertext, keyID)
	return err
}

func (p *Postgres) LoadCiphertexts(ctx context.Context) (map[string][]byte, error) {
	rows, err := p.pool.Query(ctx, `SELECT token, ciphertext FROM tfn_vault`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]byte{}
	for rows.Next() {
		var token string
		var ct []byte
		if err := rows.Scan(&token, &ct); err != nil {
			return nil, err
		}
		out[token] = ct
	}
	return out, rows.Err()
}

func (p *Postgres) ListSuppliers(clientID string) []domain.SupplierMaster {
	if clientID == "" {
		return []domain.SupplierMaster{}
	}
	rows, err := p.pool.Query(context.Background(), `
		SELECT name, supplier_abn, bsb_token, account_token, typical_amount::text, payment_count
		FROM supplier_master WHERE client_id=$1 ORDER BY name`, clientID)
	if err != nil {
		return []domain.SupplierMaster{}
	}
	defer rows.Close()
	out := []domain.SupplierMaster{}
	for rows.Next() {
		var s domain.SupplierMaster
		var typical string
		if err := rows.Scan(&s.Name, &s.ABN, &s.BSBToken, &s.AccountToken, &typical, &s.PaymentCount); err != nil {
			return out
		}
		s.ClientID = clientID
		s.TypicalAmount, _ = decimal.NewFromString(typical)
		out = append(out, s)
	}
	return out
}

func (p *Postgres) UpsertSupplier(s domain.SupplierMaster) error {
	if s.ClientID == "" {
		return errors.New("supplier client_id is required")
	}
	abn := domain.NormaliseABN(s.ABN)
	if abn == "" {
		return errors.New("supplier abn is required")
	}
	_, err := p.pool.Exec(context.Background(), `
		INSERT INTO supplier_master (client_id, supplier_abn, name, bsb_token, account_token, typical_amount, payment_count)
		VALUES ($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (client_id, supplier_abn) DO UPDATE SET
			name = EXCLUDED.name,
			bsb_token = EXCLUDED.bsb_token,
			account_token = EXCLUDED.account_token,
			typical_amount = EXCLUDED.typical_amount,
			payment_count = EXCLUDED.payment_count,
			updated_at = now()`,
		s.ClientID, abn, s.Name, s.BSBToken, s.AccountToken, s.TypicalAmount.StringFixed(2), s.PaymentCount)
	return err
}

func (p *Postgres) ListSupplierPayments(clientID string) []domain.SupplierPayment {
	if clientID == "" {
		return []domain.SupplierPayment{}
	}
	rows, err := p.pool.Query(context.Background(), `
		SELECT supplier_name, supplier_abn, invoice_number, amount::text, issue_date, bsb_token, account_token
		FROM supplier_payment WHERE client_id=$1 ORDER BY issue_date, invoice_number`, clientID)
	if err != nil {
		return []domain.SupplierPayment{}
	}
	defer rows.Close()
	out := []domain.SupplierPayment{}
	for rows.Next() {
		var pay domain.SupplierPayment
		var amount string
		if err := rows.Scan(&pay.SupplierName, &pay.SupplierABN, &pay.InvoiceNumber, &amount, &pay.IssueDate, &pay.BSBToken, &pay.AccountToken); err != nil {
			return out
		}
		pay.ClientID = clientID
		pay.Amount, _ = decimal.NewFromString(amount)
		out = append(out, pay)
	}
	return out
}

func (p *Postgres) AddSupplierPayment(pay domain.SupplierPayment) error {
	if pay.ClientID == "" {
		return errors.New("payment client_id is required")
	}
	_, err := p.pool.Exec(context.Background(), `
		INSERT INTO supplier_payment (client_id, supplier_abn, supplier_name, invoice_number, amount, issue_date, bsb_token, account_token)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		pay.ClientID, domain.NormaliseABN(pay.SupplierABN), pay.SupplierName, pay.InvoiceNumber,
		pay.Amount.StringFixed(2), pay.IssueDate, pay.BSBToken, pay.AccountToken)
	return err
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func rawOrNil(b []byte) any {
	if len(b) == 0 {
		return nil
	}
	return json.RawMessage(b)
}
