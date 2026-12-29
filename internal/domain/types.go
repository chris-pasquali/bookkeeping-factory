package domain

import (
	"time"

	"github.com/shopspring/decimal"
)

// Case types for Phase 1 skeleton.
const (
	CaseAPExtraction = "ap_extraction"
	CaseGSTReview    = "gst_review"
	CaseBASPrep      = "bas_prep"
)

// Verdict for Checks Engine results.
const (
	VerdictPass = "pass"
	VerdictFail = "FAIL"
	VerdictWarn = "WARN"
)

// Severity says whether a failing check stops approval.
// A warn is shown and stays on the audit record; it does not block.
const (
	SeverityBlock = "block"
	SeverityWarn  = "warn"
)

// ExtractedInvoice is the constrained schema every extractor must produce.
// Models may only fill these fields; amounts are re-verified by Checks Engine.
type ExtractedInvoice struct {
	SupplierName     string          `json:"supplier_name"`
	SupplierABN      string          `json:"supplier_abn"`
	InvoiceNumber    string          `json:"invoice_number"`
	IssueDate        string          `json:"issue_date"` // YYYY-MM-DD
	Description      string          `json:"description"`
	LineAmountExGST  decimal.Decimal `json:"line_amount_ex_gst"`
	GSTAmount        decimal.Decimal `json:"gst_amount"`
	TotalIncGST      decimal.Decimal `json:"total_inc_gst"`
	BuyerName        string          `json:"buyer_name,omitempty"`
	BuyerABN         string          `json:"buyer_abn,omitempty"`
	AccountCode      string          `json:"account_code"`
	TaxCode          string          `json:"tax_code"`
	IsTaxInvoice     bool            `json:"is_tax_invoice"`
	GSTInclusiveNote bool            `json:"gst_inclusive_note"`
	Currency         string          `json:"currency"`
	Confidence       float64         `json:"confidence"`
}

// GroundTruth mirrors ExtractedInvoice plus seeded error labels for scorecard.
type GroundTruth struct {
	ExtractedInvoice
	SeededErrors []string `json:"seeded_errors"` // e.g. CHK-GST-ARITH, CHK-GST-ABN, CHK-DUP-PAYMENT
	FixtureID    string   `json:"fixture_id"`
	ClientID     string   `json:"client_id"`
}

// CheckResult is a named deterministic verdict.
type CheckResult struct {
	CheckID  string         `json:"check_id"`
	Verdict  string         `json:"verdict"`
	Severity string         `json:"severity,omitempty"` // block or warn; empty block-equivalent on FAIL
	Computed map[string]any `json:"computed,omitempty"`
	Expected map[string]any `json:"expected,omitempty"`
	Detail   string         `json:"detail,omitempty"`
}

func (c CheckResult) Blocks() bool {
	if c.Severity == SeverityWarn || c.Verdict == VerdictWarn {
		return false
	}
	return c.Verdict == VerdictFail
}

// SupplierMaster is the practice's record of a supplier for one client.
// Bank fields are vault tokens. Raw BSB and account numbers are never stored.
type SupplierMaster struct {
	ClientID      string          `json:"client_id"`
	Name          string          `json:"name"`
	ABN           string          `json:"abn"`
	BSBToken      string          `json:"bsb_token,omitempty"`
	AccountToken  string          `json:"account_token,omitempty"`
	TypicalAmount decimal.Decimal `json:"typical_amount"`
	PaymentCount  int             `json:"payment_count"`
}

// SupplierPayment is one prior bill for a supplier, scoped to a client.
// Bank fields are vault tokens.
type SupplierPayment struct {
	ClientID      string          `json:"client_id"`
	SupplierName  string          `json:"supplier_name"`
	SupplierABN   string          `json:"supplier_abn"`
	InvoiceNumber string          `json:"invoice_number"`
	Amount        decimal.Decimal `json:"amount"`
	IssueDate     time.Time       `json:"issue_date"`
	BSBToken      string          `json:"bsb_token,omitempty"`
	AccountToken  string          `json:"account_token,omitempty"`
}

// Item is a reviewable work unit (one invoice / document).
type Item struct {
	ID             string           `json:"id"`
	CaseID         string           `json:"case_id"`
	ClientID       string           `json:"client_id"`
	Kind           string           `json:"kind"`
	SourceRef      string           `json:"source_ref"`
	SourceText     string           `json:"source_text,omitempty"`
	Extraction     ExtractedInvoice `json:"extraction"`
	CheckResults   []CheckResult    `json:"check_results"`
	Status         string           `json:"status"`
	Confidence     float64          `json:"confidence"`
	ReviewSeconds  float64          `json:"review_seconds,omitempty"`
	StagedLedgerID string           `json:"staged_ledger_id,omitempty"`
	StagedBill     *BillDraft       `json:"staged_bill,omitempty"`
	DecisionReason string           `json:"decision_reason,omitempty"`
	DecisionNote   string           `json:"decision_note,omitempty"`
	GroundTruth    *GroundTruth     `json:"ground_truth,omitempty"`
	CreatedAt      time.Time        `json:"created_at"`
}

// BlocksStaging reports whether any failing check blocks ledger write.
func (i Item) BlocksStaging() bool {
	for _, c := range i.CheckResults {
		if c.Blocks() {
			return true
		}
	}
	return false
}

// ApprovalRecord is required before any Tier B stage write.
type ApprovalRecord struct {
	ID                    string    `json:"id"`
	ClientID              string    `json:"client_id"`
	CaseID                string    `json:"case_id"`
	ItemIDs               []string  `json:"item_ids"`
	ApproverID            string    `json:"approver_id"`
	ApproverRole          string    `json:"approver_role"`
	TPBRegistration       string    `json:"tpb_registration,omitempty"`
	Decision              string    `json:"decision"`
	Note                  string    `json:"note,omitempty"`
	Reason                string    `json:"reason,omitempty"`
	RenderedPayloadSHA256 string    `json:"rendered_payload_sha256"`
	Attested              bool      `json:"attested"`
	ApprovedAt            time.Time `json:"approved_at"`
}

// ConsentRev records which AI providers a client has consented to.
type ConsentRev struct {
	ID               string    `json:"id"`
	ClientID         string    `json:"client_id"`
	Providers        []string  `json:"providers"`
	Jurisdictions    []string  `json:"jurisdictions"`
	CrossClientOptIn bool      `json:"cross_client_opt_in"`
	SignedBy         string    `json:"signed_by"`
	SignedAt         time.Time `json:"signed_at"`
	ExpiresAt        time.Time `json:"expires_at"`
}

// GST accounting basis. Accrual uses the invoice date. Cash uses the payment date.
const (
	GSTBasisAccrual = "accrual"
	GSTBasisCash    = "cash"
	GSTCycleQuarter = "quarterly"
	GSTCycleMonth   = "monthly"
)

// Client is a multi-tenant entity file owner.
type Client struct {
	ID            string `json:"id"`
	TenantID      string `json:"tenant_id"`
	Name          string `json:"name"`
	ABN           string `json:"abn"`
	EntityType    string `json:"entity_type"`
	GSTRegistered bool   `json:"gst_registered"`
	GSTCycle      string `json:"gst_cycle,omitempty"`
	GSTBasis      string `json:"gst_basis,omitempty"`
	ConsentRevID  string `json:"consent_rev_id"`
	Status        string `json:"status"`
}

// Sale is a GST-collected sales document used for BAS labels G1, G2, G3 and 1A.
// It is not part of the AP review queue.
type Sale struct {
	ID            string          `json:"id"`
	ClientID      string          `json:"client_id"`
	InvoiceNumber string          `json:"invoice_number"`
	CustomerName  string          `json:"customer_name"`
	CustomerABN   string          `json:"customer_abn,omitempty"`
	IssueDate     string          `json:"issue_date"`
	PaymentDate   string          `json:"payment_date,omitempty"`
	Description   string          `json:"description"`
	AmountExGST   decimal.Decimal `json:"amount_ex_gst"`
	GSTAmount     decimal.Decimal `json:"gst_amount"`
	TotalIncGST   decimal.Decimal `json:"total_inc_gst"`
	TaxCode       string          `json:"tax_code"`
	Status        string          `json:"status"`
}

// CapitalPurchase is a capital acquisition used for BAS label G10.
// It is kept off the 26-invoice AP review queue.
type CapitalPurchase struct {
	ID            string          `json:"id"`
	ClientID      string          `json:"client_id"`
	InvoiceNumber string          `json:"invoice_number"`
	SupplierName  string          `json:"supplier_name"`
	SupplierABN   string          `json:"supplier_abn"`
	IssueDate     string          `json:"issue_date"`
	PaymentDate   string          `json:"payment_date,omitempty"`
	Description   string          `json:"description"`
	AmountExGST   decimal.Decimal `json:"amount_ex_gst"`
	GSTAmount     decimal.Decimal `json:"gst_amount"`
	TotalIncGST   decimal.Decimal `json:"total_inc_gst"`
	TaxCode       string          `json:"tax_code"`
	Status        string          `json:"status"`
}

// PayrollLine is an optional PAYG source for BAS labels W1 and W2.
// Amounts are only used when a fixture or a later payroll feed supplies them.
type PayrollLine struct {
	ID              string          `json:"id"`
	ClientID        string          `json:"client_id"`
	PayDate         string          `json:"pay_date"`
	GrossWages      decimal.Decimal `json:"gross_wages"`
	AmountsWithheld decimal.Decimal `json:"amounts_withheld"`
	Description     string          `json:"description,omitempty"`
}

// ItemPayment records when an AP bill was paid, for cash-basis GST.
type ItemPayment struct {
	ItemID      string `json:"item_id"`
	ClientID    string `json:"client_id"`
	PaymentDate string `json:"payment_date"`
}

// BASExceptionNote is an operator note against a readiness finding.
type BASExceptionNote struct {
	FindingID string `json:"finding_id"`
	Note      string `json:"note"`
	ActorID   string `json:"actor_id"`
	ActorRole string `json:"actor_role"`
	At        string `json:"at"`
}

// BASSignoff is the registered-agent attestation that a workpaper is lodgement-ready.
// It is not a lodgement.
type BASSignoff struct {
	AgentName       string `json:"agent_name"`
	AgentRole       string `json:"agent_role"`
	TPBRegistration string `json:"tpb_registration"`
	Attested        bool   `json:"attested"`
	PayloadSHA256   string `json:"payload_sha256"`
	At              string `json:"at"`
}

// BASWorkflow is the persisted lifecycle for one client and BAS period.
type BASWorkflow struct {
	ClientID       string             `json:"client_id"`
	PeriodID       string             `json:"period_id"`
	State          string             `json:"state"`
	GSTBasis       string             `json:"gst_basis"`
	AssemblyHash   string             `json:"assembly_hash"`
	SourceHash     string             `json:"source_hash"`
	AssembledAt    string             `json:"assembled_at,omitempty"`
	SubmittedAt    string             `json:"submitted_at,omitempty"`
	ReopenedAt     string             `json:"reopened_at,omitempty"`
	ReopenReason   string             `json:"reopen_reason,omitempty"`
	ExceptionNotes []BASExceptionNote `json:"exception_notes,omitempty"`
	Signoff        *BASSignoff        `json:"signoff,omitempty"`
}

// Account describes a chart-of-accounts line for CHK-ACCT-VALID.
type Account struct {
	Code            string   `json:"code"`
	Name            string   `json:"name"`
	Active          bool     `json:"active"`
	Gated           bool     `json:"gated"`
	SystemAccount   bool     `json:"system_account"`
	AllowedTaxCodes []string `json:"allowed_tax_codes"`
}

// ProvenanceRecord is the append-only evidence trail entry.
type ProvenanceRecord struct {
	ItemID    string         `json:"item_id"`
	ClientID  string         `json:"client_id"`
	Record    map[string]any `json:"record"`
	PrevHash  string         `json:"prev_hash"`
	Hash      string         `json:"hash"`
	CreatedAt time.Time      `json:"created_at"`
}

// BillDraft is the only write shape Xero may receive (draft status).
type BillDraft struct {
	ContactName   string          `json:"contact_name"`
	ContactABN    string          `json:"contact_abn"`
	InvoiceNumber string          `json:"invoice_number"`
	Date          string          `json:"date"`
	DueDate       string          `json:"due_date,omitempty"`
	LineAmount    decimal.Decimal `json:"line_amount"`
	GSTAmount     decimal.Decimal `json:"gst_amount"`
	Total         decimal.Decimal `json:"total"`
	AccountCode   string          `json:"account_code"`
	TaxType       string          `json:"tax_type"`
	Description   string          `json:"description"`
	Status        string          `json:"status"` // always DRAFT
	PDFPath       string          `json:"pdf_path,omitempty"`
}

// StagedRef identifies a draft bill in the ledger.
type StagedRef struct {
	LedgerID string `json:"ledger_id"`
	Status   string `json:"status"`
}
