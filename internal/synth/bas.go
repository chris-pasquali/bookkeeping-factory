package synth

import (
	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/chris-pasquali/bookkeeping-factory/internal/store"
	"github.com/shopspring/decimal"
)

// InstallBASSources writes the synthetic sales, capital purchases, payroll,
// and cash-basis payment dates used by the BAS workpaper. The 26-invoice
// review queue is left unchanged.
func InstallBASSources(st store.Store) error {
	for _, sale := range demoSales() {
		if err := st.UpsertSale(sale); err != nil {
			return err
		}
	}
	for _, cap := range demoCapital() {
		if err := st.UpsertCapitalPurchase(cap); err != nil {
			return err
		}
	}
	for _, line := range demoPayroll() {
		if err := st.UpsertPayroll(line); err != nil {
			return err
		}
	}
	return seedCashPayments(st)
}

func seedCashPayments(st store.Store) error {
	for _, item := range st.ListItems(clientRedgum, "") {
		if item.Extraction.IssueDate == "" {
			continue
		}
		if err := st.UpsertItemPayment(domain.ItemPayment{
			ItemID: item.ID, ClientID: item.ClientID, PaymentDate: item.Extraction.IssueDate,
		}); err != nil {
			return err
		}
	}
	return nil
}

func demoSales() []domain.Sale {
	h, r, b := clientHarbour, clientRedgum, clientBanksia
	return []domain.Sale{
		sale("sale-h-01", h, "HC-1001", "Northshore Legal Pty Ltd", "51824753556", "2026-10-08", "2026-10-15", "Retainer, October advisory", "4000.00", "GST"),
		sale("sale-h-02", h, "HC-1002", "Parramatta Works Pty Ltd", "33102417032", "2026-11-04", "2026-11-20", "November consulting", "2500.00", "GST"),
		sale("sale-h-03", h, "HC-1003", "Singapore Design Pte Ltd", "", "2026-11-18", "2026-12-02", "Export advisory, GST-free export", "1800.00", "EXP"),
		sale("sale-h-04", h, "HC-1004", "Inner West Clinic", "30111222361", "2026-12-03", "2026-12-10", "Workshop, GST-free education component", "600.00", "FRE"),
		sale("sale-h-05", h, "HC-1005", "Harbour Family Trust", "", "2026-09-22", "2026-10-06", "September retainer paid in October", "1200.00", "GST"),
		sale("sale-r-01", r, "RG-2201", "Walk-in cafe sales", "", "2026-10-31", "2026-10-31", "October cafe takings, taxable food", "8200.00", "GST"),
		sale("sale-r-02", r, "RG-2202", "Walk-in cafe sales", "", "2026-11-30", "2026-11-30", "November cafe takings, taxable food", "9100.00", "GST"),
		sale("sale-r-03", r, "RG-2203", "Walk-in cafe sales", "", "2026-11-30", "2026-11-30", "Basic food, GST-free", "1400.00", "FRE"),
		sale("sale-r-04", r, "RG-2204", "Richmond Events Pty Ltd", "45678912371", "2026-12-12", "2026-12-18", "Catering, December", "1600.00", "GST"),
		sale("sale-b-01", b, "BF-3301", "Nguyen matter", "", "2026-10-20", "2026-11-03", "Professional fees, October", "5500.00", "GST"),
		sale("sale-b-02", b, "BF-3302", "Patel matter", "", "2026-11-14", "2026-11-28", "Professional fees, November", "4200.00", "GST"),
		sale("sale-b-03", b, "BF-3303", "Residential lease advice", "", "2026-12-01", "2026-12-08", "Input-taxed residential leasing advice", "900.00", "INP"),
		sale("sale-b-04", b, "BF-3304", "Chen matter", "", "2026-12-16", "2026-12-22", "Professional fees, December", "3100.00", "GST"),
	}
}

func demoCapital() []domain.CapitalPurchase {
	return []domain.CapitalPurchase{
		capital("cap-h-01", clientHarbour, "EQ-441", "Pacific Office Fitout Pty Ltd", "25001478548", "2026-11-06", "2026-11-21", "Standing desks and meeting table", "2400.00", "GST"),
		capital("cap-r-01", clientRedgum, "EQ-118", "Carlton Kitchen Co Pty Ltd", "91005678290", "2026-10-19", "2026-10-26", "Commercial dishwasher", "3200.00", "GST"),
		capital("cap-b-01", clientBanksia, "EQ-077", "Creek Street Stationery Pty Ltd", "36008901249", "2026-12-04", "2026-12-11", "Office server", "1500.00", "GST"),
	}
}

func demoPayroll() []domain.PayrollLine {
	// Only Harbour has payroll fixtures. Other clients have none, so W1/W2 stay off their workpaper.
	return []domain.PayrollLine{
		{ID: "pay-h-oct", ClientID: clientHarbour, PayDate: "2026-10-30", GrossWages: decimal.RequireFromString("18400.00"), AmountsWithheld: decimal.RequireFromString("4120.00"), Description: "October payroll"},
		{ID: "pay-h-nov", ClientID: clientHarbour, PayDate: "2026-11-27", GrossWages: decimal.RequireFromString("18400.00"), AmountsWithheld: decimal.RequireFromString("4120.00"), Description: "November payroll"},
		{ID: "pay-h-dec", ClientID: clientHarbour, PayDate: "2026-12-18", GrossWages: decimal.RequireFromString("19200.00"), AmountsWithheld: decimal.RequireFromString("4380.00"), Description: "December payroll"},
	}
}

func sale(id, client, number, customer, abn, issued, paid, desc, ex, tax string) domain.Sale {
	amount := decimal.RequireFromString(ex)
	gst, total := saleGST(amount, tax)
	return domain.Sale{
		ID: id, ClientID: client, InvoiceNumber: number, CustomerName: customer, CustomerABN: abn,
		IssueDate: issued, PaymentDate: paid, Description: desc,
		AmountExGST: amount, GSTAmount: gst, TotalIncGST: total, TaxCode: tax, Status: "recorded",
	}
}

func capital(id, client, number, supplier, abn, issued, paid, desc, ex, tax string) domain.CapitalPurchase {
	amount := decimal.RequireFromString(ex)
	gst, total := saleGST(amount, tax)
	return domain.CapitalPurchase{
		ID: id, ClientID: client, InvoiceNumber: number, SupplierName: supplier, SupplierABN: abn,
		IssueDate: issued, PaymentDate: paid, Description: desc,
		AmountExGST: amount, GSTAmount: gst, TotalIncGST: total, TaxCode: tax, Status: "recorded",
	}
}

func saleGST(ex decimal.Decimal, tax string) (decimal.Decimal, decimal.Decimal) {
	switch tax {
	case "FRE", "EXP", "INP", "BAS Excluded":
		return decimal.Zero, ex
	default:
		gst := ex.Div(decimal.NewFromInt(10)).Round(2)
		return gst, ex.Add(gst)
	}
}
