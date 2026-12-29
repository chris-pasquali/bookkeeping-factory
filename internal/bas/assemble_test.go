package bas

import (
	"testing"

	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/shopspring/decimal"
)

func TestGSTAndWholeDollarRounding(t *testing.T) {
	if GSTFromEx(decimal.RequireFromString("100.00")).StringFixed(2) != "10.00" {
		t.Fatal("GST is ex/10")
	}
	if GSTFromTotal(decimal.RequireFromString("110.00")).StringFixed(2) != "10.00" {
		t.Fatal("GST is total/11")
	}
	if WholeDollars(12345) != 123 {
		t.Fatalf("123.45 rounds to 123, got %d", WholeDollars(12345))
	}
	if WholeDollars(12350) != 124 {
		t.Fatalf("123.50 rounds to 124, got %d", WholeDollars(12350))
	}
	label := makeLabel("G1", "Total sales", 12345)
	if label.WholeDollars != 123 || label.VarianceCents != 45 {
		t.Fatalf("reconciliation %+v", label)
	}
}

func TestAssembleQuarterAndCashVersusAccrual(t *testing.T) {
	client := domain.Client{ID: "c1", Name: "Demo", GSTBasis: domain.GSTBasisAccrual}
	period, err := ParsePeriod("2026-27-Q2")
	if err != nil {
		t.Fatal(err)
	}
	src := Source{
		Client: client, Period: period, Basis: domain.GSTBasisAccrual,
		Sales: []domain.Sale{
			{ID: "s1", ClientID: "c1", InvoiceNumber: "S1", CustomerName: "A", IssueDate: "2026-11-04", PaymentDate: "2026-12-01", AmountExGST: decimal.RequireFromString("100.00"), GSTAmount: decimal.RequireFromString("10.00"), TotalIncGST: decimal.RequireFromString("110.00"), TaxCode: "GST"},
			{ID: "s2", ClientID: "c1", InvoiceNumber: "S2", CustomerName: "B", IssueDate: "2026-09-20", PaymentDate: "2026-10-06", AmountExGST: decimal.RequireFromString("50.00"), GSTAmount: decimal.RequireFromString("5.00"), TotalIncGST: decimal.RequireFromString("55.00"), TaxCode: "GST"},
			{ID: "s3", ClientID: "c1", InvoiceNumber: "S3", CustomerName: "C", IssueDate: "2026-11-18", PaymentDate: "2026-11-18", AmountExGST: decimal.RequireFromString("80.00"), GSTAmount: decimal.Zero, TotalIncGST: decimal.RequireFromString("80.00"), TaxCode: "EXP"},
			{ID: "s4", ClientID: "c1", InvoiceNumber: "S4", CustomerName: "D", IssueDate: "2026-12-03", PaymentDate: "2026-12-03", AmountExGST: decimal.RequireFromString("40.00"), GSTAmount: decimal.Zero, TotalIncGST: decimal.RequireFromString("40.00"), TaxCode: "FRE"},
		},
		Items: []domain.Item{
			{ID: "p1", ClientID: "c1", Status: "pending_review", Extraction: domain.ExtractedInvoice{InvoiceNumber: "P1", SupplierName: "Sup", IssueDate: "2026-11-12", LineAmountExGST: decimal.RequireFromString("20.00"), GSTAmount: decimal.RequireFromString("2.00"), TotalIncGST: decimal.RequireFromString("22.00"), TaxCode: "GST"}},
			{ID: "p2", ClientID: "c1", Status: "pending_review", Extraction: domain.ExtractedInvoice{InvoiceNumber: "P2", SupplierName: "Food", IssueDate: "2026-11-08", LineAmountExGST: decimal.RequireFromString("10.00"), GSTAmount: decimal.Zero, TotalIncGST: decimal.RequireFromString("10.00"), TaxCode: "FRE"}},
			{ID: "p3", ClientID: "c1", Status: "pending_review", Extraction: domain.ExtractedInvoice{InvoiceNumber: "P3", SupplierName: "Duty", IssueDate: "2026-11-02", LineAmountExGST: decimal.RequireFromString("30.00"), GSTAmount: decimal.Zero, TotalIncGST: decimal.RequireFromString("30.00"), TaxCode: "BAS Excluded"}},
		},
		Capital: []domain.CapitalPurchase{
			{ID: "k1", ClientID: "c1", InvoiceNumber: "K1", SupplierName: "Fitout", IssueDate: "2026-11-06", PaymentDate: "2026-11-21", AmountExGST: decimal.RequireFromString("200.00"), GSTAmount: decimal.RequireFromString("20.00"), TotalIncGST: decimal.RequireFromString("220.00"), TaxCode: "GST"},
		},
		Payments: map[string]string{"p1": "2026-11-20", "p2": "2026-11-08", "p3": "2026-11-02"},
	}
	accrual := Assemble(src)
	g1 := mustLabel(t, accrual, LabelG1)
	if g1.Exact != "230.00" { // 110 + 80 + 40; September sale stays out on accrual
		t.Fatalf("accrual G1 %s", g1.Exact)
	}
	if mustLabel(t, accrual, LabelG2).Exact != "80.00" || mustLabel(t, accrual, LabelG3).Exact != "40.00" {
		t.Fatalf("G2/G3 %+v", accrual.Labels)
	}
	if mustLabel(t, accrual, Label1A).Exact != "10.00" {
		t.Fatalf("1A %s", mustLabel(t, accrual, Label1A).Exact)
	}
	if mustLabel(t, accrual, LabelG10).Exact != "220.00" || mustLabel(t, accrual, LabelG11).Exact != "32.00" {
		t.Fatalf("purchases G10 %s G11 %s", mustLabel(t, accrual, LabelG10).Exact, mustLabel(t, accrual, LabelG11).Exact)
	}
	if mustLabel(t, accrual, Label1B).Exact != "22.00" {
		t.Fatalf("1B %s", mustLabel(t, accrual, Label1B).Exact)
	}
	if accrual.Derivations[LabelG1].Contributions == nil || len(accrual.Derivations[Label1A].Contributions) == 0 {
		t.Fatal("derivations missing")
	}

	src.Basis = domain.GSTBasisCash
	cash := Assemble(src)
	if mustLabel(t, cash, LabelG1).Exact != "285.00" { // September sale paid in October is in
		t.Fatalf("cash G1 %s", mustLabel(t, cash, LabelG1).Exact)
	}
}

func TestMonthlyPeriodAndPayroll(t *testing.T) {
	period, err := ParsePeriod("2026-27-M11")
	if err != nil {
		t.Fatal(err)
	}
	if !period.Contains(period.Start) || period.Kind != KindMonth {
		t.Fatalf("%+v", period)
	}
	src := Source{
		Client: domain.Client{ID: "c1", GSTBasis: domain.GSTBasisAccrual},
		Period: period, Basis: domain.GSTBasisAccrual,
		Payroll: []domain.PayrollLine{
			{ID: "w", ClientID: "c1", PayDate: "2026-11-27", GrossWages: decimal.RequireFromString("1000.00"), AmountsWithheld: decimal.RequireFromString("200.00")},
		},
	}
	got := Assemble(src)
	if !got.PayrollUsed || mustLabel(t, got, LabelW1).Exact != "1000.00" || mustLabel(t, got, LabelW2).Exact != "200.00" {
		t.Fatalf("payroll %+v", got.Labels)
	}
	empty := Assemble(Source{Client: src.Client, Period: period, Basis: domain.GSTBasisAccrual})
	if empty.PayrollUsed {
		t.Fatal("payroll was invented")
	}
}

func mustLabel(t *testing.T, a Assembly, id string) Label {
	t.Helper()
	for _, l := range a.Labels {
		if l.ID == id {
			return l
		}
	}
	t.Fatalf("missing %s", id)
	return Label{}
}
