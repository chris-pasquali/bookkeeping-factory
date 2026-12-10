package checks

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/shopspring/decimal"
)

// DerivationView is the checked figures for one invoice.
// Stated values are what the invoice says. Computed values, formulas, and
// thresholds are produced here. A model is not a source of these amounts.
type DerivationView struct {
	ItemID   string           `json:"item_id"`
	Lines    []DerivationLine `json:"lines"`
	Rendered string           `json:"rendered"`
	SHA256   string           `json:"sha256"`
}

// DerivationLine is one stated-versus-computed figure.
type DerivationLine struct {
	ID         string            `json:"id"`
	Label      string            `json:"label"`
	CheckID    string            `json:"check_id"`
	Formula    string            `json:"formula"`
	Inputs     []DerivationInput `json:"inputs"`
	Stated     string            `json:"stated"`
	Computed   string            `json:"computed"`
	Difference string            `json:"difference"`
	Match      bool              `json:"match"`
	Unit       string            `json:"unit"`
}

// DerivationInput is one named value the formula used.
type DerivationInput struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Derive builds the review-screen figures for an item.
// The rendered text is canonical: its SHA-256 is what approval stores.
func Derive(itemID string, ctx Context) DerivationView {
	lines := []DerivationLine{
		deriveGST(ctx.Invoice),
		deriveExGST(ctx.Invoice),
		deriveTotal(ctx.Invoice),
		deriveBuyerThreshold(ctx.Invoice),
		deriveAmountRatio(ctx),
		deriveApprovalThreshold(ctx),
		deriveRoundAmount(ctx.Invoice),
	}
	rendered := renderDerivations(itemID, lines)
	sum := sha256.Sum256([]byte(rendered))
	return DerivationView{
		ItemID:   itemID,
		Lines:    lines,
		Rendered: rendered,
		SHA256:   hex.EncodeToString(sum[:]),
	}
}

func deriveGST(inv domain.ExtractedInvoice) DerivationLine {
	ex, stated, total, computed, basis, ok := gstFigures(inv)
	formula := "round(ex_gst / 10, 2)"
	switch basis {
	case "zero":
		formula = "0"
	case "total":
		formula = "round(total / 11, 2)"
	case "ex":
		formula = "round(ex_gst / 10, 2)"
	default:
		formula = "round(ex_gst / 10, 2)"
	}
	line := DerivationLine{
		ID:      "gst",
		Label:   "GST",
		CheckID: CHKGSTArith,
		Formula: formula,
		Inputs: []DerivationInput{
			{Name: "ex_gst", Value: money(ex)},
			{Name: "total", Value: money(total)},
			{Name: "tax_code", Value: strings.TrimSpace(inv.TaxCode)},
		},
		Stated: money(stated),
		Unit:   "money",
	}
	if !ok {
		line.Match = false
		return line
	}
	line.Computed = money(computed)
	line.Difference = money(stated.Sub(computed).Abs())
	line.Match = stated.Sub(computed).Abs().LessThanOrEqual(gstTolerance)
	return line
}

func deriveExGST(inv domain.ExtractedInvoice) DerivationLine {
	ex, _, total, computedGST, _, ok := gstFigures(inv)
	line := DerivationLine{
		ID:      "ex_gst",
		Label:   "Ex-GST",
		CheckID: CHKGSTArith,
		Formula: "total - computed_gst",
		Inputs: []DerivationInput{
			{Name: "total", Value: money(total)},
			{Name: "computed_gst", Value: money(computedGST)},
		},
		Stated: money(ex),
		Unit:   "money",
	}
	if !ok || total.IsZero() {
		line.Formula = "ex_gst"
		line.Computed = money(ex)
		line.Difference = "0.00"
		line.Match = ok && !ex.IsZero()
		if !ok {
			line.Computed = ""
			line.Difference = ""
			line.Match = false
		}
		return line
	}
	computed := roundMoney(total.Sub(computedGST))
	line.Computed = money(computed)
	line.Difference = money(ex.Sub(computed).Abs())
	line.Match = ex.Sub(computed).Abs().LessThanOrEqual(gstTolerance)
	return line
}

func deriveTotal(inv domain.ExtractedInvoice) DerivationLine {
	ex, _, total, computedGST, basis, ok := gstFigures(inv)
	formula := "ex_gst + computed_gst"
	computed := roundMoney(ex.Add(computedGST))
	if basis == "total" {
		formula = "computed_gst * 11"
		computed = roundMoney(computedGST.Mul(decimal.NewFromInt(11)))
	}
	line := DerivationLine{
		ID:      "total",
		Label:   "Total",
		CheckID: CHKGSTArith,
		Formula: formula,
		Inputs: []DerivationInput{
			{Name: "ex_gst", Value: money(ex)},
			{Name: "computed_gst", Value: money(computedGST)},
		},
		Stated: money(total),
		Unit:   "money",
	}
	if !ok {
		line.Match = false
		return line
	}
	line.Computed = money(computed)
	line.Difference = money(total.Sub(computed).Abs())
	line.Match = total.Sub(computed).Abs().LessThanOrEqual(gstTolerance)
	return line
}

func deriveBuyerThreshold(inv domain.ExtractedInvoice) DerivationLine {
	total := invoiceAmount(inv)
	floor := decimal.NewFromInt(1000)
	identity := "missing"
	if strings.TrimSpace(inv.BuyerName) != "" || domain.ValidABN(inv.BuyerABN) {
		identity = "present"
	}
	return DerivationLine{
		ID:      "buyer_threshold",
		Label:   "Buyer threshold",
		CheckID: CHKInv1000,
		Formula: "total >= 1000.00",
		Inputs: []DerivationInput{
			{Name: "total", Value: money(total)},
			{Name: "threshold", Value: money(floor)},
			{Name: "buyer_identity", Value: identity},
		},
		Stated:     money(total),
		Computed:   money(floor),
		Difference: money(total.Sub(floor).Abs()),
		Match:      !CheckInv1000(inv).Blocks(),
		Unit:       "money",
	}
}

func deriveAmountRatio(ctx Context) DerivationLine {
	amount := invoiceAmount(ctx.Invoice)
	line := DerivationLine{
		ID:      "amount_ratio",
		Label:   "Amount ratio",
		CheckID: CHKFraudAmount,
		Formula: "amount / typical_amount",
		Inputs: []DerivationInput{
			{Name: "amount", Value: money(amount)},
			{Name: "typical_amount", Value: "unavailable"},
			{Name: "high", Value: "3.00"},
			{Name: "low", Value: "0.25"},
		},
		Unit:  "ratio",
		Match: true,
	}
	typical, ok := typicalAmount(ctx)
	if !ok || !typical.IsPositive() || !amount.IsPositive() {
		return line
	}
	ratio := amount.Div(typical)
	flag := ratio.GreaterThanOrEqual(decimal.NewFromInt(3)) || ratio.LessThanOrEqual(decimal.RequireFromString("0.25"))
	line.Inputs[1].Value = money(typical)
	line.Stated = "1.00"
	line.Computed = ratio.StringFixed(2)
	line.Difference = ratio.Sub(decimal.NewFromInt(1)).Abs().StringFixed(2)
	line.Match = !flag
	return line
}

func deriveApprovalThreshold(ctx Context) DerivationLine {
	threshold := ctx.ApprovalThreshold
	if !threshold.IsPositive() {
		threshold = defaultApprovalThreshold
	}
	amount := invoiceAmount(ctx.Invoice)
	bandLow := threshold.Mul(splitBand)
	inputs := []DerivationInput{
		{Name: "amount", Value: money(amount)},
		{Name: "threshold", Value: money(threshold)},
		{Name: "band_low", Value: money(bandLow)},
	}
	split := CheckFraudSplit(ctx)
	if split.Computed != nil {
		if invoices, ok := split.Computed["other_invoices"].([]string); ok && len(invoices) > 0 {
			inputs = append(inputs, DerivationInput{Name: "other_invoices", Value: strings.Join(invoices, ", ")})
		}
		if combined, ok := split.Computed["combined_amount"].(string); ok && combined != "" {
			inputs = append(inputs, DerivationInput{Name: "combined_amount", Value: combined})
		}
	}
	return DerivationLine{
		ID:         "approval_threshold",
		Label:      "Approval threshold",
		CheckID:    CHKFraudSplit,
		Formula:    "0.80 * threshold <= amount < threshold",
		Inputs:     inputs,
		Stated:     money(amount),
		Computed:   money(threshold),
		Difference: money(amount.Sub(threshold).Abs()),
		Match:      !split.Blocks(),
		Unit:       "money",
	}
}

func deriveRoundAmount(inv domain.ExtractedInvoice) DerivationLine {
	amount := invoiceAmount(inv)
	floor := decimal.NewFromInt(1000)
	step := decimal.NewFromInt(100)
	remainder := amount.Mod(step)
	return DerivationLine{
		ID:      "round_threshold",
		Label:   "Round amount",
		CheckID: CHKFraudRound,
		Formula: "amount >= 1000 and amount mod 100 = 0",
		Inputs: []DerivationInput{
			{Name: "amount", Value: money(amount)},
			{Name: "floor", Value: money(floor)},
			{Name: "step", Value: money(step)},
			{Name: "remainder", Value: money(remainder)},
		},
		Stated:     money(amount),
		Computed:   money(floor),
		Difference: money(amount.Sub(floor).Abs()),
		Match:      CheckFraudRound(Context{Invoice: inv}).Verdict == domain.VerdictPass,
		Unit:       "money",
	}
}

// gstFigures returns the rounded inputs and the GST the Checks Engine recomputes.
// basis is "ex", "total", "zero", or "" when there is nothing to compute.
func gstFigures(inv domain.ExtractedInvoice) (ex, stated, total, computed decimal.Decimal, basis string, ok bool) {
	ex = roundMoney(inv.LineAmountExGST)
	stated = roundMoney(inv.GSTAmount)
	total = roundMoney(inv.TotalIncGST)
	if isZeroRated(inv.TaxCode) {
		return ex, stated, total, decimal.Zero, "zero", true
	}
	switch {
	case !ex.IsZero():
		return ex, stated, total, roundMoney(ex.Div(decimal.NewFromInt(10))), "ex", true
	case !total.IsZero():
		return ex, stated, total, roundMoney(total.Div(decimal.NewFromInt(11))), "total", true
	default:
		return ex, stated, total, decimal.Zero, "", false
	}
}

func money(d decimal.Decimal) string {
	return roundMoney(d).StringFixed(2)
}

func renderDerivations(itemID string, lines []DerivationLine) string {
	var b strings.Builder
	fmt.Fprintf(&b, "item_id=%s\n", itemID)
	for _, line := range lines {
		fmt.Fprintf(&b, "%s\t%s\t%s\t%s\tstated=%s\tcomputed=%s\tdifference=%s\tmatch=%t\n",
			line.ID, line.CheckID, line.Formula, renderInputs(line.Inputs), line.Stated, line.Computed, line.Difference, line.Match)
	}
	return b.String()
}

func renderInputs(inputs []DerivationInput) string {
	parts := make([]string, len(inputs))
	for i, in := range inputs {
		parts[i] = in.Name + "=" + in.Value
	}
	return strings.Join(parts, ",")
}
