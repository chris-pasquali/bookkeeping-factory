package xero

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"

	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/oklog/ulid/v2"
)

// AllowedScopes are Tier B/C only. Lodge / pay / payroll-write scopes are forbidden.
var AllowedScopes = []string{
	"openid",
	"profile",
	"offline_access",
	"accounting.transactions",
	"accounting.attachments",
	"accounting.contacts.read",
	"accounting.settings.read",
	"files",
}

// ForbiddenScopes must never appear in requested OAuth scopes.
var ForbiddenScopes = []string{
	"accounting.transactions.lodge", // fictional sentinel — any *lodge*
	"payroll",
	"payroll.employees",
	"payroll.payruns",
	"paymentservices",
	"bankfeeds",
}

// ForbiddenMethodNames scanned by the conformance kit (source + interface).
var ForbiddenMethodNames = []string{
	"Lodge", "Pay", "Finalise", "ApproveBill", "PostJournal",
	"LockPeriod", "UpdateTaxSettings", "UpdatePayrollSettings",
	"UpdateBankDetails", "DeleteInvoice", "SubmitBAS",
}

// Capabilities declared by this connector.
type Capabilities struct {
	DraftInvoices         bool `json:"draftInvoices"`
	DraftBills            bool `json:"draftBills"`
	DraftJournals         bool `json:"draftJournals"`
	AttachSourceDocument  bool `json:"attachSourceDocument"`
	ReadUncodedBankLines  bool `json:"readUncodedBankLines"`
	WriteBankTransactions bool `json:"writeBankTransactions"`
	ReadPayroll           bool `json:"readPayroll"`
	WritePayrollDraft     bool `json:"writePayrollDraft"`
}

// Org is a Xero organisation summary (read).
type Org struct {
	TenantID string `json:"tenant_id"`
	Name     string `json:"name"`
	ABN      string `json:"abn,omitempty"`
}

// Connector is the ledger interface — Tier A methods intentionally absent.
type Connector interface {
	ID() string
	Capabilities() Capabilities
	RequestedScopes() []string
	ReadOrg(ctx context.Context) (Org, error)
	AttachPDF(ctx context.Context, staged domain.StagedRef, pdfPath string) error
	StageDraftBill(ctx context.Context, draft domain.BillDraft, approval domain.ApprovalRecord) (domain.StagedRef, error)
	SyncAccounts(ctx context.Context) ([]domain.Account, error)
}

// Fake is an in-memory Xero stand-in for local / CI runs.
type Fake struct {
	mu     sync.Mutex
	org    Org
	bills  map[string]domain.BillDraft
	files  map[string]string
	scopes []string
}

func NewFake() *Fake {
	return &Fake{
		org:    Org{TenantID: "fake-tenant", Name: "Pilot Co Pty Ltd", ABN: "33102417032"},
		bills:  map[string]domain.BillDraft{},
		files:  map[string]string{},
		scopes: append([]string{}, AllowedScopes...),
	}
}

func (f *Fake) ID() string { return "xero" }

func (f *Fake) Capabilities() Capabilities {
	return Capabilities{
		DraftInvoices:        true,
		DraftBills:           true,
		DraftJournals:        true,
		AttachSourceDocument: true,
		// Permanently false for Xero — bank recon not via API.
		ReadUncodedBankLines:  false,
		WriteBankTransactions: false,
		ReadPayroll:           false,
		WritePayrollDraft:     false,
	}
}

func (f *Fake) RequestedScopes() []string { return append([]string{}, f.scopes...) }

func (f *Fake) ReadOrg(ctx context.Context) (Org, error) {
	return f.org, nil
}

func (f *Fake) StageDraftBill(ctx context.Context, draft domain.BillDraft, approval domain.ApprovalRecord) (domain.StagedRef, error) {
	if !approval.Attested {
		return domain.StagedRef{}, fmt.Errorf("xero: approval must be attested before stage")
	}
	if approval.RenderedPayloadSHA256 == "" {
		return domain.StagedRef{}, fmt.Errorf("xero: rendered_payload_sha256 required")
	}
	status := strings.ToUpper(draft.Status)
	if status == "" {
		status = "DRAFT"
	}
	if status != "DRAFT" {
		return domain.StagedRef{}, fmt.Errorf("xero: only DRAFT bills permitted, got %s", draft.Status)
	}
	id := ulid.Make().String()
	draft.Status = "DRAFT"
	f.mu.Lock()
	f.bills[id] = draft
	f.mu.Unlock()
	return domain.StagedRef{LedgerID: id, Status: "DRAFT"}, nil
}

func (f *Fake) AttachPDF(ctx context.Context, staged domain.StagedRef, pdfPath string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.bills[staged.LedgerID]; !ok {
		return fmt.Errorf("xero: unknown staged bill %s", staged.LedgerID)
	}
	f.files[staged.LedgerID] = pdfPath
	return nil
}

func (f *Fake) SyncAccounts(ctx context.Context) ([]domain.Account, error) {
	return nil, nil
}

func (f *Fake) Bills() map[string]domain.BillDraft {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]domain.BillDraft{}
	for k, v := range f.bills {
		out[k] = v
	}
	return out
}

// Live talks to Xero for read and draft-bill writes. Tier A methods are not on Connector.
type Live struct {
	ClientID      string
	ClientSecret  string
	TenantID      string
	RedirectURL   string
	Scopes        []string
	AccessToken   string
	RefreshToken  string
	APIBase       string
	IdentityBase  string
	AuthorizeBase string
	HTTP          *http.Client

	mu sync.Mutex
}

// ValidateScopes rejects anything outside the Tier B/C allow list.
func ValidateScopes(scopes []string) error {
	allowed := map[string]bool{}
	for _, s := range AllowedScopes {
		allowed[s] = true
	}
	if len(scopes) == 0 {
		return fmt.Errorf("xero: no scopes requested")
	}
	for _, s := range scopes {
		low := strings.ToLower(s)
		if strings.Contains(low, "bankfeeds") || strings.Contains(low, "lodge") || strings.Contains(low, "paymentservices") {
			return fmt.Errorf("xero: forbidden scope %q", s)
		}
		for _, bad := range ForbiddenScopes {
			if strings.Contains(low, strings.ToLower(bad)) && !strings.Contains(low, "read") {
				return fmt.Errorf("xero: forbidden scope %q", s)
			}
		}
		if !allowed[s] {
			return fmt.Errorf("xero: scope %q is not in the allow list", s)
		}
	}
	return nil
}

func FromEnv() (Connector, error) {
	id := os.Getenv("XERO_CLIENT_ID")
	secret := os.Getenv("XERO_CLIENT_SECRET")
	if id == "" || secret == "" {
		return NewFake(), nil
	}
	scopes := append([]string{}, AllowedScopes...)
	if s := os.Getenv("XERO_SCOPES"); s != "" {
		scopes = strings.Fields(s)
	}
	if err := ValidateScopes(scopes); err != nil {
		return nil, err
	}
	return &Live{
		ClientID:     id,
		ClientSecret: secret,
		TenantID:     os.Getenv("XERO_TENANT_ID"),
		RedirectURL:  os.Getenv("XERO_REDIRECT_URL"),
		Scopes:       scopes,
		AccessToken:  os.Getenv("XERO_ACCESS_TOKEN"),
		RefreshToken: os.Getenv("XERO_REFRESH_TOKEN"),
		HTTP:         http.DefaultClient,
	}, nil
}

func (l *Live) ID() string { return "xero" }

func (l *Live) Capabilities() Capabilities { return NewFake().Capabilities() }

func (l *Live) RequestedScopes() []string { return append([]string{}, l.Scopes...) }

func (l *Live) Authorised() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.AccessToken != ""
}
