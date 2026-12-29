package bas

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/shopspring/decimal"
)

const (
	LabelG1  = "G1"
	LabelG2  = "G2"
	LabelG3  = "G3"
	LabelG10 = "G10"
	LabelG11 = "G11"
	Label1A  = "1A"
	Label1B  = "1B"
	LabelNet = "NET"
	LabelW1  = "W1"
	LabelW2  = "W2"
)

// Source is the documents a BAS assembly may read.
type Source struct {
	Client   domain.Client
	Period   Period
	Basis    string
	Items    []domain.Item
	Sales    []domain.Sale
	Capital  []domain.CapitalPurchase
	Payroll  []domain.PayrollLine
	Payments map[string]string // item id -> payment date
}

// Label is one BAS box with exact cents and the ATO whole-dollar figure.
type Label struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	ExactCents    int64  `json:"exact_cents"`
	Exact         string `json:"exact"`
	WholeDollars  int64  `json:"whole_dollars"`
	VarianceCents int64  `json:"variance_cents"`
}

// Contribution is one document that fed a BAS box.
type Contribution struct {
	DocID       string `json:"doc_id"`
	Kind        string `json:"kind"`
	Number      string `json:"number"`
	Party       string `json:"party"`
	TaxCode     string `json:"tax_code"`
	Date        string `json:"date"`
	AmountExGST string `json:"amount_ex_gst"`
	GST         string `json:"gst"`
	Total       string `json:"total"`
	Included    bool   `json:"included"`
	Reason      string `json:"reason"`
}

// Derivation is the drill-down for one BAS box.
type Derivation struct {
	Label         string         `json:"label"`
	Formula       string         `json:"formula"`
	ExactCents    int64          `json:"exact_cents"`
	WholeDollars  int64          `json:"whole_dollars"`
	VarianceCents int64          `json:"variance_cents"`
	Contributions []Contribution `json:"contributions"`
}

// Assembly is the deterministic BAS worksheet for one client and period.
type Assembly struct {
	ClientID    string                `json:"client_id"`
	ClientName  string                `json:"client_name"`
	PeriodID    string                `json:"period_id"`
	PeriodLabel string                `json:"period_label"`
	PeriodKind  string                `json:"period_kind"`
	GSTBasis    string                `json:"gst_basis"`
	Labels      []Label               `json:"labels"`
	Derivations map[string]Derivation `json:"derivations"`
	Hash        string                `json:"hash"`
	PayrollUsed bool                  `json:"payroll_used"`
	Disposition string                `json:"disposition"`
	Lodgement   string                `json:"lodgement"`
}

type bucket struct {
	cents         int64
	contributions []Contribution
}

// Assemble computes every BAS label from the source documents.
func Assemble(src Source) Assembly {
	basis := src.Basis
	if basis == "" {
		basis = src.Client.GSTBasis
	}
	if basis != domain.GSTBasisCash {
		basis = domain.GSTBasisAccrual
	}
	boxes := map[string]*bucket{
		LabelG1: {}, LabelG2: {}, LabelG3: {}, LabelG10: {}, LabelG11: {},
		Label1A: {}, Label1B: {}, LabelW1: {}, LabelW2: {},
	}

	for _, sale := range src.Sales {
		if sale.ClientID != src.Client.ID {
			continue
		}
		_, inPeriod, dateUsed, reason := attribute(basis, sale.IssueDate, sale.PaymentDate, src.Period)
		contrib := Contribution{
			DocID: sale.ID, Kind: "sale", Number: sale.InvoiceNumber, Party: sale.CustomerName,
			TaxCode: sale.TaxCode, Date: dateUsed,
			AmountExGST: money(sale.AmountExGST), GST: money(sale.GSTAmount), Total: money(sale.TotalIncGST),
		}
		if !inPeriod {
			contrib.Reason = reason
			addExcluded(boxes, saleLabels(sale.TaxCode), contrib)
			continue
		}
		classifySale(boxes, sale, contrib)
	}

	for _, item := range src.Items {
		if item.ClientID != src.Client.ID || item.Status == "rejected" {
			continue
		}
		pay := ""
		if src.Payments != nil {
			pay = src.Payments[item.ID]
		}
		_, inPeriod, dateUsed, reason := attribute(basis, item.Extraction.IssueDate, pay, src.Period)
		contrib := Contribution{
			DocID: item.ID, Kind: "purchase", Number: item.Extraction.InvoiceNumber, Party: item.Extraction.SupplierName,
			TaxCode: item.Extraction.TaxCode, Date: dateUsed,
			AmountExGST: money(item.Extraction.LineAmountExGST), GST: money(item.Extraction.GSTAmount), Total: money(item.Extraction.TotalIncGST),
		}
		if !inPeriod {
			contrib.Reason = reason
			addExcluded(boxes, []string{LabelG11, Label1B}, contrib)
			continue
		}
		classifyPurchase(boxes, item.Extraction.TaxCode, item.Extraction.TotalIncGST, item.Extraction.GSTAmount, item.Extraction.LineAmountExGST, false, contrib)
	}

	for _, cap := range src.Capital {
		if cap.ClientID != src.Client.ID || cap.Status == "rejected" {
			continue
		}
		_, inPeriod, dateUsed, reason := attribute(basis, cap.IssueDate, cap.PaymentDate, src.Period)
		contrib := Contribution{
			DocID: cap.ID, Kind: "capital_purchase", Number: cap.InvoiceNumber, Party: cap.SupplierName,
			TaxCode: cap.TaxCode, Date: dateUsed,
			AmountExGST: money(cap.AmountExGST), GST: money(cap.GSTAmount), Total: money(cap.TotalIncGST),
		}
		if !inPeriod {
			contrib.Reason = reason
			addExcluded(boxes, []string{LabelG10, Label1B}, contrib)
			continue
		}
		classifyPurchase(boxes, cap.TaxCode, cap.TotalIncGST, cap.GSTAmount, cap.AmountExGST, true, contrib)
	}

	payrollUsed := false
	for _, line := range src.Payroll {
		if line.ClientID != src.Client.ID {
			continue
		}
		day, ok := parseDay(line.PayDate)
		contrib := Contribution{
			DocID: line.ID, Kind: "payroll", Number: line.ID, Party: "Payroll",
			TaxCode: "PAYG", Date: line.PayDate,
			AmountExGST: money(line.GrossWages), GST: money(line.AmountsWithheld), Total: money(line.GrossWages),
		}
		if !ok || !src.Period.Contains(day) {
			contrib.Included = false
			contrib.Reason = "pay date is outside this period"
			boxes[LabelW1].contributions = append(boxes[LabelW1].contributions, contrib)
			boxes[LabelW2].contributions = append(boxes[LabelW2].contributions, contrib)
			continue
		}
		payrollUsed = true
		contrib.Included = true
		contrib.Reason = "included in PAYG wages and withholding"
		boxes[LabelW1].cents += Cents(line.GrossWages)
		boxes[LabelW2].cents += Cents(line.AmountsWithheld)
		boxes[LabelW1].contributions = append(boxes[LabelW1].contributions, contrib)
		boxes[LabelW2].contributions = append(boxes[LabelW2].contributions, contrib)
	}

	netCents := boxes[Label1A].cents - boxes[Label1B].cents
	labels := []Label{
		makeLabel(LabelG1, "Total sales", boxes[LabelG1].cents),
		makeLabel(LabelG2, "Export sales", boxes[LabelG2].cents),
		makeLabel(LabelG3, "Other GST-free sales", boxes[LabelG3].cents),
		makeLabel(LabelG10, "Capital purchases", boxes[LabelG10].cents),
		makeLabel(LabelG11, "Non-capital purchases", boxes[LabelG11].cents),
		makeLabel(Label1A, "GST on sales", boxes[Label1A].cents),
		makeLabel(Label1B, "GST on purchases", boxes[Label1B].cents),
		makeLabel(LabelNet, "Net GST payable / refundable (1A − 1B)", netCents),
	}
	if payrollUsed {
		labels = append(labels,
			makeLabel(LabelW1, "Total salary, wages and other payments", boxes[LabelW1].cents),
			makeLabel(LabelW2, "Amounts withheld from payments shown at W1", boxes[LabelW2].cents),
		)
	}

	derivations := map[string]Derivation{
		LabelG1:  derive(LabelG1, "sum of GST-inclusive sales in the period, excluding BAS Excluded", boxes[LabelG1]),
		LabelG2:  derive(LabelG2, "sum of export sales in the period", boxes[LabelG2]),
		LabelG3:  derive(LabelG3, "sum of other GST-free sales in the period", boxes[LabelG3]),
		LabelG10: derive(LabelG10, "sum of GST-inclusive capital purchases in the period, excluding BAS Excluded", boxes[LabelG10]),
		LabelG11: derive(LabelG11, "sum of GST-inclusive non-capital purchases in the period, excluding BAS Excluded", boxes[LabelG11]),
		Label1A:  derive(Label1A, "sum of GST on taxable sales; FRE, EXP, INP and BAS Excluded contribute zero", boxes[Label1A]),
		Label1B:  derive(Label1B, "sum of GST credits on purchases; FRE and BAS Excluded contribute zero", boxes[Label1B]),
		LabelNet: {
			Label: LabelNet, Formula: "1A exact cents − 1B exact cents, then whole-dollar round",
			ExactCents: netCents, WholeDollars: WholeDollars(netCents), VarianceCents: netCents - WholeDollars(netCents)*100,
			Contributions: append(append([]Contribution{}, boxes[Label1A].contributions...), boxes[Label1B].contributions...),
		},
	}
	if payrollUsed {
		derivations[LabelW1] = derive(LabelW1, "sum of gross wages paid in the period", boxes[LabelW1])
		derivations[LabelW2] = derive(LabelW2, "sum of amounts withheld in the period", boxes[LabelW2])
	}

	out := Assembly{
		ClientID: src.Client.ID, ClientName: src.Client.Name,
		PeriodID: src.Period.ID, PeriodLabel: src.Period.Label, PeriodKind: src.Period.Kind,
		GSTBasis: basis, Labels: labels, Derivations: derivations,
		PayrollUsed: payrollUsed, Disposition: "lodgement_ready_workpaper", Lodgement: "not_performed",
	}
	out.Hash = assemblyHash(out)
	return out
}

func classifySale(boxes map[string]*bucket, sale domain.Sale, contrib Contribution) {
	tax := normaliseTax(sale.TaxCode)
	if tax == "BAS EXCLUDED" || tax == "BAS_EXCLUDED" {
		contrib.Included = false
		contrib.Reason = "BAS Excluded sales are left off G1"
		addExcluded(boxes, []string{LabelG1, Label1A}, contrib)
		return
	}
	contrib.Included = true
	contrib.Reason = "included in G1"
	boxes[LabelG1].cents += Cents(sale.TotalIncGST)
	boxes[LabelG1].contributions = append(boxes[LabelG1].contributions, contrib)
	switch tax {
	case "EXP":
		c := contrib
		c.Reason = "export sale"
		boxes[LabelG2].cents += Cents(sale.TotalIncGST)
		boxes[LabelG2].contributions = append(boxes[LabelG2].contributions, c)
		zero := contrib
		zero.Reason = "export sales carry zero GST"
		boxes[Label1A].contributions = append(boxes[Label1A].contributions, zero)
	case "FRE":
		c := contrib
		c.Reason = "other GST-free sale"
		boxes[LabelG3].cents += Cents(sale.TotalIncGST)
		boxes[LabelG3].contributions = append(boxes[LabelG3].contributions, c)
		zero := contrib
		zero.Reason = "GST-free sales carry zero GST"
		boxes[Label1A].contributions = append(boxes[Label1A].contributions, zero)
	case "INP":
		zero := contrib
		zero.Included = true
		zero.Reason = "input-taxed sales stay in G1 and carry zero GST"
		boxes[Label1A].contributions = append(boxes[Label1A].contributions, zero)
	default:
		gst := saleGST(sale)
		c := contrib
		c.GST = money(gst)
		c.Reason = "taxable sale GST"
		boxes[Label1A].cents += Cents(gst)
		boxes[Label1A].contributions = append(boxes[Label1A].contributions, c)
	}
}

func classifyPurchase(boxes map[string]*bucket, taxCode string, total, gst, ex decimal.Decimal, capital bool, contrib Contribution) {
	tax := normaliseTax(taxCode)
	label := LabelG11
	if capital {
		label = LabelG10
	}
	if tax == "BAS EXCLUDED" || tax == "BAS_EXCLUDED" {
		contrib.Included = false
		contrib.Reason = "BAS Excluded purchases are left off G10 and G11"
		addExcluded(boxes, []string{label, Label1B}, contrib)
		return
	}
	contrib.Included = true
	contrib.Reason = "included in " + label
	boxes[label].cents += Cents(total)
	boxes[label].contributions = append(boxes[label].contributions, contrib)
	credit := purchaseGST(tax, gst, ex, total)
	c := contrib
	c.GST = money(credit)
	if credit.IsZero() {
		c.Reason = "no GST credit on this purchase"
	} else {
		c.Reason = "GST credit"
	}
	boxes[Label1B].cents += Cents(credit)
	boxes[Label1B].contributions = append(boxes[Label1B].contributions, c)
}

func saleGST(sale domain.Sale) decimal.Decimal {
	if zeroRated(sale.TaxCode) {
		return decimal.Zero
	}
	if !sale.AmountExGST.IsZero() {
		return GSTFromEx(sale.AmountExGST)
	}
	if !sale.TotalIncGST.IsZero() {
		return GSTFromTotal(sale.TotalIncGST)
	}
	return decimal.Zero
}

func purchaseGST(tax string, gst, ex, total decimal.Decimal) decimal.Decimal {
	if zeroRated(tax) || tax == "INP" {
		return decimal.Zero
	}
	if !ex.IsZero() {
		return GSTFromEx(ex)
	}
	if !total.IsZero() {
		return GSTFromTotal(total)
	}
	return roundCents(gst)
}

func attribute(basis, issue, payment string, period Period) (time.Time, bool, string, string) {
	if basis == domain.GSTBasisCash {
		if strings.TrimSpace(payment) == "" {
			day, ok := parseDay(issue)
			if !ok {
				return time.Time{}, false, issue, "cash basis needs a payment date"
			}
			return day, false, issue, "unpaid on cash basis; left out of this period"
		}
		day, ok := parseDay(payment)
		if !ok {
			return time.Time{}, false, payment, "payment date is not a date"
		}
		if period.Contains(day) {
			return day, true, payment, ""
		}
		return day, false, payment, "payment date is outside this period"
	}
	day, ok := parseDay(issue)
	if !ok {
		return time.Time{}, false, issue, "issue date is not a date"
	}
	if period.Contains(day) {
		return day, true, issue, ""
	}
	return day, false, issue, "issue date is outside this period"
}

func saleLabels(taxCode string) []string {
	switch normaliseTax(taxCode) {
	case "EXP":
		return []string{LabelG1, LabelG2, Label1A}
	case "FRE":
		return []string{LabelG1, LabelG3, Label1A}
	default:
		return []string{LabelG1, Label1A}
	}
}

func addExcluded(boxes map[string]*bucket, labels []string, contrib Contribution) {
	contrib.Included = false
	for _, id := range labels {
		boxes[id].contributions = append(boxes[id].contributions, contrib)
	}
}

func makeLabel(id, name string, cents int64) Label {
	whole := WholeDollars(cents)
	return Label{
		ID: id, Name: name, ExactCents: cents, Exact: money(dollarsFromCents(cents)),
		WholeDollars: whole, VarianceCents: cents - whole*100,
	}
}

func derive(id, formula string, b *bucket) Derivation {
	whole := WholeDollars(b.cents)
	contribs := append([]Contribution{}, b.contributions...)
	sort.Slice(contribs, func(i, j int) bool { return contribs[i].DocID < contribs[j].DocID })
	return Derivation{
		Label: id, Formula: formula, ExactCents: b.cents, WholeDollars: whole,
		VarianceCents: b.cents - whole*100, Contributions: contribs,
	}
}

func assemblyHash(a Assembly) string {
	type snap struct {
		ClientID string  `json:"client_id"`
		PeriodID string  `json:"period_id"`
		Basis    string  `json:"gst_basis"`
		Labels   []Label `json:"labels"`
	}
	raw, _ := json.Marshal(snap{ClientID: a.ClientID, PeriodID: a.PeriodID, Basis: a.GSTBasis, Labels: a.Labels})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// SourceFingerprint hashes the documents that would change a signed workpaper.
func SourceFingerprint(src Source) string {
	type row struct {
		ID, Status, Date, Pay, Tax, Total, GST string
	}
	var rows []row
	for _, it := range src.Items {
		pay := ""
		if src.Payments != nil {
			pay = src.Payments[it.ID]
		}
		rows = append(rows, row{it.ID, it.Status, it.Extraction.IssueDate, pay, it.Extraction.TaxCode, money(it.Extraction.TotalIncGST), money(it.Extraction.GSTAmount)})
	}
	for _, s := range src.Sales {
		rows = append(rows, row{s.ID, s.Status, s.IssueDate, s.PaymentDate, s.TaxCode, money(s.TotalIncGST), money(s.GSTAmount)})
	}
	for _, c := range src.Capital {
		rows = append(rows, row{c.ID, c.Status, c.IssueDate, c.PaymentDate, c.TaxCode, money(c.TotalIncGST), money(c.GSTAmount)})
	}
	for _, p := range src.Payroll {
		rows = append(rows, row{p.ID, "payroll", p.PayDate, "", "PAYG", money(p.GrossWages), money(p.AmountsWithheld)})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].ID < rows[j].ID })
	raw, _ := json.Marshal(rows)
	sum := sha256.Sum256(append([]byte(src.Period.ID+"|"+src.Basis+"|"), raw...))
	return hex.EncodeToString(sum[:])
}
