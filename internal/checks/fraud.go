package checks

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/shopspring/decimal"
)

// Fraud check IDs. The model never decides these and never does the arithmetic.
const (
	CHKFraudBank      = "CHK-FRAUD-BANK"
	CHKFraudNew       = "CHK-FRAUD-NEW"
	CHKFraudLookalike = "CHK-FRAUD-LOOKALIKE"
	CHKFraudABNName   = "CHK-FRAUD-ABNNAME"
	CHKFraudABNStatus = "CHK-FRAUD-ABNSTATUS"
	CHKFraudNearDup   = "CHK-FRAUD-NEARDUP"
	CHKFraudSplit     = "CHK-FRAUD-SPLIT"
	CHKFraudAmount    = "CHK-FRAUD-AMOUNT"
	CHKFraudRound     = "CHK-FRAUD-ROUND"
	CHKFraudDate      = "CHK-FRAUD-DATE"
	CHKFraudRemit     = "CHK-FRAUD-REMIT"
)

// SupplierRef is one supplier on this client's master. Bank fields are tokens.
type SupplierRef struct {
	Name          string
	ABN           string
	BSBToken      string
	AccountToken  string
	TypicalAmount decimal.Decimal
	PaymentCount  int
}

// lookalikeRatio is 1 - levenshtein/maxlen. 0.85 catches a one-word slip
// ("plumbers" / "plumbing") and leaves "Yarra Fresh" distinct from "Yarra Energy".
const lookalikeRatio = 0.85

// defaultApprovalThreshold is the GST-inclusive amount a split tries to stay under.
var defaultApprovalThreshold = decimal.NewFromInt(1000)

var splitBand = decimal.RequireFromString("0.80")

var remitPhrases = []string{
	"new bank details",
	"updated bank details",
	"bank details have changed",
	"change of bank",
	"account has changed",
	"new account details",
	"please remit",
	"remittance advice",
	"urgent payment",
	"pay immediately",
	"payment instruction",
	"pay urgently",
}

// CheckFraudBank blocks when the invoice's tokenised BSB or account differs
// from the supplier master or from an earlier bill for this client.
// Raw numbers are not read and are not written into the evidence.
func CheckFraudBank(ctx Context) domain.CheckResult {
	abn := domain.NormaliseABN(ctx.Invoice.SupplierABN)
	if abn == "" {
		return pass(CHKFraudBank)
	}
	invBSB := strings.TrimSpace(ctx.BankBSBToken)
	invAcct := strings.TrimSpace(ctx.BankAccountToken)
	if invBSB == "" && invAcct == "" {
		return pass(CHKFraudBank)
	}
	master, hasMaster := findSupplier(ctx.Suppliers, abn)
	var masterBSB, masterAcct string
	if hasMaster {
		masterBSB, masterAcct = master.BSBToken, master.AccountToken
	}
	var histBSB, histAcct, histInv string
	for _, p := range peers(ctx) {
		if domain.NormaliseABN(p.SupplierABN) != abn {
			continue
		}
		if p.BSBToken != "" {
			histBSB = p.BSBToken
		}
		if p.AccountToken != "" {
			histAcct = p.AccountToken
		}
		if p.InvoiceNumber != "" {
			histInv = p.InvoiceNumber
		}
	}
	bsbChanged := tokenChanged(invBSB, masterBSB) || tokenChanged(invBSB, histBSB)
	acctChanged := tokenChanged(invAcct, masterAcct) || tokenChanged(invAcct, histAcct)
	if !bsbChanged && !acctChanged {
		return pass(CHKFraudBank)
	}
	what := []string{}
	computed := map[string]any{}
	if bsbChanged {
		what = append(what, "BSB")
		computed["invoice_bsb_token"] = invBSB
		if masterBSB != "" && masterBSB != invBSB {
			computed["master_bsb_token"] = masterBSB
		}
		if histBSB != "" && histBSB != invBSB {
			computed["history_bsb_token"] = histBSB
		}
	}
	if acctChanged {
		what = append(what, "account")
		computed["invoice_account_token"] = invAcct
		if masterAcct != "" && masterAcct != invAcct {
			computed["master_account_token"] = masterAcct
		}
		if histAcct != "" && histAcct != invAcct {
			computed["history_account_token"] = histAcct
		}
	}
	if histInv != "" {
		computed["earlier_invoice"] = histInv
	}
	computed["compared"] = "token"
	return block(CHKFraudBank,
		fmt.Sprintf("Supplier %s token differs from the master or from an earlier bill for this client. Confirm the change out of band before paying. The account number is not shown.", strings.Join(what, " and ")),
		computed)
}

// CheckFraudNewSupplier warns on the first bill from a supplier that is not on this client's master.
func CheckFraudNewSupplier(ctx Context) domain.CheckResult {
	abn := domain.NormaliseABN(ctx.Invoice.SupplierABN)
	if !domain.ValidABN(abn) {
		return pass(CHKFraudNew)
	}
	if _, ok := findSupplier(ctx.Suppliers, abn); ok {
		return pass(CHKFraudNew)
	}
	for _, p := range peers(ctx) {
		if domain.NormaliseABN(p.SupplierABN) == abn {
			return pass(CHKFraudNew)
		}
	}
	return warn(CHKFraudNew, "First bill from this supplier for this client. Confirm who they are before paying.",
		map[string]any{"supplier_name": strings.TrimSpace(ctx.Invoice.SupplierName), "supplier_abn": abn})
}

// CheckFraudLookalike blocks a name or ABN that is close to a different supplier on this client's master.
func CheckFraudLookalike(ctx Context) domain.CheckResult {
	name := normaliseName(ctx.Invoice.SupplierName)
	abn := domain.NormaliseABN(ctx.Invoice.SupplierABN)
	if name == "" && abn == "" {
		return pass(CHKFraudLookalike)
	}
	for _, s := range ctx.Suppliers {
		otherABN := domain.NormaliseABN(s.ABN)
		if otherABN != "" && otherABN == abn {
			continue
		}
		if abn != "" && otherABN != "" && abnHamming(abn, otherABN) == 1 {
			return block(CHKFraudLookalike,
				fmt.Sprintf("Supplier ABN is one digit off %s (%s) on this client's master.", s.Name, formatABNDisplay(otherABN)),
				map[string]any{"matched_supplier": s.Name, "matched_abn": otherABN, "reason": "abn-one-digit"})
		}
		otherName := normaliseName(s.Name)
		if name != "" && otherName != "" && nameSimilar(name, otherName) {
			return block(CHKFraudLookalike,
				fmt.Sprintf("Supplier name is close to %s on this client's master, but the ABN is different.", s.Name),
				map[string]any{
					"invoice_name":     strings.TrimSpace(ctx.Invoice.SupplierName),
					"matched_supplier": s.Name,
					"matched_abn":      otherABN,
					"reason":           "name",
				})
		}
	}
	return pass(CHKFraudLookalike)
}

// CheckFraudABNName blocks when the invoice name does not match the ABN Lookup entity name.
func CheckFraudABNName(ctx Context) domain.CheckResult {
	invoiceName := strings.TrimSpace(ctx.Invoice.SupplierName)
	abn := domain.NormaliseABN(ctx.Invoice.SupplierABN)
	if invoiceName == "" || !domain.ValidABN(abn) || ctx.ABN == nil {
		return pass(CHKFraudABNName)
	}
	asAt, err := time.Parse("2006-01-02", ctx.Invoice.IssueDate)
	if err != nil {
		return pass(CHKFraudABNName)
	}
	st, err := ctx.ABN.Lookup(abn, asAt)
	if err != nil || strings.TrimSpace(st.EntityName) == "" {
		return pass(CHKFraudABNName)
	}
	if namesAgree(invoiceName, st.EntityName) {
		return pass(CHKFraudABNName)
	}
	return block(CHKFraudABNName,
		fmt.Sprintf("Invoice name %q does not match the ABN Lookup name %q.", invoiceName, st.EntityName),
		map[string]any{"invoice_name": invoiceName, "lookup_name": st.EntityName, "supplier_abn": abn})
}

// CheckFraudABNStatus blocks a cancelled ABN, or GST charged by a supplier who is not GST-registered.
func CheckFraudABNStatus(ctx Context) domain.CheckResult {
	abn := domain.NormaliseABN(ctx.Invoice.SupplierABN)
	if !domain.ValidABN(abn) || ctx.ABN == nil {
		return pass(CHKFraudABNStatus)
	}
	asAt, err := time.Parse("2006-01-02", ctx.Invoice.IssueDate)
	if err != nil {
		return pass(CHKFraudABNStatus)
	}
	st, err := ctx.ABN.Lookup(abn, asAt)
	if err != nil {
		return pass(CHKFraudABNStatus)
	}
	computed := map[string]any{
		"supplier_abn":   abn,
		"active":         st.Active,
		"gst_registered": st.GSTRegistered,
		"as_at":          asAt.Format("2006-01-02"),
	}
	if !st.Active {
		return block(CHKFraudABNStatus, "Supplier ABN is cancelled. Do not pay this bill.", computed)
	}
	if chargingGST(ctx.Invoice) && !st.GSTRegistered {
		if st.GSTEffectiveTo != nil {
			computed["gst_effective_to"] = st.GSTEffectiveTo.Format("2006-01-02")
			return block(CHKFraudABNStatus,
				"Invoice charges GST but the supplier's GST registration ended "+st.GSTEffectiveTo.Format("2 January 2006")+".",
				computed)
		}
		return block(CHKFraudABNStatus, "Invoice charges GST but the supplier is not GST-registered.", computed)
	}
	return pass(CHKFraudABNStatus)
}

// CheckFraudNearDup blocks the same supplier and amount with a different invoice number,
// or the same invoice number on a different supplier.
func CheckFraudNearDup(ctx Context) domain.CheckResult {
	inv := ctx.Invoice
	abn := domain.NormaliseABN(inv.SupplierABN)
	amount := invoiceAmount(inv)
	issue, err := time.Parse("2006-01-02", inv.IssueDate)
	if err != nil {
		return pass(CHKFraudNearDup)
	}
	num := fuzzyInvoiceNum(inv.InvoiceNumber)
	for _, p := range peers(ctx) {
		if absDays(issue, p.IssueDate) > 180 {
			continue
		}
		sameABN := abn != "" && domain.NormaliseABN(p.SupplierABN) == abn
		sameNum := num != "" && fuzzyInvoiceNum(p.InvoiceNumber) == num
		if sameABN && sameNum {
			continue
		}
		if sameABN && amount.Equal(p.Amount) && num != "" && fuzzyInvoiceNum(p.InvoiceNumber) != "" && !sameNum {
			return block(CHKFraudNearDup,
				fmt.Sprintf("Same supplier and amount as invoice %s dated %s, with a different invoice number.", p.InvoiceNumber, p.IssueDate.Format("2 January 2006")),
				map[string]any{
					"amount":          amount.StringFixed(2),
					"earlier_invoice": p.InvoiceNumber,
					"earlier_date":    p.IssueDate.Format("2006-01-02"),
					"this_invoice":    inv.InvoiceNumber,
					"supplier_abn":    abn,
				})
		}
		if sameNum && !sameABN && domain.NormaliseABN(p.SupplierABN) != "" {
			other := p.SupplierName
			if other == "" {
				other = formatABNDisplay(domain.NormaliseABN(p.SupplierABN))
			}
			return block(CHKFraudNearDup,
				fmt.Sprintf("Invoice number %s also appears on %s.", inv.InvoiceNumber, other),
				map[string]any{
					"invoice_number": inv.InvoiceNumber,
					"other_supplier": other,
					"other_abn":      domain.NormaliseABN(p.SupplierABN),
					"earlier_date":   p.IssueDate.Format("2006-01-02"),
				})
		}
	}
	return pass(CHKFraudNearDup)
}

// CheckFraudSplit blocks a cluster of bills from one supplier sitting just under the approval threshold.
func CheckFraudSplit(ctx Context) domain.CheckResult {
	threshold := ctx.ApprovalThreshold
	if !threshold.IsPositive() {
		threshold = defaultApprovalThreshold
	}
	amount := invoiceAmount(ctx.Invoice)
	if !inSplitBand(amount, threshold) {
		return pass(CHKFraudSplit)
	}
	issue, err := time.Parse("2006-01-02", ctx.Invoice.IssueDate)
	if err != nil {
		return pass(CHKFraudSplit)
	}
	abn := domain.NormaliseABN(ctx.Invoice.SupplierABN)
	if abn == "" {
		return pass(CHKFraudSplit)
	}
	var peersHit []PriorBill
	sum := amount
	for _, p := range peers(ctx) {
		if domain.NormaliseABN(p.SupplierABN) != abn {
			continue
		}
		if fuzzyInvoiceNum(p.InvoiceNumber) == fuzzyInvoiceNum(ctx.Invoice.InvoiceNumber) && fuzzyInvoiceNum(p.InvoiceNumber) != "" {
			continue
		}
		if absDays(issue, p.IssueDate) > 14 {
			continue
		}
		if !inSplitBand(p.Amount, threshold) {
			continue
		}
		peersHit = append(peersHit, p)
		sum = sum.Add(p.Amount)
	}
	if len(peersHit) == 0 || sum.LessThan(threshold) {
		return pass(CHKFraudSplit)
	}
	numbers := make([]string, 0, len(peersHit))
	amounts := make([]string, 0, len(peersHit))
	for _, p := range peersHit {
		numbers = append(numbers, p.InvoiceNumber)
		amounts = append(amounts, p.Amount.StringFixed(2))
	}
	return block(CHKFraudSplit,
		fmt.Sprintf("This bill is just under the $%s approval threshold, and so is %s from the same supplier within 14 days. Together they are $%s.",
			threshold.StringFixed(0), strings.Join(numbers, ", "), sum.StringFixed(2)),
		map[string]any{
			"threshold":       threshold.StringFixed(2),
			"this_amount":     amount.StringFixed(2),
			"other_invoices":  numbers,
			"other_amounts":   amounts,
			"combined_amount": sum.StringFixed(2),
		})
}

// CheckFraudAmount warns when the total is well outside the supplier's usual amount.
func CheckFraudAmount(ctx Context) domain.CheckResult {
	typical, ok := typicalAmount(ctx)
	if !ok || !typical.IsPositive() {
		return pass(CHKFraudAmount)
	}
	amount := invoiceAmount(ctx.Invoice)
	if !amount.IsPositive() {
		return pass(CHKFraudAmount)
	}
	ratio := amount.Div(typical)
	if ratio.GreaterThanOrEqual(decimal.NewFromInt(3)) || ratio.LessThanOrEqual(decimal.RequireFromString("0.25")) {
		return warn(CHKFraudAmount,
			fmt.Sprintf("Total $%s is %s× this supplier's usual $%s.", amount.StringFixed(2), ratio.StringFixed(1), typical.StringFixed(2)),
			map[string]any{
				"amount":         amount.StringFixed(2),
				"typical_amount": typical.StringFixed(2),
				"ratio":          ratio.StringFixed(2),
			})
	}
	return pass(CHKFraudAmount)
}

// CheckFraudRound warns on a total that is an exact hundred dollars at or above $1,000.
func CheckFraudRound(ctx Context) domain.CheckResult {
	amount := invoiceAmount(ctx.Invoice)
	floor := decimal.NewFromInt(1000)
	hundred := decimal.NewFromInt(100)
	if amount.LessThan(floor) {
		return pass(CHKFraudRound)
	}
	if !amount.Equal(amount.Truncate(0)) {
		return pass(CHKFraudRound)
	}
	if !amount.Mod(hundred).IsZero() {
		return pass(CHKFraudRound)
	}
	return warn(CHKFraudRound,
		fmt.Sprintf("Total $%s is a round hundred dollars. Round amounts are easier to slip through.", amount.StringFixed(2)),
		map[string]any{"amount": amount.StringFixed(2)})
}

// CheckFraudDate blocks a future invoice date. It warns on a weekend or national
// public holiday only when this supplier's history is otherwise weekdays.
func CheckFraudDate(ctx Context) domain.CheckResult {
	issue, err := time.Parse("2006-01-02", ctx.Invoice.IssueDate)
	if err != nil {
		return pass(CHKFraudDate)
	}
	now := ctx.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if dateOnly(issue).After(dateOnly(now)) {
		return block(CHKFraudDate,
			fmt.Sprintf("Invoice date %s is in the future.", issue.Format("2 January 2006")),
			map[string]any{"issue_date": issue.Format("2006-01-02"), "as_of": dateOnly(now).Format("2006-01-02"), "reason": "future"})
	}
	off, label := offDay(issue)
	if !off {
		return pass(CHKFraudDate)
	}
	abn := domain.NormaliseABN(ctx.Invoice.SupplierABN)
	weekdayN, offN := 0, 0
	for _, p := range peers(ctx) {
		if domain.NormaliseABN(p.SupplierABN) != abn || p.IssueDate.IsZero() {
			continue
		}
		if isOff, _ := offDay(p.IssueDate); isOff {
			offN++
		} else {
			weekdayN++
		}
	}
	if weekdayN < 2 || offN > 0 {
		return pass(CHKFraudDate)
	}
	return warn(CHKFraudDate,
		fmt.Sprintf("Invoice date %s is a %s. This supplier's earlier bills are weekdays.", issue.Format("2 January 2006"), label),
		map[string]any{"issue_date": issue.Format("2006-01-02"), "reason": label, "weekday_history": weekdayN})
}

// CheckFraudRemit blocks payment-instruction language such as "new bank details" or "urgent payment".
// The evidence is the phrase, not a snippet that could contain an account number.
func CheckFraudRemit(ctx Context) domain.CheckResult {
	hay := strings.ToLower(ctx.SourceText + "\n" + ctx.Invoice.Description)
	for _, phrase := range remitPhrases {
		if strings.Contains(hay, phrase) {
			return block(CHKFraudRemit,
				fmt.Sprintf("The invoice tells you to change how you pay (%q). Treat that as a request to confirm out of band.", phrase),
				map[string]any{"phrase": phrase})
		}
	}
	return pass(CHKFraudRemit)
}

func block(id, detail string, computed map[string]any) domain.CheckResult {
	return domain.CheckResult{
		CheckID: id, Verdict: domain.VerdictFail, Severity: domain.SeverityBlock,
		Detail: detail, Computed: computed,
	}
}

func warn(id, detail string, computed map[string]any) domain.CheckResult {
	return domain.CheckResult{
		CheckID: id, Verdict: domain.VerdictWarn, Severity: domain.SeverityWarn,
		Detail: detail, Computed: computed,
	}
}

func tokenChanged(invoice, prior string) bool {
	return invoice != "" && prior != "" && invoice != prior
}

func findSupplier(list []SupplierRef, abn string) (SupplierRef, bool) {
	for _, s := range list {
		if domain.NormaliseABN(s.ABN) == abn {
			return s, true
		}
	}
	return SupplierRef{}, false
}

func peers(ctx Context) []PriorBill {
	seen := map[string]bool{}
	var out []PriorBill
	add := func(p PriorBill) {
		key := domain.NormaliseABN(p.SupplierABN) + "|" + fuzzyInvoiceNum(p.InvoiceNumber) + "|" + p.Amount.StringFixed(2) + "|" + p.IssueDate.Format("2006-01-02")
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, p)
	}
	for _, p := range ctx.PriorBills {
		add(p)
	}
	for _, p := range ctx.History {
		add(p)
	}
	return out
}

func invoiceAmount(inv domain.ExtractedInvoice) decimal.Decimal {
	if !inv.TotalIncGST.IsZero() {
		return inv.TotalIncGST
	}
	return inv.LineAmountExGST.Add(inv.GSTAmount)
}

func chargingGST(inv domain.ExtractedInvoice) bool {
	if isZeroRated(inv.TaxCode) {
		return false
	}
	return inv.GSTAmount.GreaterThan(decimal.Zero)
}

func inSplitBand(amount, threshold decimal.Decimal) bool {
	low := threshold.Mul(splitBand)
	return !amount.LessThan(low) && amount.LessThan(threshold)
}

func typicalAmount(ctx Context) (decimal.Decimal, bool) {
	abn := domain.NormaliseABN(ctx.Invoice.SupplierABN)
	if s, ok := findSupplier(ctx.Suppliers, abn); ok && s.TypicalAmount.IsPositive() {
		return s.TypicalAmount, true
	}
	var amounts []decimal.Decimal
	for _, p := range peers(ctx) {
		if domain.NormaliseABN(p.SupplierABN) == abn && p.Amount.IsPositive() {
			amounts = append(amounts, p.Amount)
		}
	}
	if len(amounts) < 2 {
		return decimal.Zero, false
	}
	// Median of the recorded amounts. Odd counts take the middle; even counts
	// take the lower of the two middle values so the figure stays a real bill.
	sorted := append([]decimal.Decimal{}, amounts...)
	for i := 1; i < len(sorted); i++ {
		j := i
		for j > 0 && sorted[j].LessThan(sorted[j-1]) {
			sorted[j], sorted[j-1] = sorted[j-1], sorted[j]
			j--
		}
	}
	return sorted[(len(sorted)-1)/2], true
}

func namesAgree(a, b string) bool {
	na, nb := normaliseName(a), normaliseName(b)
	if na == "" || nb == "" {
		return false
	}
	if na == nb || strings.Contains(na, nb) || strings.Contains(nb, na) {
		return true
	}
	return nameSimilar(na, nb)
}

func nameSimilar(a, b string) bool {
	if a == b {
		return false
	}
	n := len([]rune(a))
	m := len([]rune(b))
	if n == 0 || m == 0 {
		return false
	}
	dist := levenshtein(a, b)
	den := n
	if m > den {
		den = m
	}
	ratio := 1 - float64(dist)/float64(den)
	return ratio >= lookalikeRatio
}

func normaliseName(s string) string {
	s = strings.ToLower(s)
	s = strings.ReplaceAll(s, "&", " and ")
	var b strings.Builder
	prevSpace := false
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			prevSpace = false
			continue
		}
		if !prevSpace {
			b.WriteByte(' ')
			prevSpace = true
		}
	}
	s = strings.TrimSpace(b.String())
	for _, suf := range []string{
		" proprietary limited",
		" pty ltd",
		" pty limited",
		" pty",
		" ltd",
		" limited",
		" company",
		" co",
	} {
		s = strings.TrimSpace(strings.TrimSuffix(s, suf))
	}
	return strings.Join(strings.Fields(s), " ")
}

func levenshtein(a, b string) int {
	ar := []rune(a)
	br := []rune(b)
	n, m := len(ar), len(br)
	if n == 0 {
		return m
	}
	if m == 0 {
		return n
	}
	prev := make([]int, m+1)
	cur := make([]int, m+1)
	for j := 0; j <= m; j++ {
		prev[j] = j
	}
	for i := 1; i <= n; i++ {
		cur[0] = i
		for j := 1; j <= m; j++ {
			cost := 0
			if ar[i-1] != br[j-1] {
				cost = 1
			}
			del := prev[j] + 1
			ins := cur[j-1] + 1
			sub := prev[j-1] + cost
			cur[j] = del
			if ins < cur[j] {
				cur[j] = ins
			}
			if sub < cur[j] {
				cur[j] = sub
			}
		}
		prev, cur = cur, prev
	}
	return prev[m]
}

func abnHamming(a, b string) int {
	if len(a) != 11 || len(b) != 11 {
		return -1
	}
	d := 0
	for i := 0; i < 11; i++ {
		if a[i] != b[i] {
			d++
		}
	}
	return d
}

func formatABNDisplay(d string) string {
	if len(d) != 11 {
		return d
	}
	return d[0:2] + " " + d[2:5] + " " + d[5:8] + " " + d[8:11]
}

func dateOnly(t time.Time) time.Time {
	y, m, d := t.In(time.UTC).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func offDay(t time.Time) (bool, string) {
	if name, ok := auNationalHoliday(t); ok {
		return true, name
	}
	switch t.Weekday() {
	case time.Saturday:
		return true, "Saturday"
	case time.Sunday:
		return true, "Sunday"
	default:
		return false, ""
	}
}

func auNationalHoliday(t time.Time) (string, bool) {
	switch t.Format("01-02") {
	case "01-01":
		return "New Year's Day", true
	case "01-26":
		return "Australia Day", true
	case "04-25":
		return "Anzac Day", true
	case "12-25":
		return "Christmas Day", true
	case "12-26":
		return "Boxing Day", true
	default:
		return "", false
	}
}
