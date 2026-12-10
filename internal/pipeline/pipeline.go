package pipeline

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/chris-pasquali/bookkeeping-factory/internal/checks"
	"github.com/chris-pasquali/bookkeeping-factory/internal/connectors/xero"
	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/chris-pasquali/bookkeeping-factory/internal/extract"
	"github.com/chris-pasquali/bookkeeping-factory/internal/orchestrator"
	"github.com/chris-pasquali/bookkeeping-factory/internal/store"
	"github.com/chris-pasquali/bookkeeping-factory/internal/tfn"
	"github.com/oklog/ulid/v2"
	"github.com/shopspring/decimal"
)

// HTTPStatusError is a client error with an HTTP status. The API maps it
// onto the response; other errors stay 500.
type HTTPStatusError struct {
	Status  int
	Message string
}

func (e *HTTPStatusError) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

func statusErr(status int, msg string) error {
	return &HTTPStatusError{Status: status, Message: msg}
}

// FieldEdit is a reviewer recode. Nil fields are left unchanged.
type FieldEdit struct {
	AccountCode     *string `json:"account_code"`
	TaxCode         *string `json:"tax_code"`
	SupplierName    *string `json:"supplier_name"`
	SupplierABN     *string `json:"supplier_abn"`
	InvoiceNumber   *string `json:"invoice_number"`
	IssueDate       *string `json:"issue_date"`
	Description     *string `json:"description"`
	BuyerName       *string `json:"buyer_name"`
	BuyerABN        *string `json:"buyer_abn"`
	LineAmountExGST *string `json:"line_amount_ex_gst"`
	GSTAmount       *string `json:"gst_amount"`
	TotalIncGST     *string `json:"total_inc_gst"`
	Reason          string  `json:"reason"`
	ReviewerID      string  `json:"reviewer_id"`
}

// ReviewDecision is a reject, defer, or client-query action.
type ReviewDecision struct {
	Kind       string `json:"decision"`
	Reason     string `json:"reason"`
	Note       string `json:"note"`
	ReviewerID string `json:"reviewer_id"`
}

// AP processes documents → tokenise → extract → checks → review queue.
type AP struct {
	Store             store.Store
	Extractor         extract.Extractor
	Checks            *checks.Engine
	ABN               checks.ABNLookup
	Xero              xero.Connector
	Vault             *tfn.Vault
	ReviewerTPB       string
	ApprovalThreshold decimal.Decimal
}

func (p *AP) IngestDocument(ctx context.Context, clientID, caseID string, doc extract.Document) (domain.Item, error) {
	if _, ok := p.Store.Client(clientID); !ok {
		return domain.Item{}, statusErr(400, "unknown client_id")
	}
	sourceSum := sha256.Sum256([]byte(doc.Text))
	tok, err := tfn.Tokenise(doc.Text, p.Vault)
	if err != nil {
		return domain.Item{}, err
	}
	doc.Text = tok.Text
	doc.ClientID = clientID

	inv, err := p.Extractor.Extract(ctx, doc)
	if err != nil {
		return domain.Item{}, err
	}

	item := domain.Item{
		ID:         ulid.Make().String(),
		CaseID:     caseID,
		ClientID:   clientID,
		Kind:       "ap_invoice",
		SourceRef:  doc.Path,
		SourceText: doc.Text,
		Extraction: inv,
		Confidence: inv.Confidence,
		CreatedAt:  time.Now().UTC(),
	}
	item.CheckResults = p.runChecks(item)
	if checks.AnyBlocking(item.CheckResults) {
		item.Status = "blocked"
	} else {
		item.Status = "pending_review"
	}
	if err := p.Store.UpsertItem(item); err != nil {
		return domain.Item{}, err
	}

	if _, err := p.Store.AppendProvenance(item.ID, clientID, map[string]any{
		"event":         "ingest_extract_checks",
		"extractor":     p.Extractor.Name(),
		"tfn_tokens":    tok.Tokens,
		"check_results": item.CheckResults,
		"extraction":    inv,
		"source_ref":    doc.Path,
		"source_sha256": hex.EncodeToString(sourceSum[:]),
		"status":        item.Status,
	}); err != nil {
		return domain.Item{}, err
	}
	return item, nil
}

func (p *AP) ProcessItems(ctx context.Context, clientID string, itemIDs []string) (orchestrator.RunResult, error) {
	res := orchestrator.RunResult{Status: "awaiting_review"}
	for _, id := range itemIDs {
		it, ok := p.Store.GetItem(id)
		if !ok {
			continue
		}
		if it.BlocksStaging() {
			res.Blocked = append(res.Blocked, id)
		} else {
			res.PendingReview = append(res.PendingReview, id)
		}
	}
	return res, nil
}

// BatchApprove stages DRAFT bills for a single client's pending items.
// Blocked, missing, or cross-client items are rejected and no approval is
// recorded. A repeat of an already-staged batch returns the existing approval
// and does not create another draft bill.
func (p *AP) BatchApprove(ctx context.Context, clientID, approverID string, itemIDs []string, note string) (domain.ApprovalRecord, error) {
	if len(itemIDs) == 0 {
		return domain.ApprovalRecord{}, statusErr(400, "no items to approve")
	}
	if _, ok := p.Store.Client(clientID); !ok {
		return domain.ApprovalRecord{}, statusErr(400, "unknown client_id")
	}
	items, stagedN, err := p.loadApprovalItems(clientID, itemIDs)
	if err != nil {
		return domain.ApprovalRecord{}, err
	}
	if stagedN == len(items) {
		if rec, ok := p.Store.LatestApproval(clientID, itemIDs); ok && rec.Decision == "approve" {
			return rec, nil
		}
		return domain.ApprovalRecord{}, statusErr(409, "items are already staged")
	}
	if stagedN > 0 {
		if rec, ok := p.Store.LatestApproval(clientID, itemIDs); ok && rec.Decision == "approve" {
			return p.stageAll(ctx, rec, items)
		}
		return domain.ApprovalRecord{}, statusErr(409, "batch mixes already-staged items with items still awaiting approval")
	}

	for i := range items {
		results := p.runChecks(items[i])
		items[i].CheckResults = results
		if checks.AnyBlocking(results) {
			items[i].Status = "blocked"
			if err := p.Store.UpsertItem(items[i]); err != nil {
				return domain.ApprovalRecord{}, err
			}
			if _, err := p.Store.AppendProvenance(items[i].ID, clientID, map[string]any{
				"event":         "approve_rejected",
				"reason":        "blocked",
				"check_results": results,
			}); err != nil {
				return domain.ApprovalRecord{}, err
			}
			return domain.ApprovalRecord{}, statusErr(400, fmt.Sprintf("item %s is blocked and cannot be approved: %s", items[i].ID, blockReason(items[i])))
		}
		if err := p.Store.UpsertItem(items[i]); err != nil {
			return domain.ApprovalRecord{}, err
		}
	}

	if approverID == "" {
		approverID = "operator"
	}
	approval := domain.ApprovalRecord{
		ID:              ulid.Make().String(),
		ClientID:        clientID,
		CaseID:          sharedCaseID(items),
		ItemIDs:         append([]string{}, itemIDs...),
		ApproverID:      approverID,
		ApproverRole:    "bookkeeper",
		TPBRegistration: p.ReviewerTPB,
		Decision:        "approve",
		Note:            note,
		Attested:        true,
		ApprovedAt:      time.Now().UTC(),
	}
	sum, err := p.attestDerivations(items, approval.ID)
	if err != nil {
		return domain.ApprovalRecord{}, err
	}
	approval.RenderedPayloadSHA256 = sum
	if err := p.Store.SaveApproval(approval); err != nil {
		return domain.ApprovalRecord{}, err
	}
	return p.stageAll(ctx, approval, items)
}

// Recode applies reviewer edits and re-runs the Checks Engine.
func (p *AP) Recode(ctx context.Context, itemID string, edit FieldEdit) (domain.Item, error) {
	if strings.TrimSpace(edit.Reason) == "" {
		return domain.Item{}, statusErr(400, "reason is required to recode")
	}
	it, ok := p.Store.GetItem(itemID)
	if !ok {
		return domain.Item{}, statusErr(404, "item not found")
	}
	if it.Status == "staged" || it.Status == "approved" {
		return domain.Item{}, statusErr(409, "staged items cannot be recoded")
	}
	before := it.Extraction
	if err := applyEdit(&it.Extraction, edit); err != nil {
		return domain.Item{}, statusErr(400, err.Error())
	}
	it.CheckResults = p.runChecks(it)
	if checks.AnyBlocking(it.CheckResults) {
		it.Status = "blocked"
	} else {
		it.Status = "pending_review"
	}
	it.DecisionReason = strings.TrimSpace(edit.Reason)
	if err := p.Store.UpsertItem(it); err != nil {
		return domain.Item{}, err
	}
	if _, err := p.Store.AppendProvenance(it.ID, it.ClientID, map[string]any{
		"event":         "recode",
		"reason":        it.DecisionReason,
		"reviewer_id":   edit.ReviewerID,
		"before":        before,
		"after":         it.Extraction,
		"status":        it.Status,
		"check_results": it.CheckResults,
	}); err != nil {
		return domain.Item{}, err
	}
	return it, nil
}

// OverrideFraud approves one bill that is blocked only by fraud checks.
// It requires a reason and an attestation, records both on the audit trail,
// then stages a draft. It does not pay, lodge, or finalise.
func (p *AP) OverrideFraud(ctx context.Context, itemID, approverID, reason, note string, attested bool) (domain.ApprovalRecord, error) {
	if !attested {
		return domain.ApprovalRecord{}, statusErr(400, "attestation is required to override a fraud flag")
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return domain.ApprovalRecord{}, statusErr(400, "a reason is required to override a fraud flag")
	}
	it, ok := p.Store.GetItem(itemID)
	if !ok {
		return domain.ApprovalRecord{}, statusErr(404, "item not found")
	}
	if it.Status == "staged" || it.Status == "approved" {
		return domain.ApprovalRecord{}, statusErr(409, "item is already staged")
	}
	results := p.runChecks(it)
	it.CheckResults = results
	var fraudIDs []string
	var other []string
	for _, c := range results {
		if !c.Blocks() {
			continue
		}
		if strings.HasPrefix(c.CheckID, "CHK-FRAUD-") {
			fraudIDs = append(fraudIDs, c.CheckID)
			continue
		}
		other = append(other, c.CheckID)
	}
	if len(fraudIDs) == 0 {
		return domain.ApprovalRecord{}, statusErr(400, "item has no blocking fraud flag to override")
	}
	if len(other) > 0 {
		return domain.ApprovalRecord{}, statusErr(400, "other checks still block this item: "+strings.Join(other, ", "))
	}
	if err := p.Store.UpsertItem(it); err != nil {
		return domain.ApprovalRecord{}, err
	}
	if approverID == "" {
		approverID = "operator"
	}
	note = strings.TrimSpace(note)
	approval := domain.ApprovalRecord{
		ID:              ulid.Make().String(),
		ClientID:        it.ClientID,
		CaseID:          it.CaseID,
		ItemIDs:         []string{it.ID},
		ApproverID:      approverID,
		ApproverRole:    "bookkeeper",
		TPBRegistration: p.ReviewerTPB,
		Decision:        "fraud_override",
		Note:            note,
		Reason:          reason,
		Attested:        true,
		ApprovedAt:      time.Now().UTC(),
	}
	sum, err := p.attestDerivations([]domain.Item{it}, approval.ID)
	if err != nil {
		return domain.ApprovalRecord{}, err
	}
	approval.RenderedPayloadSHA256 = sum
	if err := p.Store.SaveApproval(approval); err != nil {
		return domain.ApprovalRecord{}, err
	}
	it.DecisionReason = reason
	it.DecisionNote = note
	if err := p.Store.UpsertItem(it); err != nil {
		return domain.ApprovalRecord{}, err
	}
	if _, err := p.Store.AppendProvenance(it.ID, it.ClientID, map[string]any{
		"event":       "fraud_override",
		"decision":    "fraud_override",
		"reason":      reason,
		"note":        note,
		"attested":    true,
		"reviewer_id": approverID,
		"checks":      fraudIDs,
		"approval":    approval.ID,
	}); err != nil {
		return domain.ApprovalRecord{}, err
	}
	return p.stageAll(ctx, approval, []domain.Item{it})
}

// Decide records reject, defer, or query-client. It does not stage a bill.
func (p *AP) Decide(ctx context.Context, itemID string, decision ReviewDecision) (domain.Item, error) {
	var status string
	switch decision.Kind {
	case "reject":
		status = "rejected"
	case "defer":
		status = "deferred"
	case "query":
		status = "awaiting_client"
	default:
		return domain.Item{}, statusErr(400, "decision must be reject, defer, or query")
	}
	if strings.TrimSpace(decision.Reason) == "" {
		return domain.Item{}, statusErr(400, "reason is required")
	}
	it, ok := p.Store.GetItem(itemID)
	if !ok {
		return domain.Item{}, statusErr(404, "item not found")
	}
	if it.Status == "staged" || it.Status == "approved" {
		return domain.Item{}, statusErr(409, "staged items cannot be changed with this action")
	}
	reviewer := decision.ReviewerID
	if reviewer == "" {
		reviewer = "operator"
	}
	it.Status = status
	it.DecisionReason = strings.TrimSpace(decision.Reason)
	it.DecisionNote = strings.TrimSpace(decision.Note)
	approval := domain.ApprovalRecord{
		ID:              ulid.Make().String(),
		ClientID:        it.ClientID,
		CaseID:          it.CaseID,
		ItemIDs:         []string{it.ID},
		ApproverID:      reviewer,
		ApproverRole:    "bookkeeper",
		TPBRegistration: p.ReviewerTPB,
		Decision:        decision.Kind,
		Note:            it.DecisionNote,
		Attested:        true,
		ApprovedAt:      time.Now().UTC(),
	}
	sum, err := p.attestDerivations([]domain.Item{it}, approval.ID)
	if err != nil {
		return domain.Item{}, err
	}
	approval.RenderedPayloadSHA256 = sum
	if err := p.Store.SaveApproval(approval); err != nil {
		return domain.Item{}, err
	}
	if err := p.Store.UpsertItem(it); err != nil {
		return domain.Item{}, err
	}
	if _, err := p.Store.AppendProvenance(it.ID, it.ClientID, map[string]any{
		"event":       "review_decision",
		"decision":    decision.Kind,
		"reason":      it.DecisionReason,
		"note":        it.DecisionNote,
		"reviewer_id": reviewer,
		"approval":    approval.ID,
		"status":      it.Status,
	}); err != nil {
		return domain.Item{}, err
	}
	return it, nil
}

func (p *AP) loadApprovalItems(clientID string, itemIDs []string) ([]domain.Item, int, error) {
	items := make([]domain.Item, 0, len(itemIDs))
	seen := map[string]struct{}{}
	stagedN := 0
	for _, id := range itemIDs {
		if _, dup := seen[id]; dup {
			return nil, 0, statusErr(400, "duplicate item id in batch: "+id)
		}
		seen[id] = struct{}{}
		it, ok := p.Store.GetItem(id)
		if !ok {
			return nil, 0, statusErr(400, "item not found: "+id)
		}
		if it.ClientID != clientID {
			return nil, 0, statusErr(400, fmt.Sprintf("item %s belongs to client %s, not %s", id, it.ClientID, clientID))
		}
		switch it.Status {
		case "pending_review":
		case "staged", "approved":
			stagedN++
		case "blocked":
			return nil, 0, statusErr(400, fmt.Sprintf("item %s is blocked and cannot be approved: %s", id, blockReason(it)))
		default:
			return nil, 0, statusErr(400, fmt.Sprintf("item %s has status %s and cannot be approved", id, it.Status))
		}
		items = append(items, it)
	}
	return items, stagedN, nil
}

func (p *AP) stageAll(ctx context.Context, approval domain.ApprovalRecord, items []domain.Item) (domain.ApprovalRecord, error) {
	for _, it := range items {
		cur, ok := p.Store.GetItem(it.ID)
		if !ok {
			return approval, statusErr(400, "item not found: "+it.ID)
		}
		if cur.Status == "staged" || cur.Status == "approved" {
			continue
		}
		draft := domain.BillDraft{
			ContactName:   cur.Extraction.SupplierName,
			ContactABN:    cur.Extraction.SupplierABN,
			InvoiceNumber: cur.Extraction.InvoiceNumber,
			Date:          cur.Extraction.IssueDate,
			LineAmount:    cur.Extraction.LineAmountExGST,
			GSTAmount:     cur.Extraction.GSTAmount,
			Total:         cur.Extraction.TotalIncGST,
			AccountCode:   cur.Extraction.AccountCode,
			TaxType:       cur.Extraction.TaxCode,
			Description:   cur.Extraction.Description,
			Status:        "DRAFT",
			PDFPath:       cur.SourceRef,
		}
		ref, err := p.Xero.StageDraftBill(ctx, draft, approval)
		if err != nil {
			return approval, err
		}
		bill := draft
		cur.Status = "staged"
		cur.StagedLedgerID = ref.LedgerID
		cur.StagedBill = &bill
		if err := p.Store.UpsertItem(cur); err != nil {
			return approval, err
		}
		if cur.SourceRef != "" {
			if err := p.Xero.AttachPDF(ctx, ref, cur.SourceRef); err != nil {
				_, _ = p.Store.AppendProvenance(cur.ID, cur.ClientID, map[string]any{
					"event":      "stage_draft_bill",
					"staged_ref": ref.LedgerID,
					"approval":   approval.ID,
					"attach_err": err.Error(),
				})
				return approval, err
			}
		}
		if _, err := p.Store.AppendProvenance(cur.ID, cur.ClientID, map[string]any{
			"event":      "stage_draft_bill",
			"staged_ref": ref.LedgerID,
			"approval":   approval.ID,
			"status":     "DRAFT",
		}); err != nil {
			return approval, err
		}
	}
	return approval, nil
}

func (p *AP) runChecks(it domain.Item) []domain.CheckResult {
	return p.Checks.RunAll(p.ContextFor(it, p.priorBills(it.ClientID, it.ID), time.Time{}))
}

// ContextFor builds the deterministic check inputs for one item.
// priors replace the queue priors when the caller already has them (the scorecard).
// Supplier master and payment history always come from this item's client only.
func (p *AP) ContextFor(it domain.Item, priors []checks.PriorBill, now time.Time) checks.Context {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	bsb, acct := tfn.ExtractBankTokens(it.SourceText)
	return checks.Context{
		Invoice:           it.Extraction,
		ClientID:          it.ClientID,
		ABN:               p.ABN,
		Chart:             chartAdapter{p.Store},
		PriorBills:        priors,
		History:           p.paymentHistory(it.ClientID),
		Suppliers:         p.supplierRefs(it.ClientID),
		SourceText:        it.SourceText,
		BankBSBToken:      bsb,
		BankAccountToken:  acct,
		ApprovalThreshold: p.approvalThreshold(),
		Now:               now,
	}
}

func (p *AP) approvalThreshold() decimal.Decimal {
	if p.ApprovalThreshold.IsPositive() {
		return p.ApprovalThreshold
	}
	return decimal.NewFromInt(1000)
}

func (p *AP) supplierRefs(clientID string) []checks.SupplierRef {
	rows := p.Store.ListSuppliers(clientID)
	out := make([]checks.SupplierRef, 0, len(rows))
	for _, s := range rows {
		out = append(out, checks.SupplierRef{
			Name:          s.Name,
			ABN:           s.ABN,
			BSBToken:      s.BSBToken,
			AccountToken:  s.AccountToken,
			TypicalAmount: s.TypicalAmount,
			PaymentCount:  s.PaymentCount,
		})
	}
	return out
}

func (p *AP) paymentHistory(clientID string) []checks.PriorBill {
	rows := p.Store.ListSupplierPayments(clientID)
	out := make([]checks.PriorBill, 0, len(rows))
	for _, pay := range rows {
		out = append(out, checks.PriorBill{
			SupplierABN:   pay.SupplierABN,
			SupplierName:  pay.SupplierName,
			InvoiceNumber: pay.InvoiceNumber,
			Amount:        pay.Amount,
			IssueDate:     pay.IssueDate,
			BSBToken:      pay.BSBToken,
			AccountToken:  pay.AccountToken,
		})
	}
	return out
}

func (p *AP) priorBills(clientID, excludeID string) []checks.PriorBill {
	var out []checks.PriorBill
	for _, it := range p.Store.ListItems(clientID, "") {
		if it.ID == excludeID {
			continue
		}
		switch it.Status {
		case "staged", "approved", "pending_review":
		default:
			continue
		}
		d, err := time.Parse("2006-01-02", it.Extraction.IssueDate)
		if err != nil {
			continue
		}
		amount := it.Extraction.TotalIncGST
		if amount.IsZero() {
			amount = it.Extraction.LineAmountExGST.Add(it.Extraction.GSTAmount)
		}
		bsb, acct := tfn.ExtractBankTokens(it.SourceText)
		out = append(out, checks.PriorBill{
			SupplierABN:   it.Extraction.SupplierABN,
			SupplierName:  it.Extraction.SupplierName,
			InvoiceNumber: it.Extraction.InvoiceNumber,
			Amount:        amount,
			IssueDate:     d,
			BSBToken:      bsb,
			AccountToken:  acct,
		})
	}
	return out
}

func applyEdit(inv *domain.ExtractedInvoice, edit FieldEdit) error {
	set := func(dst *string, src *string) {
		if src != nil {
			*dst = strings.TrimSpace(*src)
		}
	}
	set(&inv.AccountCode, edit.AccountCode)
	set(&inv.TaxCode, edit.TaxCode)
	set(&inv.SupplierName, edit.SupplierName)
	set(&inv.SupplierABN, edit.SupplierABN)
	set(&inv.InvoiceNumber, edit.InvoiceNumber)
	set(&inv.IssueDate, edit.IssueDate)
	set(&inv.Description, edit.Description)
	set(&inv.BuyerName, edit.BuyerName)
	set(&inv.BuyerABN, edit.BuyerABN)
	if err := setDec(&inv.LineAmountExGST, edit.LineAmountExGST); err != nil {
		return fmt.Errorf("line_amount_ex_gst: %w", err)
	}
	if err := setDec(&inv.GSTAmount, edit.GSTAmount); err != nil {
		return fmt.Errorf("gst_amount: %w", err)
	}
	if err := setDec(&inv.TotalIncGST, edit.TotalIncGST); err != nil {
		return fmt.Errorf("total_inc_gst: %w", err)
	}
	return nil
}

func setDec(dst *decimal.Decimal, raw *string) error {
	if raw == nil {
		return nil
	}
	d, err := decimal.NewFromString(strings.TrimSpace(*raw))
	if err != nil {
		return fmt.Errorf("invalid amount %q", *raw)
	}
	*dst = d
	return nil
}

// Derivations is the checked view for one item.
// edit, when set, previews unsaved amount and tax-code changes and does not store them.
func (p *AP) Derivations(itemID string, edit *FieldEdit) (checks.DerivationView, error) {
	it, ok := p.Store.GetItem(itemID)
	if !ok {
		return checks.DerivationView{}, statusErr(404, "item not found")
	}
	if edit != nil {
		if err := applyEdit(&it.Extraction, *edit); err != nil {
			return checks.DerivationView{}, statusErr(400, err.Error())
		}
	}
	return checks.Derive(it.ID, p.ContextFor(it, p.priorBills(it.ClientID, it.ID), time.Time{})), nil
}

// attestDerivations writes the rendered derivation into provenance and returns
// the approval hash, which covers that same text.
func (p *AP) attestDerivations(items []domain.Item, approvalID string) (string, error) {
	rendered := make(map[string]string, len(items))
	cp := append([]domain.Item(nil), items...)
	sort.Slice(cp, func(i, j int) bool { return cp[i].ID < cp[j].ID })
	for _, it := range cp {
		view := checks.Derive(it.ID, p.ContextFor(it, p.priorBills(it.ClientID, it.ID), time.Time{}))
		rendered[it.ID] = view.Rendered
		if _, err := p.Store.AppendProvenance(it.ID, it.ClientID, map[string]any{
			"event":             "derivation_attested",
			"approval":          approvalID,
			"derivation_sha256": view.SHA256,
			"rendered":          view.Rendered,
		}); err != nil {
			return "", err
		}
	}
	return renderedPayloadHash(items, rendered)
}

// renderedPayloadHash covers the extraction, the check results, and the
// rendered derivation the reviewer was shown.
func renderedPayloadHash(items []domain.Item, rendered map[string]string) (string, error) {
	type renderedItem struct {
		ID           string                  `json:"id"`
		ClientID     string                  `json:"client_id"`
		Status       string                  `json:"status"`
		SourceRef    string                  `json:"source_ref"`
		Extraction   domain.ExtractedInvoice `json:"extraction"`
		CheckResults []domain.CheckResult    `json:"check_results"`
		Derivation   string                  `json:"derivation"`
	}
	cp := append([]domain.Item(nil), items...)
	sort.Slice(cp, func(i, j int) bool { return cp[i].ID < cp[j].ID })
	views := make([]renderedItem, len(cp))
	for i, it := range cp {
		views[i] = renderedItem{
			ID:           it.ID,
			ClientID:     it.ClientID,
			Status:       it.Status,
			SourceRef:    it.SourceRef,
			Extraction:   it.Extraction,
			CheckResults: it.CheckResults,
			Derivation:   rendered[it.ID],
		}
	}
	payload, err := json.Marshal(views)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:]), nil
}

func sharedCaseID(items []domain.Item) string {
	if len(items) == 0 {
		return ""
	}
	id := items[0].CaseID
	for _, it := range items[1:] {
		if it.CaseID != id {
			return ""
		}
	}
	return id
}

func blockReason(it domain.Item) string {
	parts := make([]string, 0)
	for _, c := range it.CheckResults {
		if !c.Blocks() {
			continue
		}
		if c.Detail != "" {
			parts = append(parts, c.CheckID+": "+c.Detail)
		} else {
			parts = append(parts, c.CheckID)
		}
	}
	if len(parts) == 0 {
		return "blocked"
	}
	return strings.Join(parts, "; ")
}

type chartAdapter struct{ s store.Store }

func (c chartAdapter) Get(clientID, code string) (domain.Account, bool) {
	return c.s.GetAccount(clientID, code)
}

// Ensure AP implements orchestrator.Pipeline.
var _ orchestrator.Pipeline = (*AP)(nil)

// SimulateReviewTiming records a synthetic review duration for scorecard baselines.
func (p *AP) SimulateReviewTiming(itemID, reviewerID string, seconds float64) error {
	it, ok := p.Store.GetItem(itemID)
	if !ok {
		return fmt.Errorf("item not found")
	}
	return p.Store.RecordTiming(itemID, it.ClientID, reviewerID, seconds)
}
