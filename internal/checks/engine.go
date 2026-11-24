package checks

import (
	"fmt"
	"strings"
	"time"

	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/shopspring/decimal"
)

// Check IDs for Phase 0.
const (
	CHKInvFields   = "CHK-INV-FIELDS"
	CHKInv1000     = "CHK-INV-1000"
	CHKGSTArith    = "CHK-GST-ARITH"
	CHKGSTABN      = "CHK-GST-ABN"
	CHKDupPayment  = "CHK-DUP-PAYMENT"
	CHKAcctValid   = "CHK-ACCT-VALID"
)

// ABNLookup looks up supplier GST registration at a date.
type ABNLookup interface {
	Lookup(abn string, asAt time.Time) (ABNStatus, error)
}

// ABNStatus from the local mirror / ABR.
type ABNStatus struct {
	ABN            string
	EntityName     string
	Active         bool
	GSTRegistered  bool
	GSTEffectiveFrom *time.Time
	GSTEffectiveTo   *time.Time
}

// PriorBill is used for duplicate detection.
type PriorBill struct {
	SupplierABN   string
	InvoiceNumber string
	Amount        decimal.Decimal
	IssueDate     time.Time
}

// Chart is the account chart for a client.
type Chart interface {
	Get(clientID, code string) (domain.Account, bool)
}

// Context supplies deterministic inputs for checks.
type Context struct {
	Invoice    domain.ExtractedInvoice
	ClientID   string
	ABN        ABNLookup
	Chart      Chart
	PriorBills []PriorBill
	Now        time.Time
}

// Engine runs the Phase 0 check suite.
type Engine struct{}

func NewEngine() *Engine { return &Engine{} }

// RunAll executes the six Phase 0 checks. Failures block.
func (e *Engine) RunAll(ctx Context) []domain.CheckResult {
	return []domain.CheckResult{
		CheckInvFields(ctx.Invoice),
		CheckInv1000(ctx.Invoice),
		CheckGSTArith(ctx.Invoice),
		CheckGSTABN(ctx),
		CheckDupPayment(ctx),
		CheckAcctValid(ctx),
	}
}

// CheckInvFields — seven required tax-invoice fields.
func CheckInvFields(inv domain.ExtractedInvoice) domain.CheckResult {
	missing := []string{}
	if !inv.IsTaxInvoice {
		missing = append(missing, "is_tax_invoice")
	}
	if strings.TrimSpace(inv.SupplierName) == "" {
		missing = append(missing, "supplier_name")
	}
	if !domain.ValidABN(inv.SupplierABN) {
		missing = append(missing, "supplier_abn")
	}
	if strings.TrimSpace(inv.IssueDate) == "" {
		missing = append(missing, "issue_date")
	}
	if strings.TrimSpace(inv.Description) == "" {
		missing = append(missing, "description")
	}
	if inv.TotalIncGST.IsZero() && inv.LineAmountExGST.IsZero() {
		missing = append(missing, "price")
	}
	gstOK := !inv.GSTAmount.IsZero() || inv.GSTInclusiveNote
	if !gstOK {
		missing = append(missing, "gst_amount_or_inclusive_note")
	}
	if len(missing) > 0 {
		return fail(CHKInvFields, "missing required tax invoice fields: "+strings.Join(missing, ", "),
			map[string]any{"missing": missing}, nil)
	}
	return pass(CHKInvFields)
}

// CheckInv1000 — buyer identity required when total ≥ $1000.
func CheckInv1000(inv domain.ExtractedInvoice) domain.CheckResult {
	threshold := decimal.NewFromInt(1000)
	total := inv.TotalIncGST
	if total.IsZero() {
		total = inv.LineAmountExGST.Add(inv.GSTAmount)
	}
	if total.LessThan(threshold) {
		return pass(CHKInv1000, map[string]any{"total": total.String(), "threshold_applies": false})
	}
	if strings.TrimSpace(inv.BuyerName) == "" && !domain.ValidABN(inv.BuyerABN) {
		return fail(CHKInv1000, "sale ≥ $1000 requires buyer name or ABN",
			map[string]any{"total": total.String()},
			map[string]any{"buyer_name_or_abn": "required"})
	}
	return pass(CHKInv1000, map[string]any{"total": total.String(), "threshold_applies": true})
}

// CheckGSTArith — GST must equal exactly 1/11 of taxable portion (cent tolerance).
func CheckGSTArith(inv domain.ExtractedInvoice) domain.CheckResult {
	// Taxable portion = line ex-GST when present; else total * 10/11.
	var taxable decimal.Decimal
	if !inv.LineAmountExGST.IsZero() {
		taxable = inv.LineAmountExGST
	} else if !inv.TotalIncGST.IsZero() {
		taxable = inv.TotalIncGST.Mul(decimal.NewFromInt(10)).Div(decimal.NewFromInt(11))
	} else {
		return fail(CHKGSTArith, "no amounts to recompute GST", nil, nil)
	}
	expected := taxable.Div(decimal.NewFromInt(11)).Round(2)
	stated := inv.GSTAmount.Round(2)
	diff := stated.Sub(expected).Abs()
	tol := decimal.NewFromFloat(0.02) // 2c rounding tolerance for mixed supplies
	computed := map[string]any{
		"taxable":      taxable.StringFixed(2),
		"computed_gst": expected.StringFixed(2),
		"stated_gst":   stated.StringFixed(2),
		"diff":         diff.StringFixed(2),
	}
	if diff.GreaterThan(tol) {
		return fail(CHKGSTArith, fmt.Sprintf("GST mismatch: stated %s computed %s", stated, expected),
			computed, map[string]any{"gst": expected.StringFixed(2)})
	}
	return domain.CheckResult{CheckID: CHKGSTArith, Verdict: domain.VerdictPass, Computed: computed}
}

// CheckGSTABN — ABN checksum + GST-registered at invoice date.
func CheckGSTABN(ctx Context) domain.CheckResult {
	abn := domain.NormaliseABN(ctx.Invoice.SupplierABN)
	if !domain.ValidABN(abn) {
		return fail(CHKGSTABN, "supplier ABN failed checksum", map[string]any{"abn": abn}, nil)
	}
	asAt, err := time.Parse("2006-01-02", ctx.Invoice.IssueDate)
	if err != nil {
		return fail(CHKGSTABN, "invalid issue_date", map[string]any{"issue_date": ctx.Invoice.IssueDate}, nil)
	}
	if ctx.ABN == nil {
		return fail(CHKGSTABN, "ABN lookup not configured", nil, nil)
	}
	st, err := ctx.ABN.Lookup(abn, asAt)
	if err != nil {
		return fail(CHKGSTABN, "ABN lookup error: "+err.Error(), map[string]any{"abn": abn}, nil)
	}
	computed := map[string]any{
		"abn":             abn,
		"active":          st.Active,
		"gst_registered":  st.GSTRegistered,
		"as_at":           asAt.Format("2006-01-02"),
	}
	if !st.Active {
		return fail(CHKGSTABN, "supplier ABN not active", computed, nil)
	}
	if !st.GSTRegistered {
		return fail(CHKGSTABN, "supplier not GST-registered at invoice date", computed, nil)
	}
	if st.GSTEffectiveTo != nil && asAt.After(*st.GSTEffectiveTo) {
		return fail(CHKGSTABN, fmt.Sprintf("supplier GST registration ended %s", st.GSTEffectiveTo.Format("2006-01-02")),
			computed, nil)
	}
	if st.GSTEffectiveFrom != nil && asAt.Before(*st.GSTEffectiveFrom) {
		return fail(CHKGSTABN, "supplier GST registration not yet effective", computed, nil)
	}
	return domain.CheckResult{CheckID: CHKGSTABN, Verdict: domain.VerdictPass, Computed: computed}
}

// CheckDupPayment — same ABN + amount + (invoice number OR date within 5 days) in 180 days.
func CheckDupPayment(ctx Context) domain.CheckResult {
	inv := ctx.Invoice
	abn := domain.NormaliseABN(inv.SupplierABN)
	amount := inv.TotalIncGST
	if amount.IsZero() {
		amount = inv.LineAmountExGST.Add(inv.GSTAmount)
	}
	issue, err := time.Parse("2006-01-02", inv.IssueDate)
	if err != nil {
		return fail(CHKDupPayment, "invalid issue_date", nil, nil)
	}
	normNum := fuzzyInvoiceNum(inv.InvoiceNumber)
	for _, p := range ctx.PriorBills {
		if domain.NormaliseABN(p.SupplierABN) != abn {
			continue
		}
		if !p.Amount.Equal(amount) {
			continue
		}
		days := absDays(issue, p.IssueDate)
		if days > 180 {
			continue
		}
		sameNum := fuzzyInvoiceNum(p.InvoiceNumber) == normNum && normNum != ""
		nearDate := absDays(issue, p.IssueDate) <= 5
		if sameNum || nearDate {
			return fail(CHKDupPayment,
				fmt.Sprintf("duplicate payment suspected vs invoice %s on %s", p.InvoiceNumber, p.IssueDate.Format("2006-01-02")),
				map[string]any{
					"supplier_abn": abn,
					"amount":       amount.String(),
					"prior_number": p.InvoiceNumber,
					"prior_date":   p.IssueDate.Format("2006-01-02"),
				}, nil)
		}
	}
	return pass(CHKDupPayment)
}

// CheckAcctValid — account exists, active, not system/gated, tax code permitted.
func CheckAcctValid(ctx Context) domain.CheckResult {
	code := strings.TrimSpace(ctx.Invoice.AccountCode)
	if code == "" {
		return fail(CHKAcctValid, "account_code missing", nil, nil)
	}
	if ctx.Chart == nil {
		return fail(CHKAcctValid, "chart not configured", nil, nil)
	}
	acct, ok := ctx.Chart.Get(ctx.ClientID, code)
	if !ok {
		return fail(CHKAcctValid, "account not found: "+code, map[string]any{"code": code}, nil)
	}
	computed := map[string]any{
		"code":   acct.Code,
		"active": acct.Active,
		"gated":  acct.Gated,
		"system": acct.SystemAccount,
	}
	if !acct.Active {
		return fail(CHKAcctValid, "account inactive", computed, nil)
	}
	if acct.SystemAccount {
		return fail(CHKAcctValid, "system account not permitted for coding", computed, nil)
	}
	if acct.Gated {
		return fail(CHKAcctValid, "gated account requires elevated review", computed, nil)
	}
	tax := strings.TrimSpace(ctx.Invoice.TaxCode)
	if tax == "" {
		return fail(CHKAcctValid, "tax_code missing", computed, nil)
	}
	allowed := false
	for _, a := range acct.AllowedTaxCodes {
		if strings.EqualFold(a, tax) {
			allowed = true
			break
		}
	}
	if !allowed {
		return fail(CHKAcctValid, fmt.Sprintf("tax code %s not permitted for account %s", tax, code),
			computed, map[string]any{"allowed_tax_codes": acct.AllowedTaxCodes})
	}
	return domain.CheckResult{CheckID: CHKAcctValid, Verdict: domain.VerdictPass, Computed: computed}
}

func pass(id string, computed ...map[string]any) domain.CheckResult {
	r := domain.CheckResult{CheckID: id, Verdict: domain.VerdictPass}
	if len(computed) > 0 {
		r.Computed = computed[0]
	}
	return r
}

func fail(id, detail string, computed, expected map[string]any) domain.CheckResult {
	return domain.CheckResult{
		CheckID:  id,
		Verdict:  domain.VerdictFail,
		Detail:   detail,
		Computed: computed,
		Expected: expected,
	}
}

func fuzzyInvoiceNum(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func absDays(a, b time.Time) int {
	d := a.Sub(b)
	if d < 0 {
		d = -d
	}
	return int(d.Hours() / 24)
}

// AnyBlocking returns true if any check failed.
func AnyBlocking(results []domain.CheckResult) bool {
	for _, r := range results {
		if r.Blocks() {
			return true
		}
	}
	return false
}
