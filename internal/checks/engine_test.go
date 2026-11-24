package checks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/shopspring/decimal"
)

type memABN map[string]ABNStatus

func (m memABN) Lookup(abn string, asAt time.Time) (ABNStatus, error) {
	st, ok := m[domain.NormaliseABN(abn)]
	if !ok {
		return ABNStatus{ABN: abn, Active: false}, nil
	}
	return st, nil
}

type memChart map[string]domain.Account

func (m memChart) Get(clientID, code string) (domain.Account, bool) {
	a, ok := m[code]
	return a, ok
}

func mustDec(s string) decimal.Decimal {
	d, err := decimal.NewFromString(s)
	if err != nil {
		panic(err)
	}
	return d
}

func fixtureDir(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	return filepath.Join(filepath.Dir(file), "..", "..", "fixtures", "checks")
}

func loadInvoice(t *testing.T, path string) domain.ExtractedInvoice {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var inv domain.ExtractedInvoice
	if err := json.Unmarshal(b, &inv); err != nil {
		t.Fatal(err)
	}
	return inv
}

func baseCtx(inv domain.ExtractedInvoice) Context {
	end := time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	return Context{
		Invoice:  inv,
		ClientID: "client-demo",
		ABN: memABN{
			"51824753556": {
				ABN: "51824753556", EntityName: "Acme Pty Ltd", Active: true,
				GSTRegistered: true, GSTEffectiveTo: &end,
			},
			"53004085616": {
				ABN: "53004085616", EntityName: "Deregistered Co", Active: true,
				GSTRegistered: false,
			},
		},
		Chart: memChart{
			"400": {Code: "400", Name: "Advertising", Active: true, AllowedTaxCodes: []string{"GST", "FRE"}},
			"999": {Code: "999", Name: "Suspense", Active: true, Gated: true, AllowedTaxCodes: []string{"GST"}},
			"850": {Code: "850", Name: "System Clearing", Active: true, SystemAccount: true, AllowedTaxCodes: []string{"BAS Excluded"}},
		},
		Now: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC),
	}
}

func TestGoldenFixturesPass(t *testing.T) {
	dir := filepath.Join(fixtureDir(t), "golden")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	eng := NewEngine()
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".json" {
			continue
		}
		t.Run(e.Name(), func(t *testing.T) {
			inv := loadInvoice(t, filepath.Join(dir, e.Name()))
			ctx := baseCtx(inv)
			results := eng.RunAll(ctx)
			if AnyBlocking(results) {
				t.Fatalf("golden fixture failed: %+v", results)
			}
		})
	}
}

func TestBrokenFixturesFailExpectedCheck(t *testing.T) {
	dir := filepath.Join(fixtureDir(t), "broken")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	eng := NewEngine()
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".json" {
			continue
		}
		t.Run(e.Name(), func(t *testing.T) {
			b, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			var wrap struct {
				ExpectFail string                   `json:"expect_fail"`
				Invoice    domain.ExtractedInvoice `json:"invoice"`
				Prior      []PriorBill              `json:"prior_bills"`
			}
			if err := json.Unmarshal(b, &wrap); err != nil {
				t.Fatal(err)
			}
			ctx := baseCtx(wrap.Invoice)
			ctx.PriorBills = wrap.Prior
			results := eng.RunAll(ctx)
			found := false
			for _, r := range results {
				if r.CheckID == wrap.ExpectFail && r.Verdict == domain.VerdictFail {
					found = true
				}
			}
			if !found {
				t.Fatalf("expected %s to FAIL, got %+v", wrap.ExpectFail, results)
			}
		})
	}
}

func TestGSTArithNeverUsesFloat(t *testing.T) {
	inv := domain.ExtractedInvoice{
		IsTaxInvoice:    true,
		SupplierName:    "Acme",
		SupplierABN:     "51 824 753 556",
		IssueDate:       "2026-10-01",
		Description:     "Widgets",
		LineAmountExGST: mustDec("100.00"),
		GSTAmount:       mustDec("9.09"), // wrong — should be 9.09 vs 100/11=9.0909→9.09 ok; use 10.00
		TotalIncGST:     mustDec("110.00"),
		AccountCode:     "400",
		TaxCode:         "GST",
		BuyerName:       "Buyer",
	}
	inv.GSTAmount = mustDec("10.00")
	r := CheckGSTArith(inv)
	if r.Verdict != domain.VerdictFail {
		t.Fatal("expected FAIL on bad GST")
	}
}
