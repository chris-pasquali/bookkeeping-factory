package synth

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/shopspring/decimal"
)

// Demo client ids match the in-memory store seed in internal/store.
const (
	clientHarbour = "01JBKFAC000000000000000101"
	clientRedgum  = "01JBKFAC000000000000000102"
	clientBanksia = "01JBKFAC000000000000000103"
)

// Options for generation. Count and Seed are ignored: the demo corpus is a
// fixed set of realistic invoices, not a random draw.
type Options struct {
	Count  int
	Seed   int64
	OutDir string
}

type demoClient struct {
	ID      string
	Name    string
	ABN     string
	Address string
}

type demoSupplier struct {
	Name    string
	ABN     string
	Address string
	// GSTTo, when set, is the last day of GST registration (YYYY-MM-DD).
	GSTTo string
	// BSB and Account are the supplier's usual bank details. They are written
	// on the synthetic invoice and tokenised before they are stored. The master
	// keeps only the tokens.
	BSB     string
	Account string
	// Typical is the usual GST-inclusive total, used by the amount check.
	Typical string
	// Cancelled marks an ABN that ABN Lookup reports as not active.
	Cancelled bool
	// NewSupplier is absent from the client's supplier master.
	NewSupplier bool
}

type demoInvoice struct {
	ID          string
	Client      string
	Supplier    string
	Number      string
	Date        string // YYYY-MM-DD
	Description string
	Ex          string
	Tax         string
	Account     string
	// GST and Total override the 10% calculation. Used for supplier errors
	// and for the figure the extractor got wrong.
	GST   string
	Total string
	// DocGST and DocTotal are what the paper invoice shows when that differs
	// from the extraction (an extractor miss, not a supplier error).
	DocGST     string
	DocTotal   string
	TaxInvoice bool
	ShowABN    bool
	ShowBuyer  bool
	Confidence float64
	Seeded     []string
	Scenario   string
	Note       string
	// DisplayName replaces the supplier's registered name on the paper and
	// in the extraction. The ABN stays the supplier's ABN.
	DisplayName string
	// BSB and BankAccount override the supplier's usual bank details on this bill.
	BSB         string
	BankAccount string
}

// Generate writes the synthetic firm: three clients, believable suppliers,
// and a mix of clean bills and one example of each Phase 0 check failure.
func Generate(opts Options) (int, error) {
	if opts.OutDir == "" {
		opts.OutDir = "fixtures/invoices"
	}
	if err := os.MkdirAll(opts.OutDir, 0o755); err != nil {
		return 0, err
	}
	if err := clearGenerated(opts.OutDir); err != nil {
		return 0, err
	}

	clients := demoClients()
	suppliers := demoSuppliers()
	invoices := demoInvoices()
	byClient := map[string]demoClient{}
	for _, c := range clients {
		byClient[c.ID] = c
	}
	bySupplier := map[string]demoSupplier{}
	for _, s := range suppliers {
		bySupplier[s.Name] = s
	}

	var truths []domain.GroundTruth
	var scenarios []scenarioRow
	for _, inv := range invoices {
		client, ok := byClient[inv.Client]
		if !ok {
			return 0, fmt.Errorf("unknown client %s", inv.Client)
		}
		supplier, ok := bySupplier[inv.Supplier]
		if !ok {
			return 0, fmt.Errorf("unknown supplier %s", inv.Supplier)
		}
		gt, source, err := buildInvoice(inv, client, supplier)
		if err != nil {
			return 0, err
		}
		if err := writeFixture(opts.OutDir, gt, source); err != nil {
			return 0, err
		}
		truths = append(truths, gt)
		scenarios = append(scenarios, scenarioRow{
			FixtureID:     inv.ID,
			InvoiceNumber: inv.Number,
			Client:        client.Name,
			Scenario:      inv.Scenario,
			SeededErrors:  inv.Seeded,
		})
	}

	if err := writeABNMirror(filepath.Join(filepath.Dir(opts.OutDir), "abn-mirror", "mirror.json"), suppliers, clients); err != nil {
		return 0, err
	}

	manifest := struct {
		Count     int           `json:"count"`
		Corpus    string        `json:"corpus"`
		Clients   []demoClient  `json:"clients"`
		Scenarios []scenarioRow `json:"scenarios"`
		// Deregistered is the supplier whose GST registration has ended.
		Deregistered string `json:"deregistered_abn"`
	}{
		Count:        len(invoices),
		Corpus:       "au-accountant-demo",
		Clients:      clients,
		Scenarios:    scenarios,
		Deregistered: digits(bySupplier["Lane Cove Catering Pty Ltd"].ABN),
	}
	mb, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return 0, err
	}
	if err := os.WriteFile(filepath.Join(opts.OutDir, "manifest.json"), mb, 0o644); err != nil {
		return 0, err
	}
	gb, err := json.MarshalIndent(truths, "", "  ")
	if err != nil {
		return 0, err
	}
	if err := os.WriteFile(filepath.Join(opts.OutDir, "ground-truth.json"), gb, 0o644); err != nil {
		return 0, err
	}
	return len(invoices), nil
}

type scenarioRow struct {
	FixtureID     string   `json:"fixture_id"`
	InvoiceNumber string   `json:"invoice_number"`
	Client        string   `json:"client"`
	Scenario      string   `json:"scenario"`
	SeededErrors  []string `json:"seeded_errors,omitempty"`
}

func demoClients() []demoClient {
	return []demoClient{
		{ID: clientHarbour, Name: "Harbour & Co Consulting Pty Ltd", ABN: "33102417032", Address: "Level 8, 1 Margaret Street, Sydney NSW 2000"},
		{ID: clientRedgum, Name: "Redgum Hospitality Pty Ltd", ABN: "45678912371", Address: "210 Swan Street, Richmond VIC 3121"},
		{ID: clientBanksia, Name: "Banksia Family Law Pty Ltd", ABN: "30111222361", Address: "Level 2, 75 Eagle Street, Brisbane QLD 4000"},
	}
}

func demoSuppliers() []demoSupplier {
	return []demoSupplier{
		{Name: "Northside Plumbing & Gas Pty Ltd", ABN: "84001234609", Address: "12 Walker Street, North Sydney NSW 2060", BSB: "062-182", Account: "44556671", Typical: "528.00"},
		{Name: "Pacific Cloud Software Pty Ltd", ABN: "22004567891", Address: "Level 4, 120 Sussex Street, Sydney NSW 2000", BSB: "082-001", Account: "11223344", Typical: "99.00"},
		{Name: "Harbour Stationery Co Pty Ltd", ABN: "15098765450", Address: "88 George Street, The Rocks NSW 2000", BSB: "062-010", Account: "55667788", Typical: "70.95"},
		{Name: "Southern Cross Internet Pty Ltd", ABN: "49012345686", Address: "5 Martin Place, Sydney NSW 2000", BSB: "032-000", Account: "10293847", Typical: "141.90"},
		{Name: "Watt & Co Electricians Pty Ltd", ABN: "86007654338", Address: "40 Military Road, Neutral Bay NSW 2089", BSB: "062-200", Account: "22334455", Typical: "396.00"},
		{Name: "Kingsford Print Pty Ltd", ABN: "25001478548", Address: "19 Gardeners Road, Kingsford NSW 2032", BSB: "062-300", Account: "33445566", Typical: "264.00"},
		{Name: "Lane Cove Catering Pty Ltd", ABN: "94003322122", Address: "8 Burns Bay Road, Lane Cove NSW 2066", GSTTo: "2024-06-30", BSB: "062-400", Account: "44556677", Typical: "242.00"},
		{Name: "Harbour City Couriers Pty Ltd", ABN: "12009876559", Address: "14 Clarence Street, Sydney NSW 2000", BSB: "062-500", Account: "55667789", Typical: "204.60"},
		{Name: "Yarra Fresh Markets Pty Ltd", ABN: "58001239892", Address: "210 Swan Street, Richmond VIC 3121", BSB: "033-100", Account: "66778899", Typical: "86.40"},
		{Name: "Southbank Cleaning Services Pty Ltd", ABN: "81002345770", Address: "3 Southbank Boulevard, Southbank VIC 3006", BSB: "033-200", Account: "77889900", Typical: "594.00"},
		{Name: "Yarra Energy Retail Pty Ltd", ABN: "61004568180", Address: "Level 10, 500 Bourke Street, Melbourne VIC 3000", BSB: "033-300", Account: "88990011", Typical: "968.00"},
		{Name: "Queen Street Conveyancing Pty Ltd", ABN: "72003457023", Address: "90 Queen Street, Melbourne VIC 3000", BSB: "033-400", Account: "99001122", Typical: "640.00"},
		{Name: "Carlton Kitchen Co Pty Ltd", ABN: "91005678290", Address: "55 Lygon Street, Carlton VIC 3053", BSB: "033-500", Account: "10111213", Typical: "2640.00"},
		{Name: "Docklands Linen Service Pty Ltd", ABN: "27007890151", Address: "18 Docklands Drive, Docklands VIC 3008", BSB: "033-600", Account: "12131415", Typical: "225.00"},
		{Name: "Creek Street Stationery Pty Ltd", ABN: "36008901249", Address: "75 Creek Street, Brisbane QLD 4000", BSB: "064-000", Account: "13141516", Typical: "49.50"},
		{Name: "River Transcripts Pty Ltd", ABN: "47009012350", Address: "12 Eagle Street, Brisbane QLD 4000", BSB: "064-100", Account: "14151617", Typical: "352.00"},
		{Name: "Spring Hill Motor Inn Pty Ltd", ABN: "68002345960", Address: "28 Leichhardt Street, Spring Hill QLD 4000", BSB: "064-200", Account: "15161718", Typical: "451.00"},
		{Name: "Fortitude Cleaning Pty Ltd", ABN: "79003456881", Address: "6 James Street, Fortitude Valley QLD 4006", BSB: "064-300", Account: "16171819", Typical: "302.50"},
		{Name: "West End Print Pty Ltd", ABN: "53001456793", Address: "140 Boundary Street, West End QLD 4101", BSB: "064-400", Account: "17181920", Typical: "168.00"},
		{Name: "Northside Plumbers & Gas Pty Ltd", ABN: "51000000680", Address: "14 Walker Street, North Sydney NSW 2060", BSB: "062-999", Account: "10020030", NewSupplier: true},
		{Name: "Cancelled Supplies Pty Ltd", ABN: "51000001684", Address: "9 Edward Street, Brisbane QLD 4000", BSB: "064-777", Account: "20030040", Cancelled: true, NewSupplier: true},
		{Name: "Eagle Street Catering Pty Ltd", ABN: "51000002688", Address: "80 Eagle Street, Brisbane QLD 4000", BSB: "064-500", Account: "18192021", Typical: "900.00"},
	}
}

func demoInvoices() []demoInvoice {
	h, r, b := clientHarbour, clientRedgum, clientBanksia
	return []demoInvoice{
		{ID: "inv-001", Client: h, Supplier: "Northside Plumbing & Gas Pty Ltd", Number: "NS-1842", Date: "2026-11-12", Description: "Gas compliance certificate, Margaret Street office", Ex: "480.00", Tax: "GST", Account: "473", Scenario: "clean", Confidence: 0.98},
		{ID: "inv-002", Client: h, Supplier: "Pacific Cloud Software Pty Ltd", Number: "PC-3391", Date: "2026-11-03", Description: "Workspace subscription, 3 users, November", Ex: "90.00", Tax: "GST", Account: "485", Scenario: "clean", Confidence: 0.99},
		{ID: "inv-003", Client: h, Supplier: "Harbour Stationery Co Pty Ltd", Number: "HS-2204", Date: "2026-11-18", Description: "A4 letterhead and envelopes", Ex: "64.50", Tax: "GST", Account: "461", Scenario: "clean", Confidence: 0.97},
		{ID: "inv-004", Client: h, Supplier: "Southern Cross Internet Pty Ltd", Number: "SC-1188", Date: "2026-11-01", Description: "NBN business 100/40, November", Ex: "129.00", Tax: "GST", Account: "489", Scenario: "clean", Confidence: 0.98},
		{ID: "inv-005", Client: h, Supplier: "Watt & Co Electricians Pty Ltd", Number: "WC-7741", Date: "2026-11-21", Description: "Switchboard inspection, 2 hours", Ex: "360.00", Tax: "GST", Account: "999", Scenario: "gated-suspense", Seeded: []string{"CHK-ACCT-VALID"}, Confidence: 0.95},
		{ID: "inv-006", Client: h, Supplier: "Kingsford Print Pty Ltd", Number: "KP-901", Date: "2026-11-11", Description: "Quote for 500 letterheads, uncoated", Ex: "240.00", GST: "24.00", Total: "264.00", Tax: "GST", Account: "461", TaxInvoice: false, ShowABN: false, Scenario: "not-tax-invoice", Seeded: []string{"CHK-INV-FIELDS"}, Note: "Ask them to reissue this as a tax invoice with their ABN.", Confidence: 0.9},
		{ID: "inv-007", Client: h, Supplier: "Lane Cove Catering Pty Ltd", Number: "LC-5521", Date: "2026-11-09", Description: "Working lunch, client workshop", Ex: "220.00", Tax: "GST", Account: "420", Scenario: "gst-registration-ended", Seeded: []string{"CHK-GST-ABN"}, Confidence: 0.93},
		{ID: "inv-008", Client: h, Supplier: "Harbour City Couriers Pty Ltd", Number: "BC-4402", Date: "2026-11-04", Description: "Overnight satchel, Melbourne filing", Ex: "186.00", Tax: "GST", Account: "425", Scenario: "duplicate-original", Confidence: 0.98},
		{ID: "inv-009", Client: h, Supplier: "Harbour City Couriers Pty Ltd", Number: "BC-4402", Date: "2026-11-06", Description: "Overnight satchel, Melbourne filing", Ex: "186.00", Tax: "GST", Account: "425", Scenario: "duplicate-copy", Seeded: []string{"CHK-DUP-PAYMENT"}, Note: "Second copy of BC-4402, emailed again on 6 November.", Confidence: 0.97},
		{ID: "inv-010", Client: r, Supplier: "Yarra Fresh Markets Pty Ltd", Number: "YF-331", Date: "2026-11-08", Description: "Mixed salad leaves, sourdough and milk (basic food)", Ex: "86.40", Tax: "FRE", Account: "310", Scenario: "gst-free-food", Confidence: 0.96},
		{ID: "inv-011", Client: r, Supplier: "Southbank Cleaning Services Pty Ltd", Number: "SB-1902", Date: "2026-11-14", Description: "Night clean, Richmond cafe", Ex: "540.00", Tax: "GST", Account: "408", Scenario: "clean", Confidence: 0.98},
		{ID: "inv-012", Client: r, Supplier: "Yarra Energy Retail Pty Ltd", Number: "YE-8841", Date: "2026-11-16", Description: "Electricity, Richmond cafe, 1–31 October", Ex: "880.00", Tax: "GST", Account: "445", Scenario: "clean", Confidence: 0.97},
		{ID: "inv-013", Client: r, Supplier: "Queen Street Conveyancing Pty Ltd", Number: "QS-19", Date: "2026-11-02", Description: "Stamp duty on dishwasher finance (no GST)", Ex: "640.00", Tax: "BAS Excluded", Account: "429", Scenario: "bas-excluded", Confidence: 0.95},
		{ID: "inv-014", Client: r, Supplier: "Carlton Kitchen Co Pty Ltd", Number: "CK-4410", Date: "2026-11-19", Description: "Staff Christmas lunch, 18 November", Ex: "2400.00", Tax: "GST", Account: "420", ShowBuyer: false, Scenario: "buyer-missing-1000", Seeded: []string{"CHK-INV-1000"}, Confidence: 0.94},
		{ID: "inv-015", Client: r, Supplier: "Docklands Linen Service Pty Ltd", Number: "DL-778", Date: "2026-11-07", Description: "Table linen hire, Richmond cafe", Ex: "200.00", GST: "25.00", Total: "225.00", Tax: "GST", Account: "429", Scenario: "gst-wrong-rate", Seeded: []string{"CHK-GST-ARITH"}, Note: "Supplier calculated GST at 12.5% ($25 on $200). Australian GST is 10% ($20).", Confidence: 0.92},
		{ID: "inv-016", Client: b, Supplier: "Creek Street Stationery Pty Ltd", Number: "CS-55", Date: "2026-11-05", Description: "Lever arch files and toner", Ex: "45.00", Tax: "GST", Account: "461", Scenario: "clean", Confidence: 0.99},
		{ID: "inv-017", Client: b, Supplier: "River Transcripts Pty Ltd", Number: "RT-3002", Date: "2026-11-10", Description: "Transcript, Nguyen matter, 10 November", Ex: "320.00", Tax: "GST", Account: "441", Scenario: "clean", Confidence: 0.98},
		{ID: "inv-018", Client: b, Supplier: "Spring Hill Motor Inn Pty Ltd", Number: "SH-88", Date: "2026-11-22", Description: "Accommodation, partner conference 21–22 November", Ex: "410.00", Tax: "GST", Account: "493", Scenario: "clean", Confidence: 0.97},
		{ID: "inv-019", Client: b, Supplier: "Fortitude Cleaning Pty Ltd", Number: "FC-612", Date: "2026-11-15", Description: "Weekly clean, Eagle Street office", Ex: "275.00", Tax: "GST", Account: "408", Scenario: "clean", Confidence: 0.98},
		{ID: "inv-020", Client: b, Supplier: "West End Print Pty Ltd", Number: "WE-1408", Date: "2026-11-13", Description: "Business cards, 250, uncoated", Ex: "150.00", GST: "18.00", Total: "168.00", DocGST: "15.00", DocTotal: "165.00", Tax: "GST", Account: "461", Scenario: "extraction-gst", Seeded: []string{"CHK-GST-ARITH"}, Note: "The paper invoice shows GST $15.00 and total $165.00. The extractor read $18.00 and $168.00.", Confidence: 0.62},
		{ID: "inv-021", Client: h, Supplier: "Northside Plumbing & Gas Pty Ltd", Number: "NS-2201", Date: "2026-11-24", Description: "Emergency make-safe, after-hours callout", Ex: "2000.00", Tax: "GST", Account: "473", BSB: "032-099", BankAccount: "99887766", Scenario: "bank-details-changed", Seeded: []string{"CHK-FRAUD-BANK", "CHK-FRAUD-REMIT", "CHK-FRAUD-AMOUNT", "CHK-FRAUD-ROUND"}, Note: "Please note our new bank details and arrange urgent payment to the account below.", Confidence: 0.91},
		{ID: "inv-022", Client: h, Supplier: "Northside Plumbers & Gas Pty Ltd", Number: "NP-17", Date: "2099-04-11", Description: "Callout, blocked drain, Walker Street", Ex: "150.00", Tax: "GST", Account: "473", Scenario: "lookalike-supplier", Seeded: []string{"CHK-FRAUD-LOOKALIKE", "CHK-FRAUD-DATE"}, Confidence: 0.88},
		{ID: "inv-023", Client: r, Supplier: "Yarra Fresh Markets Pty Ltd", Number: "MF-12", Date: "2026-11-18", Description: "Produce, Richmond cafe", Ex: "40.00", Tax: "GST", Account: "310", DisplayName: "Melbourne Fresh Direct Pty Ltd", Scenario: "abn-name-mismatch", Seeded: []string{"CHK-FRAUD-ABNNAME"}, Confidence: 0.9},
		{ID: "inv-024", Client: b, Supplier: "Cancelled Supplies Pty Ltd", Number: "CX-100", Date: "2026-11-12", Description: "Office consumables", Ex: "100.00", Tax: "GST", Account: "453", Scenario: "abn-cancelled", Seeded: []string{"CHK-FRAUD-ABNSTATUS"}, Confidence: 0.86},
		{ID: "inv-025", Client: r, Supplier: "Southbank Cleaning Services Pty Ltd", Number: "SB-2044", Date: "2026-11-27", Description: "Night clean, Richmond cafe", Ex: "540.00", Tax: "GST", Account: "408", Scenario: "near-duplicate", Seeded: []string{"CHK-FRAUD-NEARDUP"}, Note: "Same amount as SB-1902, different invoice number.", Confidence: 0.93},
		{ID: "inv-026", Client: b, Supplier: "Eagle Street Catering Pty Ltd", Number: "ES-88", Date: "2026-11-21", Description: "Board lunch, Eagle Street", Ex: "800.00", Tax: "GST", Account: "420", Scenario: "split-under-threshold", Seeded: []string{"CHK-FRAUD-SPLIT"}, Note: "Second catering bill this fortnight, just under the approval limit.", Confidence: 0.9},
	}
}

func buildInvoice(inv demoInvoice, client demoClient, supplier demoSupplier) (domain.GroundTruth, string, error) {
	ex, err := decimal.NewFromString(inv.Ex)
	if err != nil {
		return domain.GroundTruth{}, "", err
	}
	gst, total := gstAndTotal(ex, inv.Tax)
	if inv.GST != "" {
		gst, err = decimal.NewFromString(inv.GST)
		if err != nil {
			return domain.GroundTruth{}, "", err
		}
	}
	if inv.Total != "" {
		total, err = decimal.NewFromString(inv.Total)
		if err != nil {
			return domain.GroundTruth{}, "", err
		}
	}
	docGST, docTotal := gst, total
	if inv.DocGST != "" {
		docGST, err = decimal.NewFromString(inv.DocGST)
		if err != nil {
			return domain.GroundTruth{}, "", err
		}
		docTotal, err = decimal.NewFromString(inv.DocTotal)
		if err != nil {
			return domain.GroundTruth{}, "", err
		}
	}

	showABN := true
	if inv.Scenario == "not-tax-invoice" {
		showABN = inv.ShowABN
	}
	showBuyer := true
	if inv.Scenario == "buyer-missing-1000" {
		showBuyer = false
	}
	taxInvoice := inv.Scenario != "not-tax-invoice"
	conf := inv.Confidence
	if conf == 0 {
		conf = 0.97
	}

	name := supplier.Name
	if inv.DisplayName != "" {
		name = inv.DisplayName
	}
	paper := supplier
	paper.Name = name
	if inv.BSB != "" {
		paper.BSB = inv.BSB
	}
	if inv.BankAccount != "" {
		paper.Account = inv.BankAccount
	}

	extracted := domain.ExtractedInvoice{
		SupplierName:    name,
		InvoiceNumber:   inv.Number,
		IssueDate:       inv.Date,
		Description:     inv.Description,
		LineAmountExGST: ex,
		GSTAmount:       gst,
		TotalIncGST:     total,
		AccountCode:     inv.Account,
		TaxCode:         inv.Tax,
		IsTaxInvoice:    taxInvoice,
		Currency:        "AUD",
		Confidence:      conf,
	}
	if showABN {
		extracted.SupplierABN = formatABN(supplier.ABN)
	}
	if showBuyer {
		extracted.BuyerName = client.Name
		extracted.BuyerABN = formatABN(client.ABN)
	}

	source := renderSource(inv, client, paper, docGST, docTotal, showABN, showBuyer, taxInvoice)
	gt := domain.GroundTruth{
		ExtractedInvoice: extracted,
		SeededErrors:     inv.Seeded,
		FixtureID:        inv.ID,
		ClientID:         client.ID,
	}
	return gt, source, nil
}

func gstAndTotal(ex decimal.Decimal, tax string) (decimal.Decimal, decimal.Decimal) {
	if tax == "FRE" || tax == "BAS Excluded" {
		return decimal.Zero, ex
	}
	gst := ex.Div(decimal.NewFromInt(10)).Round(2)
	return gst, ex.Add(gst)
}

func renderSource(inv demoInvoice, client demoClient, supplier demoSupplier, gst, total decimal.Decimal, showABN, showBuyer, taxInvoice bool) string {
	var b strings.Builder
	if taxInvoice {
		b.WriteString("TAX INVOICE\n")
	} else {
		b.WriteString("QUOTATION — this is not a tax invoice\n")
	}
	fmt.Fprintf(&b, "Supplier: %s\n", supplier.Name)
	if supplier.Address != "" {
		b.WriteString(supplier.Address + "\n")
	}
	if showABN {
		fmt.Fprintf(&b, "ABN: %s\n", formatABN(supplier.ABN))
	} else {
		b.WriteString("ABN:\n")
	}
	fmt.Fprintf(&b, "Invoice: %s\n", inv.Number)
	fmt.Fprintf(&b, "Date: %s\n", longDate(inv.Date))
	fmt.Fprintf(&b, "Description: %s\n", inv.Description)
	fmt.Fprintf(&b, "Ex-GST: %s\n", mustMoney(inv.Ex))
	fmt.Fprintf(&b, "GST: %s\n", gst.StringFixed(2))
	fmt.Fprintf(&b, "Total: %s\n", total.StringFixed(2))
	if showBuyer {
		fmt.Fprintf(&b, "Buyer: %s\n", client.Name)
		if client.Address != "" {
			b.WriteString(client.Address + "\n")
		}
		fmt.Fprintf(&b, "Buyer ABN: %s\n", formatABN(client.ABN))
	}
	fmt.Fprintf(&b, "Account: %s\n", inv.Account)
	fmt.Fprintf(&b, "Tax code: %s\n", inv.Tax)
	if supplier.BSB != "" {
		fmt.Fprintf(&b, "BSB: %s\n", supplier.BSB)
	}
	if supplier.Account != "" {
		fmt.Fprintf(&b, "Bank account: %s\n", supplier.Account)
	}
	if inv.Note != "" {
		fmt.Fprintf(&b, "\n%s\n", inv.Note)
	}
	return b.String()
}

func mustMoney(s string) string {
	d, err := decimal.NewFromString(s)
	if err != nil {
		return s
	}
	return d.StringFixed(2)
}

func longDate(iso string) string {
	t, err := time.Parse("2006-01-02", iso)
	if err != nil {
		return iso
	}
	return t.Format("2 January 2006")
}

func clearGenerated(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		name := e.Name()
		if name == "README.md" || name == ".gitkeep" || strings.HasPrefix(name, ".") {
			continue
		}
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	return nil
}

func writeFixture(dir string, gt domain.GroundTruth, source string) error {
	if err := os.WriteFile(filepath.Join(dir, gt.FixtureID+".txt"), []byte(source), 0o644); err != nil {
		return err
	}
	eb, err := json.MarshalIndent(gt.ExtractedInvoice, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, gt.FixtureID+".extract.json"), eb, 0o644); err != nil {
		return err
	}
	gb, err := json.MarshalIndent(gt, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, gt.FixtureID+".truth.json"), gb, 0o644)
}

func writeABNMirror(path string, suppliers []demoSupplier, clients []demoClient) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	type entry struct {
		ABN              string  `json:"abn"`
		EntityName       string  `json:"entity_name"`
		Active           bool    `json:"active"`
		GSTRegistered    bool    `json:"gst_registered"`
		GSTEffectiveFrom *string `json:"gst_effective_from,omitempty"`
		GSTEffectiveTo   *string `json:"gst_effective_to,omitempty"`
	}
	from := "2018-07-01"
	var entries []entry
	seen := map[string]bool{}
	add := func(e entry) {
		abn := digits(e.ABN)
		if seen[abn] {
			return
		}
		seen[abn] = true
		e.ABN = abn
		entries = append(entries, e)
	}
	for _, s := range suppliers {
		e := entry{ABN: s.ABN, EntityName: s.Name, Active: !s.Cancelled, GSTRegistered: !s.Cancelled, GSTEffectiveFrom: &from}
		if s.Cancelled {
			e.GSTEffectiveFrom = nil
		}
		if s.GSTTo != "" {
			to := s.GSTTo
			e.GSTEffectiveTo = &to
		}
		add(e)
	}
	for _, c := range clients {
		add(entry{ABN: c.ABN, EntityName: c.Name, Active: true, GSTRegistered: true, GSTEffectiveFrom: &from})
	}
	// Classic fixture ABNs used by the checks tests and older examples.
	add(entry{ABN: "51824753556", EntityName: "Acme Supplies Pty Ltd", Active: true, GSTRegistered: true, GSTEffectiveFrom: &from})
	add(entry{ABN: "53004085616", EntityName: "Deregistered Co", Active: true, GSTRegistered: false})
	b, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

func formatABN(digits string) string {
	d := domain.NormaliseABN(digits)
	if len(d) != 11 {
		return digits
	}
	return d[0:2] + " " + d[2:5] + " " + d[5:8] + " " + d[8:11]
}

func digits(s string) string {
	return domain.NormaliseABN(s)
}
