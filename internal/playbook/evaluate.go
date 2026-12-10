package playbook

import (
	"fmt"
	"sort"
	"strings"

	"github.com/chris-pasquali/bookkeeping-factory/internal/checks"
	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/shopspring/decimal"
)

const (
	checkGSTFree         = "CHK-PLAY-GST-FREE"
	checkInputTaxed      = "CHK-PLAY-INPUT-TAXED"
	checkBASExcluded     = "CHK-PLAY-BAS-EXCLUDED"
	checkInv8250         = "CHK-PLAY-INV-8250"
	checkInvUnder1000    = "CHK-PLAY-INV-UNDER-1000"
	checkInv1000         = "CHK-PLAY-INV-1000"
	checkGSTABN          = "CHK-PLAY-GST-ABN"
	checkGSTArith        = "CHK-PLAY-GST-ARITH"
	checkDup             = "CHK-PLAY-DUP"
	checkPrior           = "CHK-PLAY-PRIOR-PERIOD"
	checkPeriodIdentity  = "CHK-PLAY-PERIOD-IDENTITY"
	checkPeriodMix       = "CHK-PLAY-PERIOD-MIX"
	checkPeriodBAS       = "CHK-PLAY-PERIOD-BAS-EXCLUDED"
	checkPeriod8250      = "CHK-PLAY-PERIOD-INV-8250"
	checkPeriodUnder1000 = "CHK-PLAY-PERIOD-INV-UNDER-1000"
	checkPeriod1000      = "CHK-PLAY-PERIOD-INV-1000"
	checkPeriodABN       = "CHK-PLAY-PERIOD-GST-ABN"
	checkPeriodArith     = "CHK-PLAY-PERIOD-GST-ARITH"
	checkPeriodDup       = "CHK-PLAY-PERIOD-DUP"
	checkPeriodPrior     = "CHK-PLAY-PERIOD-PRIOR"
	checkPeriodSubtotal  = "CHK-PLAY-PERIOD-SUBTOTAL"

	classTaxable     = "taxable"
	classGSTFree     = "gst_free"
	classInputTaxed  = "input_taxed"
	classBASExcluded = "bas_excluded"
	classOther       = "other"
)

var (
	lowValueThreshold = decimal.RequireFromString("82.50")
	buyerThreshold    = decimal.NewFromInt(1000)
)

// Input is the documents a playbook step may read.
// Item is set for an item walk. Items is the client queue for a period walk.
// Source text is never read.
type Input struct {
	Item   *domain.Item
	Items  []domain.Item
	Period Period
}

// StepView is a step plus the check result, before or after it is recorded.
type StepView struct {
	ID           string          `json:"id"`
	Question     string          `json:"question"`
	Resolution   string          `json:"resolution"`
	CheckID      string          `json:"check_id,omitempty"`
	Confirmation bool            `json:"confirmation_required,omitempty"`
	Choices      []OutcomeChoice `json:"choices,omitempty"`
	Outcome      string          `json:"outcome,omitempty"`
	Detail       string          `json:"detail,omitempty"`
	Evidence     map[string]any  `json:"evidence,omitempty"`
	Recorded     *Recorded       `json:"recorded,omitempty"`
}

// Recorded is a step already on the audit trail.
type Recorded struct {
	Outcome         string `json:"outcome"`
	PlaybookVersion string `json:"playbook_version"`
	AgentName       string `json:"agent_name"`
	Hash            string `json:"hash"`
	At              string `json:"at"`
}

type finding struct {
	outcome  string
	detail   string
	evidence map[string]any
}

func knownCheck(id string) bool {
	_, ok := checkers[id]
	return ok
}

var checkers = map[string]func(Input) finding{
	checkGSTFree:         evalGSTFree,
	checkInputTaxed:      evalInputTaxed,
	checkBASExcluded:     evalBASExcluded,
	checkInv8250:         evalInv8250,
	checkInvUnder1000:    evalInvUnder1000,
	checkInv1000:         evalInv1000,
	checkGSTABN:          evalGSTABN,
	checkGSTArith:        evalGSTArith,
	checkDup:             evalDup,
	checkPrior:           evalPrior,
	checkPeriodIdentity:  evalPeriodIdentity,
	checkPeriodMix:       evalPeriodMix,
	checkPeriodBAS:       evalPeriodBAS,
	checkPeriod8250:      evalPeriod8250,
	checkPeriodUnder1000: evalPeriodUnder1000,
	checkPeriod1000:      evalPeriod1000,
	checkPeriodABN:       evalPeriodABN,
	checkPeriodArith:     evalPeriodArith,
	checkPeriodDup:       evalPeriodDup,
	checkPeriodPrior:     evalPeriodPrior,
	checkPeriodSubtotal:  evalPeriodSubtotal,
}

// Evaluate runs every step. Human steps come back without an outcome.
// Deterministic outcomes are ruled_out, present, or blocked.
func Evaluate(book Playbook, in Input) ([]StepView, error) {
	if book.Scope == ScopeItem && in.Item == nil {
		return nil, errStatus(400, "an item is required")
	}
	if in.Period.ID == "" {
		return nil, errStatus(400, "a BAS period is required")
	}
	out := make([]StepView, len(book.Steps))
	for i, step := range book.Steps {
		view := StepView{ID: step.ID, Question: step.Question, Resolution: step.Resolution()}
		switch {
		case step.Deterministic != nil:
			fn := checkers[step.Deterministic.Check]
			if fn == nil {
				return nil, fmt.Errorf("playbook: check %s is not implemented", step.Deterministic.Check)
			}
			found := fn(in)
			view.CheckID = step.Deterministic.Check
			view.Outcome = found.outcome
			view.Detail = found.detail
			view.Evidence = found.evidence
		case step.Human != nil:
			view.Confirmation = true
			view.Choices = append([]OutcomeChoice(nil), step.Human.Outcomes...)
		default:
			return nil, fmt.Errorf("playbook: step %s has no resolution", step.ID)
		}
		out[i] = view
	}
	return out, nil
}

func evalGSTFree(in Input) finding {
	return classFinding(in, classGSTFree,
		"This acquisition is coded GST-free. There is no GST in the price and no credit on this bill. Input-taxed is a different code.",
		"GST-free does not explain this bill.")
}

func evalInputTaxed(in Input) finding {
	it := in.Item
	class := classOf(it.Extraction.TaxCode)
	if class == classOther {
		return blockedClass(it)
	}
	gst := money(it.Extraction.GSTAmount)
	ev := map[string]any{"tax_code": shownTax(it), "gst": gst, "invoice": invoiceNo(*it)}
	if class == classInputTaxed {
		if gst != "0.00" {
			return finding{OutcomePresent,
				fmt.Sprintf("Tax code %s and GST is $%s. An input-taxed purchase has no GST in the price. That GST is not claimable.", shownTax(it), gst),
				ev}
		}
		return finding{OutcomePresent,
			fmt.Sprintf("Tax code %s and GST is 0.00. Input-taxed: no credit on this bill. GST-free is a different code.", shownTax(it)),
			ev}
	}
	return finding{OutcomeRuledOut,
		fmt.Sprintf("Tax code %s. Input-taxed does not explain this bill.", shownTax(it)),
		ev}
}

func evalBASExcluded(in Input) finding {
	it := in.Item
	class := classOf(it.Extraction.TaxCode)
	phrase := basPhrase(it.Extraction.Description)
	ev := map[string]any{"tax_code": shownTax(it), "invoice": invoiceNo(*it)}
	if phrase != "" {
		ev["phrase"] = phrase
	}
	if class == classBASExcluded {
		return finding{OutcomePresent,
			fmt.Sprintf("Tax code %s. This item is kept out of the GST labels.", shownTax(it)),
			ev}
	}
	if phrase != "" && class != classOther {
		return finding{OutcomePresent,
			fmt.Sprintf("The description matches a BAS-excluded item (%s) but the tax code is %s. That coding would treat a non-GST amount as GST.", phrase, shownTax(it)),
			ev}
	}
	if class == classOther {
		return blockedClass(it)
	}
	return finding{OutcomeRuledOut,
		fmt.Sprintf("Tax code %s. A BAS-excluded item does not explain this bill.", shownTax(it)),
		ev}
}

func evalInv8250(in Input) finding {
	it := in.Item
	price := priceOf(it.Extraction)
	ev := map[string]any{"price": price, "invoice": invoiceNo(*it), "threshold": "82.50"}
	if decimal.RequireFromString(price).LessThanOrEqual(lowValueThreshold) {
		return finding{OutcomePresent,
			fmt.Sprintf("Price $%s is $82.50 or less. A tax invoice is not required. Some evidence of the purchase still is.", price),
			ev}
	}
	return finding{OutcomeRuledOut,
		fmt.Sprintf("Price $%s is over $82.50. The low-value exception does not apply.", price),
		ev}
}

func evalInvUnder1000(in Input) finding {
	it := in.Item
	price := decimal.RequireFromString(priceOf(it.Extraction))
	ev := map[string]any{"price": price.StringFixed(2), "invoice": invoiceNo(*it)}
	if !price.GreaterThan(lowValueThreshold) || !price.LessThan(buyerThreshold) {
		return finding{OutcomeRuledOut,
			fmt.Sprintf("Price $%s is not over $82.50 and under $1,000. The particulars test does not apply.", price.StringFixed(2)),
			ev}
	}
	check, ok := checkByID(it.CheckResults, checks.CHKInvFields)
	if !ok {
		return finding{OutcomeBlocked, "CHK-INV-FIELDS has not been run, so the particulars cannot be ruled out.", ev}
	}
	ev["check"] = checks.CHKInvFields
	ev["verdict"] = check.Verdict
	if check.Verdict == domain.VerdictFail {
		return finding{OutcomePresent,
			fmt.Sprintf("Price $%s is over $82.50 and under $1,000, and %s failed. %s", price.StringFixed(2), checks.CHKInvFields, check.Detail),
			ev}
	}
	return finding{OutcomeRuledOut,
		fmt.Sprintf("Price $%s is in that band and %s passed. Missing particulars do not explain this bill.", price.StringFixed(2), checks.CHKInvFields),
		ev}
}

func evalInv1000(in Input) finding {
	it := in.Item
	price := decimal.RequireFromString(priceOf(it.Extraction))
	ev := map[string]any{"price": price.StringFixed(2), "invoice": invoiceNo(*it)}
	if price.LessThan(buyerThreshold) {
		return finding{OutcomeRuledOut,
			fmt.Sprintf("Price $%s is under $1,000. The buyer-identity rule does not apply.", price.StringFixed(2)),
			ev}
	}
	check, ok := checkByID(it.CheckResults, checks.CHKInv1000)
	if !ok {
		return finding{OutcomeBlocked, "CHK-INV-1000 has not been run, so buyer identity cannot be ruled out.", ev}
	}
	ev["check"] = checks.CHKInv1000
	ev["verdict"] = check.Verdict
	if check.Verdict == domain.VerdictFail {
		return finding{OutcomePresent,
			fmt.Sprintf("Price $%s is $1,000 or more and %s failed. %s", price.StringFixed(2), checks.CHKInv1000, check.Detail),
			ev}
	}
	return finding{OutcomeRuledOut,
		fmt.Sprintf("Price $%s is $1,000 or more and %s passed. A missing buyer does not explain this bill.", price.StringFixed(2), checks.CHKInv1000),
		ev}
}

func evalGSTABN(in Input) finding {
	return engineStep(in.Item, checks.CHKGSTABN,
		"The supplier was not GST-registered on the invoice date.",
		"The supplier was GST-registered on the invoice date, so registration does not explain this bill.")
}

func evalGSTArith(in Input) finding {
	it := in.Item
	outcome, detail := gstArith(*it)
	return finding{outcome, detail, map[string]any{
		"invoice":  invoiceNo(*it),
		"tax_code": shownTax(it),
		"gst":      money(it.Extraction.GSTAmount),
	}}
}

func evalDup(in Input) finding {
	return engineStep(in.Item, checks.CHKDupPayment,
		"This matches another bill for the same supplier and amount.",
		"No matching bill is in this client file, so a duplicate does not explain this one.")
}

func evalPrior(in Input) finding {
	it := in.Item
	day, ok := parseIssueDate(it.Extraction.IssueDate)
	ev := map[string]any{"invoice": invoiceNo(*it), "period": in.Period.ID}
	if !ok {
		return finding{OutcomeBlocked, "The invoice date is missing, so the period cannot be ruled out.", ev}
	}
	ev["issue_date"] = day.Format("2006-01-02")
	if in.Period.Contains(day) {
		return finding{OutcomeRuledOut,
			fmt.Sprintf("Invoice date %s is inside %s. A prior-period document does not explain this bill.", day.Format("2 Jan 2006"), in.Period.Label),
			ev}
	}
	return finding{OutcomePresent,
		fmt.Sprintf("Invoice date %s is outside %s. It is not part of this activity statement.", day.Format("2 Jan 2006"), in.Period.Label),
		ev}
}

func evalPeriodIdentity(in Input) finding {
	inside, _, _, undated := splitPeriod(in.Items, in.Period)
	ev := map[string]any{
		"period":   in.Period.ID,
		"count":    len(inside),
		"invoices": invoiceList(inside),
	}
	if len(inside) == 0 {
		return finding{OutcomeBlocked,
			fmt.Sprintf("No documents in the queue are dated in %s.", in.Period.Label),
			ev}
	}
	detail := fmt.Sprintf("%s. %d document(s) in the queue are dated in it: %s.", in.Period.Label, len(inside), invoiceList(inside))
	if len(undated) > 0 {
		ev["undated"] = invoiceList(undated)
		detail += fmt.Sprintf(" %d document(s) have no usable date and are not in the period.", len(undated))
	}
	return finding{OutcomePresent, detail, ev}
}

func evalPeriodMix(in Input) finding {
	inside, _, _, _ := splitPeriod(in.Items, in.Period)
	var free, input, other []domain.Item
	for _, it := range inside {
		switch classOf(it.Extraction.TaxCode) {
		case classGSTFree:
			free = append(free, it)
		case classInputTaxed:
			input = append(input, it)
		case classOther:
			other = append(other, it)
		}
	}
	ev := map[string]any{"gst_free": invoiceList(free), "input_taxed": invoiceList(input)}
	if len(other) > 0 {
		ev["unrecognised"] = invoiceList(other)
		return finding{OutcomeBlocked,
			"These documents use a tax code that is not GST, FRE, INPUTTAXED, or BAS Excluded: " + invoiceList(other) + ". The mix cannot be ruled out.",
			ev}
	}
	if len(free) == 0 && len(input) == 0 {
		return finding{OutcomeRuledOut, "No GST-free or input-taxed acquisitions are dated in this period.", ev}
	}
	return finding{OutcomePresent, mixDetail(free, input), ev}
}

func evalPeriodBAS(in Input) finding {
	inside, _, _, _ := splitPeriod(in.Items, in.Period)
	var hits []domain.Item
	for _, it := range inside {
		found := evalBASExcluded(Input{Item: &it, Period: in.Period})
		if found.outcome == OutcomePresent {
			hits = append(hits, it)
		}
		if found.outcome == OutcomeBlocked {
			return finding{OutcomeBlocked, found.detail, map[string]any{"invoice": invoiceNo(it)}}
		}
	}
	ev := map[string]any{"invoices": invoiceList(hits)}
	if len(hits) == 0 {
		return finding{OutcomeRuledOut, "No BAS-excluded items are dated in this period.", ev}
	}
	return finding{OutcomePresent, "BAS-excluded items, kept out of the GST labels: " + invoiceList(hits) + ".", ev}
}

func evalPeriod8250(in Input) finding {
	inside, _, _, _ := splitPeriod(in.Items, in.Period)
	var hits []domain.Item
	for _, it := range inside {
		price := decimal.RequireFromString(priceOf(it.Extraction))
		if price.LessThanOrEqual(lowValueThreshold) {
			hits = append(hits, it)
		}
	}
	ev := map[string]any{"invoices": invoiceList(hits)}
	if len(hits) == 0 {
		return finding{OutcomeRuledOut, "No acquisition dated in this period is $82.50 or less.", ev}
	}
	return finding{OutcomePresent,
		"These prices are $82.50 or less. A tax invoice is not required, and some evidence still is: " + invoiceList(hits) + ".",
		ev}
}

func evalPeriodUnder1000(in Input) finding {
	return periodBand(in, func(it domain.Item) (bool, finding) {
		price := decimal.RequireFromString(priceOf(it.Extraction))
		if !price.GreaterThan(lowValueThreshold) || !price.LessThan(buyerThreshold) {
			return false, finding{}
		}
		return true, engineFailure(it, checks.CHKInvFields)
	}, "No acquisition over $82.50 and under $1,000 is missing tax-invoice particulars.",
		"Tax-invoice particulars are missing on: ")
}

func evalPeriod1000(in Input) finding {
	return periodBand(in, func(it domain.Item) (bool, finding) {
		price := decimal.RequireFromString(priceOf(it.Extraction))
		if price.LessThan(buyerThreshold) {
			return false, finding{}
		}
		return true, engineFailure(it, checks.CHKInv1000)
	}, "No acquisition of $1,000 or more is missing the buyer's identity or ABN.",
		"Buyer identity or ABN is missing on: ")
}

func evalPeriodABN(in Input) finding {
	return periodFailures(in, checks.CHKGSTABN,
		"No supplier dated in this period failed the GST-registration check.",
		"GST registration failed on: ")
}

func evalPeriodArith(in Input) finding {
	inside, _, _, _ := splitPeriod(in.Items, in.Period)
	var hits []string
	for _, it := range inside {
		outcome, detail := gstArith(it)
		if outcome == OutcomeBlocked {
			return finding{OutcomeBlocked, detail, map[string]any{"invoice": invoiceNo(it)}}
		}
		if outcome == OutcomePresent {
			hits = append(hits, invoiceNo(it))
		}
	}
	sort.Strings(hits)
	ev := map[string]any{"invoices": strings.Join(hits, ", ")}
	if len(hits) == 0 {
		return finding{OutcomeRuledOut, "GST arithmetic does not explain any bill dated in this period.", ev}
	}
	return finding{OutcomePresent, "GST arithmetic failed on: " + strings.Join(hits, ", ") + ".", ev}
}

func evalPeriodDup(in Input) finding {
	return periodFailures(in, checks.CHKDupPayment,
		"No duplicate bill is dated in this period.",
		"Possible duplicates: ")
}

func evalPeriodPrior(in Input) finding {
	_, before, _, _ := splitPeriod(in.Items, in.Period)
	ev := map[string]any{"invoices": invoiceList(before), "period": in.Period.ID}
	if len(before) == 0 {
		return finding{OutcomeRuledOut, "No document in this client queue is dated before " + in.Period.Label + ".", ev}
	}
	return finding{OutcomePresent,
		"These documents are dated before " + in.Period.Label + " and are not part of this activity statement: " + invoiceList(before) + ".",
		ev}
}

func evalPeriodSubtotal(in Input) finding {
	inside, _, _, _ := splitPeriod(in.Items, in.Period)
	if len(inside) == 0 {
		return finding{OutcomeBlocked, "There are no documents in this period to total.", map[string]any{"period": in.Period.ID}}
	}
	var included, held, free, input, excluded []string
	taxableGST := decimal.Zero
	for _, it := range inside {
		number := invoiceNo(it)
		switch classOf(it.Extraction.TaxCode) {
		case classGSTFree:
			free = append(free, number)
			continue
		case classInputTaxed:
			input = append(input, number)
			continue
		case classBASExcluded:
			excluded = append(excluded, number)
			continue
		case classOther:
			held = append(held, number)
			continue
		}
		if holdBack(it) {
			held = append(held, number)
			continue
		}
		included = append(included, number)
		taxableGST = taxableGST.Add(decimal.RequireFromString(money(it.Extraction.GSTAmount)))
	}
	sort.Strings(included)
	sort.Strings(held)
	sort.Strings(free)
	sort.Strings(input)
	sort.Strings(excluded)
	ev := map[string]any{
		"taxable_gst":     taxableGST.StringFixed(2),
		"included":        strings.Join(included, ", "),
		"held_back":       strings.Join(held, ", "),
		"gst_free":        strings.Join(free, ", "),
		"input_taxed":     strings.Join(input, ", "),
		"bas_excluded":    strings.Join(excluded, ", "),
		"not_a_bas_label": true,
		"lodgement":       Lodgement,
	}
	detail := fmt.Sprintf("Working-paper GST on taxable acquisitions that passed the GST, tax-invoice, and duplicate checks: $%s (%s). Held back: %s. GST-free: %s. Input-taxed: %s. BAS excluded: %s. This is not label 1A or 1B. Not lodged.",
		taxableGST.StringFixed(2), orNone(included), orNone(held), orNone(free), orNone(input), orNone(excluded))
	return finding{OutcomePresent, detail, ev}
}

func classFinding(in Input, want, present, ruled string) finding {
	it := in.Item
	class := classOf(it.Extraction.TaxCode)
	if class == classOther {
		return blockedClass(it)
	}
	ev := map[string]any{"tax_code": shownTax(it), "invoice": invoiceNo(*it)}
	if class == want {
		return finding{OutcomePresent, present, ev}
	}
	return finding{OutcomeRuledOut, fmt.Sprintf("Tax code %s. %s", shownTax(it), ruled), ev}
}

func blockedClass(it *domain.Item) finding {
	shown := shownTax(it)
	if shown == "" {
		shown = "(blank)"
	}
	return finding{OutcomeBlocked,
		fmt.Sprintf("Tax code %s is not GST, FRE, INPUTTAXED, or BAS Excluded, so this step cannot rule the class out.", shown),
		map[string]any{"tax_code": shown, "invoice": invoiceNo(*it)}}
}

func engineStep(it *domain.Item, checkID, presentLead, ruled string) finding {
	check, ok := checkByID(it.CheckResults, checkID)
	ev := map[string]any{"invoice": invoiceNo(*it), "check": checkID}
	if !ok {
		return finding{OutcomeBlocked, checkID + " has not been run, so this cause cannot be ruled out.", ev}
	}
	ev["verdict"] = check.Verdict
	if check.Verdict == domain.VerdictFail {
		detail := presentLead
		if check.Detail != "" {
			detail = checkID + " failed. " + check.Detail
		}
		return finding{OutcomePresent, detail, ev}
	}
	return finding{OutcomeRuledOut, checkID + " passed. " + ruled, ev}
}

func engineFailure(it domain.Item, checkID string) finding {
	check, ok := checkByID(it.CheckResults, checkID)
	if !ok {
		return finding{OutcomeBlocked, checkID + " has not been run on " + invoiceNo(it) + ".", map[string]any{"invoice": invoiceNo(it)}}
	}
	if check.Verdict == domain.VerdictFail {
		return finding{OutcomePresent, invoiceNo(it), map[string]any{"invoice": invoiceNo(it)}}
	}
	return finding{OutcomeRuledOut, "", nil}
}

func periodFailures(in Input, checkID, ruled, presentLead string) finding {
	return periodBand(in, func(it domain.Item) (bool, finding) {
		return true, engineFailure(it, checkID)
	}, ruled, presentLead)
}

func periodBand(in Input, match func(domain.Item) (bool, finding), ruled, presentLead string) finding {
	inside, _, _, _ := splitPeriod(in.Items, in.Period)
	var hits []string
	for _, it := range inside {
		applies, found := match(it)
		if !applies {
			continue
		}
		if found.outcome == OutcomeBlocked {
			return found
		}
		if found.outcome == OutcomePresent {
			hits = append(hits, invoiceNo(it))
		}
	}
	sort.Strings(hits)
	ev := map[string]any{"invoices": strings.Join(hits, ", ")}
	if len(hits) == 0 {
		return finding{OutcomeRuledOut, ruled, ev}
	}
	return finding{OutcomePresent, presentLead + strings.Join(hits, ", ") + ".", ev}
}

func gstArith(it domain.Item) (string, string) {
	class := classOf(it.Extraction.TaxCode)
	gst := it.Extraction.GSTAmount.Round(2)
	ex := it.Extraction.LineAmountExGST.Round(2)
	total := it.Extraction.TotalIncGST.Round(2)
	if total.IsZero() {
		total = ex.Add(gst).Round(2)
	}
	zeroClass := class == classGSTFree || class == classInputTaxed || class == classBASExcluded
	if zeroClass && gst.IsZero() && ex.Equal(total) {
		return OutcomeRuledOut, fmt.Sprintf("Tax code %s, GST 0.00, and ex-GST equals the total. A GST arithmetic error does not explain this bill.", shownTax(&it))
	}
	check, ok := checkByID(it.CheckResults, checks.CHKGSTArith)
	if !ok {
		return OutcomeBlocked, checks.CHKGSTArith + " has not been run on " + invoiceNo(it) + "."
	}
	if check.Verdict == domain.VerdictFail {
		return OutcomePresent, checks.CHKGSTArith + " failed. " + check.Detail
	}
	return OutcomeRuledOut, checks.CHKGSTArith + " passed. GST arithmetic does not explain this bill."
}

func holdBack(it domain.Item) bool {
	if it.BlocksStaging() {
		return true
	}
	for _, id := range []string{checks.CHKGSTArith, checks.CHKGSTABN, checks.CHKDupPayment} {
		check, ok := checkByID(it.CheckResults, id)
		if ok && check.Verdict == domain.VerdictFail {
			return true
		}
	}
	price := decimal.RequireFromString(priceOf(it.Extraction))
	if price.GreaterThan(lowValueThreshold) {
		check, ok := checkByID(it.CheckResults, checks.CHKInvFields)
		if !ok || check.Verdict == domain.VerdictFail {
			return true
		}
	}
	if !price.LessThan(buyerThreshold) {
		check, ok := checkByID(it.CheckResults, checks.CHKInv1000)
		if !ok || check.Verdict == domain.VerdictFail {
			return true
		}
	}
	return false
}

func splitPeriod(items []domain.Item, period Period) (inside, before, after, undated []domain.Item) {
	for _, row := range datesOf(items) {
		if !row.ok {
			undated = append(undated, row.item)
			continue
		}
		switch {
		case period.Contains(row.day):
			inside = append(inside, row.item)
		case row.day.Before(period.Start):
			before = append(before, row.item)
		default:
			after = append(after, row.item)
		}
	}
	return inside, before, after, undated
}

func classOf(code string) string {
	switch compactTax(code) {
	case "GST":
		return classTaxable
	case "FRE", "GSTFREE":
		return classGSTFree
	case "INPUTTAXED", "INP":
		return classInputTaxed
	case "BASEXCLUDED":
		return classBASExcluded
	default:
		return classOther
	}
}

func compactTax(code string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(code) {
		if r == ' ' || r == '-' || r == '_' {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func shownTax(it *domain.Item) string {
	return strings.TrimSpace(it.Extraction.TaxCode)
}

func priceOf(inv domain.ExtractedInvoice) string {
	total := inv.TotalIncGST.Round(2)
	if total.IsZero() {
		total = inv.LineAmountExGST.Add(inv.GSTAmount).Round(2)
	}
	return total.StringFixed(2)
}

func money(d decimal.Decimal) string {
	return d.Round(2).StringFixed(2)
}

func invoiceNo(it domain.Item) string {
	if n := strings.TrimSpace(it.Extraction.InvoiceNumber); n != "" {
		return n
	}
	if it.ID != "" {
		return it.ID
	}
	return "(no number)"
}

func invoiceList(items []domain.Item) string {
	parts := make([]string, 0, len(items))
	for _, it := range items {
		parts = append(parts, invoiceNo(it))
	}
	sort.Strings(parts)
	return strings.Join(parts, ", ")
}

func orNone(items []string) string {
	if len(items) == 0 {
		return "none"
	}
	return strings.Join(items, ", ")
}

func mixDetail(free, input []domain.Item) string {
	var parts []string
	if len(free) > 0 {
		parts = append(parts, "GST-free: "+invoiceList(free))
	}
	if len(input) > 0 {
		parts = append(parts, "input-taxed: "+invoiceList(input))
	}
	return "Separated from taxable acquisitions. " + strings.Join(parts, ". ") + ". Nil GST on these purchases is not a credit."
}

var basPhrases = []string{
	"stamp duty",
	"land tax",
	"council rates",
	"asic fee",
	"salary",
	"wages",
	"superannuation",
	"drawings",
	"loan repayment",
	"loan principal",
}

func basPhrase(description string) string {
	text := strings.ToLower(description)
	for _, phrase := range basPhrases {
		if strings.Contains(text, phrase) {
			return phrase
		}
	}
	return ""
}

func checkByID(results []domain.CheckResult, id string) (domain.CheckResult, bool) {
	for _, result := range results {
		if result.CheckID == id {
			return result, true
		}
	}
	return domain.CheckResult{}, false
}
