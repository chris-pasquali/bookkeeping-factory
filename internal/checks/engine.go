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
	CHKInvFields  = "CHK-INV-FIELDS"
	CHKInv1000    = "CHK-INV-1000"
	CHKGSTArith   = "CHK-GST-ARITH"
	CHKGSTABN     = "CHK-GST-ABN"
	CHKDupPayment = "CHK-DUP-PAYMENT"
	CHKAcctValid  = "CHK-ACCT-VALID"
)

// ABNLookup looks up supplier GST registration at a date.
type ABNLookup interface {
	Lookup(abn string, asAt time.Time) (ABNStatus, error)
}

// ABNStatus from the local mirror / ABR.
type ABNStatus struct {
	ABN              string
	EntityName       string
	Active           bool
	GSTRegistered    bool
	GSTEffectiveFrom *time.Time
	GSTEffectiveTo   *time.Time
}

// PriorBill is one earlier bill for duplicate and fraud checks.
// Bank fields are vault tokens, never raw BSB or account numbers.
type PriorBill struct {
	SupplierABN   string
	SupplierName  string
	InvoiceNumber string
	Amount        decimal.Decimal
	IssueDate     time.Time
	BSBToken      string
	AccountToken  string
}

// Chart is the account chart for a client.
type Chart interface {
	Get(clientID, code string) (domain.Account, bool)
}

// Context supplies deterministic inputs for checks.
// Supplier and bank fields are this client's data only. Bank values are tokens.
type Context struct {
	Invoice           domain.ExtractedInvoice
	ClientID          string
	ABN               ABNLookup
	Chart             Chart
	PriorBills        []PriorBill
	History           []PriorBill
	Suppliers         []SupplierRef
	SourceText        string
	BankBSBToken      string
	BankAccountToken  string
	ApprovalThreshold decimal.Decimal
	Now               time.Time
}

// Engine runs the Phase 0 check suite.
type Engine struct{}

func NewEngine() *Engine { return &Engine{} }

// RunAll executes the invoice checks and the fraud checks.
// A FAIL blocks. A WARN is recorded and does not block.
func (e *Engine) RunAll(ctx Context) []domain.CheckResult {
	return []domain.CheckResult{
		CheckInvFields(ctx.Invoice),
		CheckInv1000(ctx.Invoice),
		CheckGSTArith(ctx.Invoice),
		CheckGSTABN(ctx),
		CheckDupPayment(ctx),
		CheckAcctValid(ctx),
		CheckFraudBank(ctx),
		CheckFraudNewSupplier(ctx),
		CheckFraudLookalike(ctx),
		CheckFraudABNName(ctx),
		CheckFraudABNStatus(ctx),
		CheckFraudNearDup(ctx),
		CheckFraudSplit(ctx),
		CheckFraudAmount(ctx),
		CheckFraudRound(ctx),
		CheckFraudDate(ctx),
		CheckFraudRemit(ctx),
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
	// A stated GST amount is required on taxable invoices. GST-free (FRE) and
	// BAS Excluded supplies satisfy the field with a zero GST amount; the
	// arithmetic check enforces that zero.
	if !gstFieldSatisfied(inv) {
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
		return pass(CHKInv1000, map[string]any{"total": total.StringFixed(2), "threshold_applies": false})
	}
	if strings.TrimSpace(inv.BuyerName) == "" && !domain.ValidABN(inv.BuyerABN) {
		return fail(CHKInv1000, "sale of $1,000 or more needs the buyer's name or ABN",
			map[string]any{"total": total.StringFixed(2)},
			map[string]any{"buyer_name_or_abn": "required"})
	}
	return pass(CHKInv1000, map[string]any{"total": total.StringFixed(2), "threshold_applies": true})
}

// gstTolerance is the cent tolerance for mixed supplies and half-up rounding.
// Two cents, expressed as an exact decimal (not a float).
var gstTolerance = decimal.RequireFromString("0.02")

// isZeroRated reports GST-free and BAS-excluded tax codes.
func isZeroRated(taxCode string) bool {
	switch strings.ToUpper(strings.TrimSpace(taxCode)) {
	case "FRE", "BAS EXCLUDED":
		return true
	default:
		return false
	}
}

func gstFieldSatisfied(inv domain.ExtractedInvoice) bool {
	if inv.GSTInclusiveNote || isZeroRated(inv.TaxCode) {
		return true
	}
	return !inv.GSTAmount.IsZero()
}

// roundMoney rounds half away from zero to the cent (shopspring Decimal.Round).
func roundMoney(d decimal.Decimal) decimal.Decimal {
	return d.Round(2)
}

// CheckGSTArith — Australian GST is 10% of the ex-GST amount, which is also
// 1/11 of the GST-inclusive total. FRE and BAS Excluded must be zero GST with
// ex-GST equal to the total. Taxable invoices must also satisfy ex-GST + GST = total.
func CheckGSTArith(inv domain.ExtractedInvoice) domain.CheckResult {
	ex := roundMoney(inv.LineAmountExGST)
	stated := roundMoney(inv.GSTAmount)
	total := roundMoney(inv.TotalIncGST)

	if isZeroRated(inv.TaxCode) {
		computed := map[string]any{
			"tax_code":   strings.TrimSpace(inv.TaxCode),
			"ex_gst":     ex.StringFixed(2),
			"stated_gst": stated.StringFixed(2),
			"total":      total.StringFixed(2),
		}
		if !stated.IsZero() {
			return fail(CHKGSTArith, fmt.Sprintf("%s invoice must have GST 0.00, stated %s", strings.TrimSpace(inv.TaxCode), stated.StringFixed(2)),
				computed, map[string]any{"gst": "0.00", "total": ex.StringFixed(2)})
		}
		if !ex.Equal(total) {
			return fail(CHKGSTArith, fmt.Sprintf("%s invoice ex-GST %s must equal total %s", strings.TrimSpace(inv.TaxCode), ex.StringFixed(2), total.StringFixed(2)),
				computed, map[string]any{"gst": "0.00", "total": ex.StringFixed(2)})
		}
		return domain.CheckResult{CheckID: CHKGSTArith, Verdict: domain.VerdictPass, Computed: computed}
	}

	var expected decimal.Decimal
	var basis string
	switch {
	case !ex.IsZero():
		expected = roundMoney(ex.Div(decimal.NewFromInt(10)))
		basis = "ex_gst/10"
	case !total.IsZero():
		expected = roundMoney(total.Div(decimal.NewFromInt(11)))
		basis = "total/11"
	default:
		return fail(CHKGSTArith, "no amounts to recompute GST", nil, nil)
	}
	gstDiff := stated.Sub(expected).Abs()
	computed := map[string]any{
		"basis":        basis,
		"ex_gst":       ex.StringFixed(2),
		"total":        total.StringFixed(2),
		"computed_gst": expected.StringFixed(2),
		"stated_gst":   stated.StringFixed(2),
		"diff":         gstDiff.StringFixed(2),
	}
	expectedMap := map[string]any{"gst": expected.StringFixed(2)}
	if gstDiff.GreaterThan(gstTolerance) {
		return fail(CHKGSTArith, fmt.Sprintf("GST mismatch: stated %s computed %s", stated.StringFixed(2), expected.StringFixed(2)),
			computed, expectedMap)
	}
	// When the ex-GST amount is present, the three figures have to foot.
	if !ex.IsZero() {
		sumDiff := ex.Add(stated).Sub(total).Abs()
		computed["sum_diff"] = sumDiff.StringFixed(2)
		expectedMap["total"] = ex.Add(expected).StringFixed(2)
		if sumDiff.GreaterThan(gstTolerance) {
			return fail(CHKGSTArith,
				fmt.Sprintf("total mismatch: ex-GST %s + GST %s = %s, stated total %s",
					ex.StringFixed(2), stated.StringFixed(2), ex.Add(stated).StringFixed(2), total.StringFixed(2)),
				computed, expectedMap)
		}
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
		"abn":            abn,
		"active":         st.Active,
		"gst_registered": st.GSTRegistered,
		"as_at":          asAt.Format("2006-01-02"),
	}
	if !st.Active {
		return fail(CHKGSTABN, "supplier ABN is not active", computed, nil)
	}
	// Say when registration ended before the generic "not registered" line.
	// The mirror clears GSTRegistered once the end date has passed, and still
	// returns that date.
	if st.GSTEffectiveTo != nil && asAt.After(*st.GSTEffectiveTo) {
		ended := st.GSTEffectiveTo.Format("2 January 2006")
		computed["gst_effective_to"] = st.GSTEffectiveTo.Format("2006-01-02")
		return fail(CHKGSTABN, "supplier GST registration ended "+ended, computed,
			map[string]any{"gst_effective_to": st.GSTEffectiveTo.Format("2006-01-02")})
	}
	if st.GSTEffectiveFrom != nil && asAt.Before(*st.GSTEffectiveFrom) {
		return fail(CHKGSTABN, "supplier GST registration was not yet effective on the invoice date", computed, nil)
	}
	if !st.GSTRegistered {
		return fail(CHKGSTABN, "supplier was not GST-registered on the invoice date", computed, nil)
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
				fmt.Sprintf("possible duplicate of invoice %s dated %s (same supplier and amount)", p.InvoiceNumber, p.IssueDate.Format("2 January 2006")),
				map[string]any{
					"supplier_abn": abn,
					"amount":       amount.StringFixed(2),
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
		Severity: domain.SeverityBlock,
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
