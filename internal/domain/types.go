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

// Client is a multi-tenant entity file owner.
type Client struct {
	ID            string `json:"id"`
	TenantID      string `json:"tenant_id"`
	Name          string `json:"name"`
	ABN           string `json:"abn"`
	EntityType    string `json:"entity_type"`
	GSTRegistered bool   `json:"gst_registered"`
	ConsentRevID  string `json:"consent_rev_id"`
	Status        string `json:"status"`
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
