package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/oklog/ulid/v2"
)

// Memory is an in-process store for Phase 0 tests and scorecard without Postgres.
type Memory struct {
	mu         sync.RWMutex
	clients    map[string]domain.Client
	consents   map[string]domain.ConsentRev
	items      map[string]domain.Item
	approvals  map[string]domain.ApprovalRecord
	provenance []domain.ProvenanceRecord
	accounts   map[string]map[string]domain.Account        // clientID -> code -> acct
	suppliers  map[string]map[string]domain.SupplierMaster // clientID -> abn -> master
	payments   []domain.SupplierPayment
	timings    []Timing
	lastHash   map[string]string // clientID -> last provenance hash
	sales      map[string]domain.Sale
	capital    map[string]domain.CapitalPurchase
	payroll    map[string]domain.PayrollLine
	itemPays   map[string]domain.ItemPayment
	workflows  map[string]domain.BASWorkflow
}

type Timing struct {
	ItemID     string
	ClientID   string
	ReviewerID string
	Seconds    float64
	At         time.Time
}

func NewMemory() *Memory {
	m := &Memory{
		clients:   map[string]domain.Client{},
		consents:  map[string]domain.ConsentRev{},
		items:     map[string]domain.Item{},
		approvals: map[string]domain.ApprovalRecord{},
		accounts:  map[string]map[string]domain.Account{},
		suppliers: map[string]map[string]domain.SupplierMaster{},
		lastHash:  map[string]string{},
		sales:     map[string]domain.Sale{},
		capital:   map[string]domain.CapitalPurchase{},
		payroll:   map[string]domain.PayrollLine{},
		itemPays:  map[string]domain.ItemPayment{},
		workflows: map[string]domain.BASWorkflow{},
	}
	m.seedDefaults()
	return m
}

func (m *Memory) seedDefaults() {
	// These three ids are the synthetic demo firm. internal/synth uses the same ids.
	tenant := "01JBKFAC000000000000000001"
	c1 := "01JBKFAC000000000000000101"
	c2 := "01JBKFAC000000000000000102"
	c3 := "01JBKFAC000000000000000103"
	m.clients[c1] = domain.Client{
		ID: c1, TenantID: tenant, Name: "Harbour & Co Consulting Pty Ltd", ABN: "33102417032",
		EntityType: "company", GSTRegistered: true, GSTCycle: domain.GSTCycleQuarter, GSTBasis: domain.GSTBasisAccrual,
		ConsentRevID: "consent-1", Status: "active",
	}
	m.clients[c2] = domain.Client{
		ID: c2, TenantID: tenant, Name: "Redgum Hospitality Pty Ltd", ABN: "45678912371",
		EntityType: "company", GSTRegistered: true, GSTCycle: domain.GSTCycleQuarter, GSTBasis: domain.GSTBasisCash,
		ConsentRevID: "consent-2", Status: "active",
	}
	m.clients[c3] = domain.Client{
		ID: c3, TenantID: tenant, Name: "Banksia Family Law Pty Ltd", ABN: "30111222361",
		EntityType: "company", GSTRegistered: true, GSTCycle: domain.GSTCycleQuarter, GSTBasis: domain.GSTBasisAccrual,
		ConsentRevID: "consent-3", Status: "active",
	}
	now := time.Now().UTC()
	m.consents["consent-1"] = domain.ConsentRev{
		ID: "consent-1", ClientID: c1,
		Providers: []string{"local-ollama", "au-cloud"}, Jurisdictions: []string{"au", "local"},
		SignedBy: "Chris", SignedAt: now, ExpiresAt: now.Add(365 * 24 * time.Hour),
	}
	// Client 2 stays on the local model only. That restriction is enforced when
	// a cloud provider is actually called; the demo extractor does not call one.
	m.consents["consent-2"] = domain.ConsentRev{
		ID: "consent-2", ClientID: c2,
		Providers: []string{"local-ollama"}, Jurisdictions: []string{"local"},
		SignedBy: "Chris", SignedAt: now, ExpiresAt: now.Add(365 * 24 * time.Hour),
	}
	m.consents["consent-3"] = domain.ConsentRev{
		ID: "consent-3", ClientID: c3,
		Providers: []string{"local-ollama", "au-cloud"}, Jurisdictions: []string{"au", "local"},
		SignedBy: "Chris", SignedAt: now, ExpiresAt: now.Add(365 * 24 * time.Hour),
	}
	for _, cid := range []string{c1, c2, c3} {
		m.accounts[cid] = demoChart()
	}
}

// demoChart is a short Xero-style AU expense chart. 999 is gated so a bill
// coded to suspense cannot be approved until someone recodes it.
func demoChart() map[string]domain.Account {
	ordinary := []string{"GST", "FRE", "BAS Excluded"}
	row := func(code, name string, gated bool, tax []string) domain.Account {
		return domain.Account{Code: code, Name: name, Active: true, Gated: gated, AllowedTaxCodes: tax}
	}
	return map[string]domain.Account{
		"310": row("310", "Cost of Goods Sold", false, []string{"GST", "FRE"}),
		"400": row("400", "Advertising", false, ordinary),
		"404": row("404", "Bank Fees", false, ordinary),
		"408": row("408", "Cleaning", false, ordinary),
		"412": row("412", "Consulting & Accounting", false, ordinary),
		"420": row("420", "Entertainment", false, ordinary),
		"425": row("425", "Freight & Courier", false, ordinary),
		"429": row("429", "General Expenses", false, ordinary),
		"433": row("433", "Insurance", false, ordinary),
		"441": row("441", "Legal expenses", false, ordinary),
		"445": row("445", "Light, Power, Heating", false, ordinary),
		"449": row("449", "Motor Vehicle Expenses", false, ordinary),
		"453": row("453", "Office Expenses", false, ordinary),
		"461": row("461", "Printing & Stationery", false, ordinary),
		"469": row("469", "Rent", false, ordinary),
		"473": row("473", "Repairs and Maintenance", false, ordinary),
		"485": row("485", "Subscriptions", false, ordinary),
		"489": row("489", "Telephone & Internet", false, ordinary),
		"493": row("493", "Travel - National", false, ordinary),
		"999": row("999", "Suspense", true, []string{"GST"}),
	}
}

func (m *Memory) GetAccount(clientID, code string) (domain.Account, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	a, ok := m.accounts[clientID][code]
	return a, ok
}

func (m *Memory) ListAccounts(clientID string) []domain.Account {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []domain.Account{}
	for _, a := range m.accounts[clientID] {
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out
}

func (m *Memory) UpsertItem(item domain.Item) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if item.ID == "" {
		item.ID = ulid.Make().String()
	}
	if item.CreatedAt.IsZero() {
		item.CreatedAt = time.Now().UTC()
	}
	m.items[item.ID] = item
	return nil
}

func (m *Memory) GetItem(id string) (domain.Item, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	i, ok := m.items[id]
	return i, ok
}

func (m *Memory) ListItems(clientID, status string) []domain.Item {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []domain.Item{}
	for _, it := range m.items {
		if clientID != "" && it.ClientID != clientID {
			continue
		}
		if status != "" && it.Status != status {
			continue
		}
		out = append(out, it)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (m *Memory) ListAllItems() []domain.Item {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.Item, 0, len(m.items))
	for _, it := range m.items {
		out = append(out, it)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (m *Memory) AppendProvenance(itemID, clientID string, record map[string]any) (domain.ProvenanceRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	prev := m.lastHash[clientID]
	payload, err := json.Marshal(record)
	if err != nil {
		return domain.ProvenanceRecord{}, err
	}
	h := sha256.Sum256(append([]byte(prev), payload...))
	hash := hex.EncodeToString(h[:])
	pr := domain.ProvenanceRecord{
		ItemID: itemID, ClientID: clientID, Record: record,
		PrevHash: prev, Hash: hash, CreatedAt: time.Now().UTC(),
	}
	m.provenance = append(m.provenance, pr)
	m.lastHash[clientID] = hash
	return pr, nil
}

func (m *Memory) Provenance() []domain.ProvenanceRecord {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.ProvenanceRecord, len(m.provenance))
	copy(out, m.provenance)
	return out
}

func (m *Memory) ProvenanceFor(itemID string) []domain.ProvenanceRecord {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []domain.ProvenanceRecord{}
	for _, p := range m.provenance {
		if p.ItemID == itemID {
			out = append(out, p)
		}
	}
	return out
}

func (m *Memory) SaveApproval(a domain.ApprovalRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if a.ID == "" {
		a.ID = ulid.Make().String()
	}
	m.approvals[a.ID] = a
	return nil
}

func (m *Memory) ListApprovals(clientID string) []domain.ApprovalRecord {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []domain.ApprovalRecord{}
	for _, a := range m.approvals {
		if clientID != "" && a.ClientID != clientID {
			continue
		}
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (m *Memory) LatestApproval(clientID string, itemIDs []string) (domain.ApprovalRecord, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var found domain.ApprovalRecord
	ok := false
	for _, a := range m.approvals {
		if clientID != "" && a.ClientID != clientID {
			continue
		}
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

func sameIDSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	n := map[string]int{}
	for _, id := range a {
		n[id]++
	}
	for _, id := range b {
		n[id]--
		if n[id] < 0 {
			return false
		}
	}
	for _, c := range n {
		if c != 0 {
			return false
		}
	}
	return true
}

func (m *Memory) RecordTiming(itemID, clientID, reviewerID string, seconds float64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.timings = append(m.timings, Timing{
		ItemID: itemID, ClientID: clientID, ReviewerID: reviewerID,
		Seconds: seconds, At: time.Now().UTC(),
	})
	if it, ok := m.items[itemID]; ok {
		it.ReviewSeconds = seconds
		m.items[itemID] = it
	}
	return nil
}

func (m *Memory) ReplaceAccounts(clientID string, accounts []domain.Account) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.clients[clientID]; !ok {
		return errors.New("unknown client")
	}
	next := map[string]domain.Account{}
	for _, a := range accounts {
		next[a.Code] = a
	}
	m.accounts[clientID] = next
	return nil
}

func (m *Memory) ActiveConsent(clientID string, at time.Time) (domain.ConsentRev, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var found domain.ConsentRev
	ok := false
	for _, c := range m.consents {
		if c.ClientID != clientID {
			continue
		}
		if !c.ExpiresAt.IsZero() && !at.Before(c.ExpiresAt) {
			continue
		}
		if !ok || c.SignedAt.After(found.SignedAt) {
			found = c
			ok = true
		}
	}
	return found, ok
}

func (m *Memory) Timings() []Timing {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]Timing, len(m.timings))
	copy(out, m.timings)
	return out
}

func (m *Memory) TextsForTFNScan() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var texts []string
	for _, it := range m.items {
		b, _ := json.Marshal(it.Extraction)
		texts = append(texts, string(b), it.SourceText, it.SourceRef)
		for _, c := range it.CheckResults {
			texts = append(texts, c.Detail)
		}
	}
	for _, p := range m.provenance {
		b, _ := json.Marshal(p.Record)
		texts = append(texts, string(b))
	}
	return texts
}

func (m *Memory) ListSuppliers(clientID string) []domain.SupplierMaster {
	if clientID == "" {
		return []domain.SupplierMaster{}
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []domain.SupplierMaster{}
	for _, s := range m.suppliers[clientID] {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (m *Memory) UpsertSupplier(s domain.SupplierMaster) error {
	if s.ClientID == "" {
		return errors.New("supplier client_id is required")
	}
	abn := domain.NormaliseABN(s.ABN)
	if abn == "" {
		return errors.New("supplier abn is required")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.clients[s.ClientID]; !ok {
		return errors.New("unknown client")
	}
	if m.suppliers[s.ClientID] == nil {
		m.suppliers[s.ClientID] = map[string]domain.SupplierMaster{}
	}
	s.ABN = abn
	m.suppliers[s.ClientID][abn] = s
	return nil
}

func (m *Memory) ListSupplierPayments(clientID string) []domain.SupplierPayment {
	if clientID == "" {
		return []domain.SupplierPayment{}
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []domain.SupplierPayment{}
	for _, p := range m.payments {
		if p.ClientID == clientID {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].IssueDate.Equal(out[j].IssueDate) {
			return out[i].InvoiceNumber < out[j].InvoiceNumber
		}
		return out[i].IssueDate.Before(out[j].IssueDate)
	})
	return out
}

func (m *Memory) AddSupplierPayment(p domain.SupplierPayment) error {
	if p.ClientID == "" {
		return errors.New("payment client_id is required")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.clients[p.ClientID]; !ok {
		return errors.New("unknown client")
	}
	p.SupplierABN = domain.NormaliseABN(p.SupplierABN)
	m.payments = append(m.payments, p)
	return nil
}

func (m *Memory) Client(id string) (domain.Client, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	c, ok := m.clients[id]
	return c, ok
}

func (m *Memory) UpsertClient(c domain.Client) error {
	if c.ID == "" {
		return errors.New("client id is required")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.clients[c.ID] = c
	return nil
}

func (m *Memory) ListSales(clientID string) []domain.Sale {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []domain.Sale{}
	for _, s := range m.sales {
		if clientID != "" && s.ClientID != clientID {
			continue
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (m *Memory) UpsertSale(s domain.Sale) error {
	if s.ID == "" || s.ClientID == "" {
		return errors.New("sale id and client_id are required")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sales[s.ID] = s
	return nil
}

func (m *Memory) ListCapitalPurchases(clientID string) []domain.CapitalPurchase {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []domain.CapitalPurchase{}
	for _, p := range m.capital {
		if clientID != "" && p.ClientID != clientID {
			continue
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (m *Memory) UpsertCapitalPurchase(p domain.CapitalPurchase) error {
	if p.ID == "" || p.ClientID == "" {
		return errors.New("capital purchase id and client_id are required")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.capital[p.ID] = p
	return nil
}

func (m *Memory) ListPayroll(clientID string) []domain.PayrollLine {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []domain.PayrollLine{}
	for _, p := range m.payroll {
		if clientID != "" && p.ClientID != clientID {
			continue
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (m *Memory) UpsertPayroll(p domain.PayrollLine) error {
	if p.ID == "" || p.ClientID == "" {
		return errors.New("payroll id and client_id are required")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.payroll[p.ID] = p
	return nil
}

func (m *Memory) ListItemPayments(clientID string) []domain.ItemPayment {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []domain.ItemPayment{}
	for _, p := range m.itemPays {
		if clientID != "" && p.ClientID != clientID {
			continue
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ItemID < out[j].ItemID })
	return out
}

func (m *Memory) UpsertItemPayment(p domain.ItemPayment) error {
	if p.ItemID == "" || p.ClientID == "" {
		return errors.New("item payment requires item_id and client_id")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.itemPays[p.ItemID] = p
	return nil
}

func workflowKey(clientID, periodID string) string {
	return clientID + ":" + periodID
}

func (m *Memory) GetBASWorkflow(clientID, periodID string) (domain.BASWorkflow, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	w, ok := m.workflows[workflowKey(clientID, periodID)]
	return w, ok
}

func (m *Memory) SaveBASWorkflow(w domain.BASWorkflow) error {
	if w.ClientID == "" || w.PeriodID == "" {
		return errors.New("bas workflow requires client_id and period_id")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.workflows[workflowKey(w.ClientID, w.PeriodID)] = w
	return nil
}

func (m *Memory) ListClients() []domain.Client {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.Client, 0, len(m.clients))
	for _, c := range m.clients {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
