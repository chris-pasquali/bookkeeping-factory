package synth

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"time"

	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/shopspring/decimal"
)

// Valid supplier pool — generated/verified at init.
var suppliers []struct {
	ABN  string
	Name string
}

var buyerABN = "33102417032"
var buyerName = "Pilot Co Pty Ltd"

var clientIDs = []string{
	"01JBKFAC000000000000000101",
	"01JBKFAC000000000000000102",
}

func init() {
	// Build a pool of valid ABNs by searching.
	names := []string{
		"Acme Supplies Pty Ltd", "Harbour Office Co", "Outback IT Services",
		"Sydney Print Works", "Melbourne Freight Pty Ltd", "Brisbane Clean Co",
		"Perth Power Tools", "Adelaide Legal Support", "Hobart Stationery",
		"Darwin Remote Ops", "Canberra Advisory Group", "Gold Coast Events",
		"Newcastle Steel Pty Ltd", "Wollongong Glass Co", "Geelong Parts Ltd",
		"Cairns Tourism Ops", "Townsville Marine", "Ballarat Bakery Supply",
		"Bendigo Farm Gear", "Toowoomba Ag Services",
	}
	found := generateValidABNs(len(names) + 5)
	for i, name := range names {
		suppliers = append(suppliers, struct {
			ABN  string
			Name string
		}{ABN: found[i], Name: name})
	}
	// Ensure classic demo ABN is included.
	suppliers[0] = struct {
		ABN  string
		Name string
	}{"51824753556", "Acme Supplies Pty Ltd"}
}

func generateValidABNs(n int) []string {
	out := []string{}
	// Deterministic search from a seed space.
	for base := 10000000000; len(out) < n && base < 90000000000; base++ {
		cand := fmt.Sprintf("%011d", base)
		if domain.ValidABN(cand) {
			out = append(out, cand)
		}
		// stride to speed up
		base += 97
	}
	if !domain.ValidABN(buyerABN) {
		// find one for buyer
		for i := 33000000000; i < 34000000000; i++ {
			cand := fmt.Sprintf("%011d", i)
			if domain.ValidABN(cand) {
				buyerABN = cand
				break
			}
		}
	}
	return out
}

// Options for generation.
type Options struct {
	Count  int
	Seed   int64
	OutDir string
}

// Generate writes ~Count synthetic AU invoices with ground truth and seeded errors.
func Generate(opts Options) error {
	if opts.Count <= 0 {
		opts.Count = 100
	}
	if opts.Seed == 0 {
		opts.Seed = 42
	}
	if opts.OutDir == "" {
		opts.OutDir = "fixtures/invoices"
	}
	if err := os.MkdirAll(opts.OutDir, 0o755); err != nil {
		return err
	}
	rng := rand.New(rand.NewSource(opts.Seed))

	// Seed plan: ~8 GST arith, ~6 ABN, ~5 dup, rest clean.
	seedGST := map[int]bool{}
	seedABN := map[int]bool{}
	seedDup := map[int]bool{}
	for len(seedGST) < 8 {
		seedGST[rng.Intn(opts.Count)] = true
	}
	for len(seedABN) < 6 {
		i := rng.Intn(opts.Count)
		if seedGST[i] {
			continue
		}
		seedABN[i] = true
	}
	for len(seedDup) < 5 {
		i := rng.Intn(opts.Count)
		if seedGST[i] || seedABN[i] {
			continue
		}
		seedDup[i] = true
	}

	type meta struct {
		Count        int      `json:"count"`
		Seed         int64    `json:"seed"`
		SeededGST    []string `json:"seeded_gst_arith"`
		SeededABN    []string `json:"seeded_gst_abn"`
		SeededDup    []string `json:"seeded_dup_payment"`
		BuyerABN     string   `json:"buyer_abn"`
		Deregistered string   `json:"deregistered_abn"`
	}
	m := meta{Count: opts.Count, Seed: opts.Seed, BuyerABN: buyerABN}

	// Pick a deregistered ABN (valid checksum, marked not GST in mirror).
	dereg := ""
	for _, s := range suppliers {
		if s.ABN != "51824753556" {
			dereg = s.ABN
			break
		}
	}
	m.Deregistered = dereg

	var dupSource *domain.GroundTruth

	manifest := []domain.GroundTruth{}

	cleanSuppliers := make([]struct {
		ABN  string
		Name string
	}, 0, len(suppliers))
	for _, s := range suppliers {
		if s.ABN != dereg {
			cleanSuppliers = append(cleanSuppliers, s)
		}
	}
	if len(cleanSuppliers) == 0 {
		return fmt.Errorf("no GST-registered suppliers available")
	}

	for i := 0; i < opts.Count; i++ {
		id := fmt.Sprintf("inv-%03d", i+1)
		// Clean invoices never draw the deregistered ABN. Only the seeded
		// CHK-GST-ABN cases assign it, below.
		sup := cleanSuppliers[rng.Intn(len(cleanSuppliers))]
		clientID := clientIDs[i%len(clientIDs)]
		dollars := 20 + rng.Intn(2500)
		cents := rng.Intn(100)
		exGST := decimal.NewFromInt(int64(dollars)).Add(decimal.NewFromInt(int64(cents)).Shift(-2))
		// GST is 10% of the ex-GST amount, rounded half away from zero to the cent.
		gst := exGST.Div(decimal.NewFromInt(10)).Round(2)
		total := exGST.Add(gst)
		day := 1 + rng.Intn(28)
		month := 1 + rng.Intn(10)
		issue := time.Date(2026, time.Month(month), day, 0, 0, 0, 0, time.UTC)
		invNum := fmt.Sprintf("INV-%04d", 1000+i)
		acct := []string{"400", "420", "453"}[rng.Intn(3)]
		desc := []string{
			"Office supplies", "Monthly retainer", "Freight", "Software subscription",
			"Cleaning services", "Printing", "Hardware", "Professional fees",
		}[rng.Intn(8)]

		gt := domain.GroundTruth{
			FixtureID: id,
			ClientID:  clientID,
			ExtractedInvoice: domain.ExtractedInvoice{
				SupplierName:    sup.Name,
				SupplierABN:     formatABN(sup.ABN),
				InvoiceNumber:   invNum,
				IssueDate:       issue.Format("2006-01-02"),
				Description:     desc,
				LineAmountExGST: exGST,
				GSTAmount:       gst,
				TotalIncGST:     total,
				BuyerName:       buyerName,
				BuyerABN:        formatABN(buyerABN),
				AccountCode:     acct,
				TaxCode:         "GST",
				IsTaxInvoice:    true,
				Currency:        "AUD",
				Confidence:      0.96,
			},
		}

		switch {
		case seedGST[i]:
			// Corrupt GST intentionally.
			gt.GSTAmount = gst.Add(decimal.NewFromInt(5))
			gt.TotalIncGST = exGST.Add(gt.GSTAmount)
			gt.SeededErrors = []string{"CHK-GST-ARITH"}
			m.SeededGST = append(m.SeededGST, id)
		case seedABN[i]:
			gt.SupplierName = "Deregistered Co"
			gt.SupplierABN = formatABN(dereg)
			gt.SeededErrors = []string{"CHK-GST-ABN"}
			m.SeededABN = append(m.SeededABN, id)
		case seedDup[i]:
			if dupSource == nil {
				// First dup seed becomes the source; keep clean and remember.
				cp := gt
				dupSource = &cp
				gt.SeededErrors = nil
			} else {
				gt.SupplierName = dupSource.SupplierName
				gt.SupplierABN = dupSource.SupplierABN
				gt.InvoiceNumber = dupSource.InvoiceNumber
				gt.LineAmountExGST = dupSource.LineAmountExGST
				gt.GSTAmount = dupSource.GSTAmount
				gt.TotalIncGST = dupSource.TotalIncGST
				gt.ClientID = dupSource.ClientID
				d, _ := time.Parse("2006-01-02", dupSource.IssueDate)
				gt.IssueDate = d.AddDate(0, 0, 2).Format("2006-01-02")
				gt.SeededErrors = []string{"CHK-DUP-PAYMENT"}
				m.SeededDup = append(m.SeededDup, id)
			}
		}

		if err := writeFixture(opts.OutDir, gt); err != nil {
			return err
		}
		manifest = append(manifest, gt)
	}

	// ABN mirror for all suppliers + deregistered flag.
	if err := writeABNMirror(filepath.Join(filepath.Dir(opts.OutDir), "abn-mirror", "mirror.json"), suppliers, dereg, buyerABN); err != nil {
		return err
	}

	mb, _ := json.MarshalIndent(m, "", "  ")
	if err := os.WriteFile(filepath.Join(opts.OutDir, "manifest.json"), mb, 0o644); err != nil {
		return err
	}
	gb, _ := json.MarshalIndent(manifest, "", "  ")
	return os.WriteFile(filepath.Join(opts.OutDir, "ground-truth.json"), gb, 0o644)
}

func writeFixture(dir string, gt domain.GroundTruth) error {
	text := fmt.Sprintf(`TAX INVOICE
Supplier: %s
ABN: %s
Invoice: %s
Date: %s
Description: %s
ex_gst: %s
gst: %s
total: %s
buyer: %s
buyer_abn: %s
account: %s
tax_code: %s
`, gt.SupplierName, gt.SupplierABN, gt.InvoiceNumber, gt.IssueDate, gt.Description,
		gt.LineAmountExGST.StringFixed(2), gt.GSTAmount.StringFixed(2), gt.TotalIncGST.StringFixed(2),
		gt.BuyerName, gt.BuyerABN, gt.AccountCode, gt.TaxCode)

	txtPath := filepath.Join(dir, gt.FixtureID+".txt")
	if err := os.WriteFile(txtPath, []byte(text), 0o644); err != nil {
		return err
	}
	// Extraction sidecar (what mock extractor returns — includes seeded errors as-is).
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

func writeABNMirror(path string, suppliers []struct {
	ABN  string
	Name string
}, dereg, buyer string) error {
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
	from := "2020-01-01"
	var entries []entry
	seen := map[string]bool{}
	for _, s := range suppliers {
		if seen[s.ABN] {
			continue
		}
		seen[s.ABN] = true
		e := entry{ABN: s.ABN, EntityName: s.Name, Active: true, GSTRegistered: true, GSTEffectiveFrom: &from}
		if s.ABN == dereg {
			e.EntityName = "Deregistered Co"
			e.GSTRegistered = false
			e.GSTEffectiveFrom = nil
		}
		entries = append(entries, e)
	}
	entries = append(entries, entry{ABN: buyer, EntityName: buyerName, Active: true, GSTRegistered: true, GSTEffectiveFrom: &from})
	// Classic demo ABN
	if !seen["51824753556"] {
		entries = append(entries, entry{ABN: "51824753556", EntityName: "Acme Supplies Pty Ltd", Active: true, GSTRegistered: true, GSTEffectiveFrom: &from})
	}
	// Known deregistered fixture ABN used in checks broken fixtures
	entries = append(entries, entry{ABN: "53004085616", EntityName: "Deregistered Co", Active: true, GSTRegistered: false})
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
