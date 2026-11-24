package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/oklog/ulid/v2"
)

// Memory is an in-process store for Phase 0 tests and scorecard without Postgres.
type Memory struct {
	mu          sync.RWMutex
	clients     map[string]domain.Client
	consents    map[string]domain.ConsentRev
	items       map[string]domain.Item
	approvals   map[string]domain.ApprovalRecord
	provenance  []domain.ProvenanceRecord
	accounts    map[string]map[string]domain.Account // clientID -> code -> acct
	timings     []Timing
	lastHash    map[string]string // clientID -> last provenance hash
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
		clients:    map[string]domain.Client{},
		consents:   map[string]domain.ConsentRev{},
		items:      map[string]domain.Item{},
		approvals:  map[string]domain.ApprovalRecord{},
		accounts:   map[string]map[string]domain.Account{},
		lastHash:   map[string]string{},
	}
	m.seedDefaults()
	return m
}

func (m *Memory) seedDefaults() {
	tenant := "01JBKFAC000000000000000001"
	c1 := "01JBKFAC000000000000000101"
	c2 := "01JBKFAC000000000000000102"
	m.clients[c1] = domain.Client{
		ID: c1, TenantID: tenant, Name: "Pilot Co Pty Ltd", ABN: "33102417032",
		EntityType: "company", GSTRegistered: true, ConsentRevID: "consent-1", Status: "active",
	}
	m.clients[c2] = domain.Client{
		ID: c2, TenantID: tenant, Name: "Second Entity Pty Ltd", ABN: "51824753556",
		EntityType: "company", GSTRegistered: true, ConsentRevID: "consent-2", Status: "active",
	}
	now := time.Now().UTC()
	m.consents["consent-1"] = domain.ConsentRev{
		ID: "consent-1", ClientID: c1,
		Providers: []string{"local-ollama", "au-cloud"}, Jurisdictions: []string{"au", "local"},
		SignedBy: "Chris", SignedAt: now, ExpiresAt: now.Add(365 * 24 * time.Hour),
	}
	m.consents["consent-2"] = domain.ConsentRev{
		ID: "consent-2", ClientID: c2,
		Providers: []string{"local-ollama"}, Jurisdictions: []string{"local"},
		SignedBy: "Chris", SignedAt: now, ExpiresAt: now.Add(365 * 24 * time.Hour),
	}
	for _, cid := range []string{c1, c2} {
		m.accounts[cid] = map[string]domain.Account{
			"400": {Code: "400", Name: "Advertising", Active: true, AllowedTaxCodes: []string{"GST", "FRE"}},
			"420": {Code: "420", Name: "Consulting", Active: true, AllowedTaxCodes: []string{"GST", "FRE"}},
			"453": {Code: "453", Name: "Office Expenses", Active: true, AllowedTaxCodes: []string{"GST", "FRE"}},
			"999": {Code: "999", Name: "Suspense", Active: true, Gated: true, AllowedTaxCodes: []string{"GST"}},
		}
	}
}

func (m *Memory) GetAccount(clientID, code string) (domain.Account, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	a, ok := m.accounts[clientID][code]
	return a, ok
}

func (m *Memory) UpsertItem(item domain.Item) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if item.ID == "" {
		item.ID = ulid.Make().String()
	}
	if item.CreatedAt.IsZero() {
		item.CreatedAt = time.Now().UTC()
	}
	m.items[item.ID] = item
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
	return out
}

func (m *Memory) ListAllItems() []domain.Item {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]domain.Item, 0, len(m.items))
	for _, it := range m.items {
		out = append(out, it)
	}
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

func (m *Memory) SaveApproval(a domain.ApprovalRecord) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if a.ID == "" {
		a.ID = ulid.Make().String()
	}
	m.approvals[a.ID] = a
}

func (m *Memory) RecordTiming(itemID, clientID, reviewerID string, seconds float64) {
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

func (m *Memory) MustClient(id string) domain.Client {
	c, ok := m.clients[id]
	if !ok {
		panic(fmt.Sprintf("unknown client %s", id))
	}
	return c
}
