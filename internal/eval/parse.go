package eval

import (
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/shopspring/decimal"
)

// ParseInvoice reads a rendered invoice. It sees only the text it is given.
// It does not open files, and it does not know about ground truth or sidecars.
func ParseInvoice(text string) domain.ExtractedInvoice {
	lines := meaningfulLines(text)
	inv := domain.ExtractedInvoice{
		IsTaxInvoice: taxInvoiceHeading(text),
	}
	if name := supplierName(lines); name != "" {
		inv.SupplierName = name
	}
	inv.SupplierABN = supplierABN(lines)
	inv.InvoiceNumber = labeled(lines, "invoice number")
	inv.IssueDate = parseIssueDate(labeled(lines, "invoice date"))
	inv.Currency = strings.ToUpper(labeled(lines, "currency"))
	inv.BuyerName, inv.BuyerABN = buyer(lines)

	descs, exSum, gstSum := lineItems(lines)
	if len(descs) > 0 {
		inv.Description = strings.Join(descs, "; ")
	}
	if ex, ok := amountWithLabel(lines, subtotalRe); ok {
		inv.LineAmountExGST = ex
	} else {
		inv.LineAmountExGST = exSum
	}
	if gst, ok := amountWithLabel(lines, gstTotalRe); ok {
		inv.GSTAmount = gst
	} else if len(descs) > 0 {
		inv.GSTAmount = gstSum
	}
	if total, ok := amountWithLabel(lines, totalRe); ok {
		inv.TotalIncGST = total
	} else if len(descs) > 0 {
		inv.TotalIncGST = inv.LineAmountExGST.Add(inv.GSTAmount)
	}
	return inv
}

var (
	// Amounts may be written 2400.00 or 1,250.00. Four digits without a comma
	// are normal on a supplier invoice.
	moneyRe    = regexp.MustCompile(`\d[\d,]*\.\d{2}`)
	abnRe      = regexp.MustCompile(`(?i)\bABN\s+(\d{2}\s+\d{3}\s+\d{3}\s+\d{3})\b`)
	subtotalRe = regexp.MustCompile(`(?i)^Subtotal \(ex GST\)\s+([\d,]+\.\d{2})\s*$`)
	gstTotalRe = regexp.MustCompile(`(?i)^GST\s+([\d,]+\.\d{2})\s*$`)
	totalRe    = regexp.MustCompile(`(?i)^Total \(inc GST\)\s+([\d,]+\.\d{2})\s*$`)
)

func meaningfulLines(text string) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = strings.ReplaceAll(text, "\f", "\n")
	var out []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		out = append(out, line)
	}
	return out
}

func taxInvoiceHeading(text string) bool {
	if strings.Contains(strings.ToLower(text), "not a tax invoice") {
		return false
	}
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		return strings.EqualFold(line, "TAX INVOICE")
	}
	return false
}

func isBanner(line string) bool {
	u := strings.ToUpper(strings.TrimSpace(line))
	if u == "TAX INVOICE" || u == "QUOTATION" {
		return true
	}
	return strings.Contains(strings.ToLower(line), "not a tax invoice")
}

func supplierName(lines []string) string {
	for _, line := range lines {
		if isBanner(line) {
			continue
		}
		return line
	}
	return ""
}

func supplierABN(lines []string) string {
	for _, line := range lines {
		if strings.EqualFold(line, "Bill to") {
			break
		}
		if m := abnRe.FindStringSubmatch(line); m != nil {
			return m[1]
		}
	}
	return ""
}

func buyer(lines []string) (name, abn string) {
	in := false
	for _, line := range lines {
		if strings.EqualFold(line, "Bill to") {
			in = true
			continue
		}
		if !in {
			continue
		}
		if strings.HasPrefix(strings.ToLower(line), "description") {
			break
		}
		if m := abnRe.FindStringSubmatch(line); m != nil {
			abn = m[1]
			continue
		}
		if name == "" && !isBanner(line) {
			name = line
		}
	}
	return name, abn
}

func labeled(lines []string, label string) string {
	prefix := label + " "
	for _, line := range lines {
		low := strings.ToLower(line)
		if strings.HasPrefix(low, prefix) {
			return strings.TrimSpace(line[len(prefix):])
		}
	}
	return ""
}

func parseIssueDate(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	for _, layout := range []string{"2 January 2006", "2 Jan 2006", "2006-01-02"} {
		t, err := time.Parse(layout, raw)
		if err == nil {
			return t.Format("2006-01-02")
		}
	}
	return ""
}

func lineItems(lines []string) (descs []string, exSum, gstSum decimal.Decimal) {
	for _, line := range lines {
		if ignoreLine(line) {
			continue
		}
		desc, ex, gst, ok := trailingPair(line)
		if !ok {
			continue
		}
		descs = append(descs, desc)
		exSum = exSum.Add(ex)
		gstSum = gstSum.Add(gst)
	}
	return descs, exSum, gstSum
}

func ignoreLine(line string) bool {
	low := strings.ToLower(line)
	if strings.Contains(low, "approximate") || strings.Contains(low, "equivalent") || strings.Contains(low, "do not use") {
		return true
	}
	if subtotalRe.MatchString(line) || gstTotalRe.MatchString(line) || totalRe.MatchString(line) {
		return true
	}
	return false
}

func trailingPair(line string) (desc string, ex, gst decimal.Decimal, ok bool) {
	loc := moneyRe.FindAllStringIndex(line, -1)
	if len(loc) < 2 {
		return "", decimal.Zero, decimal.Zero, false
	}
	last := loc[len(loc)-1]
	prev := loc[len(loc)-2]
	if strings.TrimSpace(line[last[1]:]) != "" {
		return "", decimal.Zero, decimal.Zero, false
	}
	if strings.TrimSpace(line[prev[1]:last[0]]) != "" {
		return "", decimal.Zero, decimal.Zero, false
	}
	desc = strings.TrimSpace(line[:prev[0]])
	if desc == "" || !hasLetter(desc) {
		return "", decimal.Zero, decimal.Zero, false
	}
	ex, err1 := decimal.NewFromString(strings.ReplaceAll(line[prev[0]:prev[1]], ",", ""))
	gst, err2 := decimal.NewFromString(strings.ReplaceAll(line[last[0]:last[1]], ",", ""))
	if err1 != nil || err2 != nil {
		return "", decimal.Zero, decimal.Zero, false
	}
	return desc, ex, gst, true
}

func hasLetter(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

func amountWithLabel(lines []string, re *regexp.Regexp) (decimal.Decimal, bool) {
	for _, line := range lines {
		m := re.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		d, err := decimal.NewFromString(strings.ReplaceAll(m[1], ",", ""))
		if err != nil {
			return decimal.Zero, false
		}
		return d, true
	}
	return decimal.Zero, false
}
