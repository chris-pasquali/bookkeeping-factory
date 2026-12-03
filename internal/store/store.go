package store

import "github.com/chris-pasquali/bookkeeping-factory/internal/domain"

// Store is the persistence seam. Memory backs tests and the default server.
// A Postgres implementation can satisfy the same methods.
type Store interface {
	GetAccount(clientID, code string) (domain.Account, bool)
	ListAccounts(clientID string) []domain.Account
	UpsertItem(item domain.Item)
	GetItem(id string) (domain.Item, bool)
	ListItems(clientID, status string) []domain.Item
	ListAllItems() []domain.Item
	AppendProvenance(itemID, clientID string, record map[string]any) (domain.ProvenanceRecord, error)
	Provenance() []domain.ProvenanceRecord
	ProvenanceFor(itemID string) []domain.ProvenanceRecord
	SaveApproval(a domain.ApprovalRecord)
	ListApprovals(clientID string) []domain.ApprovalRecord
	LatestApproval(clientID string, itemIDs []string) (domain.ApprovalRecord, bool)
	RecordTiming(itemID, clientID, reviewerID string, seconds float64)
	Timings() []Timing
	TextsForTFNScan() []string
	Client(id string) (domain.Client, bool)
	ListClients() []domain.Client
}

var _ Store = (*Memory)(nil)
