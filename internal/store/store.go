package store

import (
	"time"

	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
)

// Store is the persistence seam. Memory is the default and the test double.
// Postgres implements the same methods when FACTORY_STORE=postgres.
type Store interface {
	GetAccount(clientID, code string) (domain.Account, bool)
	ListAccounts(clientID string) []domain.Account
	ReplaceAccounts(clientID string, accounts []domain.Account) error
	UpsertItem(item domain.Item) error
	GetItem(id string) (domain.Item, bool)
	ListItems(clientID, status string) []domain.Item
	ListAllItems() []domain.Item
	AppendProvenance(itemID, clientID string, record map[string]any) (domain.ProvenanceRecord, error)
	Provenance() []domain.ProvenanceRecord
	ProvenanceFor(itemID string) []domain.ProvenanceRecord
	SaveApproval(a domain.ApprovalRecord) error
	ListApprovals(clientID string) []domain.ApprovalRecord
	LatestApproval(clientID string, itemIDs []string) (domain.ApprovalRecord, bool)
	RecordTiming(itemID, clientID, reviewerID string, seconds float64) error
	Timings() []Timing
	TextsForTFNScan() []string
	Client(id string) (domain.Client, bool)
	ListClients() []domain.Client
	UpsertClient(c domain.Client) error
	ActiveConsent(clientID string, at time.Time) (domain.ConsentRev, bool)
	ListSales(clientID string) []domain.Sale
	UpsertSale(s domain.Sale) error
	ListCapitalPurchases(clientID string) []domain.CapitalPurchase
	UpsertCapitalPurchase(p domain.CapitalPurchase) error
	ListPayroll(clientID string) []domain.PayrollLine
	UpsertPayroll(p domain.PayrollLine) error
	ListItemPayments(clientID string) []domain.ItemPayment
	UpsertItemPayment(p domain.ItemPayment) error
	GetBASWorkflow(clientID, periodID string) (domain.BASWorkflow, bool)
	SaveBASWorkflow(w domain.BASWorkflow) error
	// Supplier master and payment history are keyed by client_id.
	// An empty clientID returns nothing, so a caller cannot list every client.
	ListSuppliers(clientID string) []domain.SupplierMaster
	UpsertSupplier(s domain.SupplierMaster) error
	ListSupplierPayments(clientID string) []domain.SupplierPayment
	AddSupplierPayment(p domain.SupplierPayment) error
}

var _ Store = (*Memory)(nil)
