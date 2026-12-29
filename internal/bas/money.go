package bas

import (
	"strings"

	"github.com/shopspring/decimal"
)

// GST on a taxable Australian supply is 10% of the ex-GST amount, which is
// 1/11 of the GST-inclusive total. FRE, EXP, INP and BAS Excluded carry zero GST.
func GSTFromEx(ex decimal.Decimal) decimal.Decimal {
	return roundCents(ex.Div(decimal.NewFromInt(10)))
}

func GSTFromTotal(total decimal.Decimal) decimal.Decimal {
	return roundCents(total.Div(decimal.NewFromInt(11)))
}

func roundCents(d decimal.Decimal) decimal.Decimal {
	return d.Round(2)
}

// Cents converts a dollar amount to integer cents.
func Cents(d decimal.Decimal) int64 {
	return roundCents(d).Mul(decimal.NewFromInt(100)).IntPart()
}

func dollarsFromCents(cents int64) decimal.Decimal {
	return decimal.NewFromInt(cents).Div(decimal.NewFromInt(100))
}

// WholeDollars rounds integer cents to the nearest dollar. Fifty cents rounds
// away from zero, matching the ATO whole-dollar BAS labels used on this workpaper.
func WholeDollars(cents int64) int64 {
	if cents >= 0 {
		return (cents + 50) / 100
	}
	return -((-cents + 50) / 100)
}

func money(d decimal.Decimal) string {
	return roundCents(d).StringFixed(2)
}

func zeroRated(taxCode string) bool {
	switch normaliseTax(taxCode) {
	case "FRE", "EXP", "INP", "BAS EXCLUDED", "BAS_EXCLUDED":
		return true
	default:
		return false
	}
}

func normaliseTax(taxCode string) string {
	s := strings.ToUpper(strings.TrimSpace(taxCode))
	switch s {
	case "GST FREE", "GST-FREE":
		return "FRE"
	case "EXPORT":
		return "EXP"
	case "INPUT", "INPUT TAXED", "INPUT-TAXED":
		return "INP"
	default:
		return s
	}
}
