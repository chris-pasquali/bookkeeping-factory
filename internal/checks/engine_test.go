package checks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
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
			"51000001684": {
				ABN: "51000001684", EntityName: "Cancelled Supplies Pty Ltd", Active: false,
				GSTRegistered: false,
			},
			"51000000680": {
				ABN: "51000000680", EntityName: "Northside Plumbers & Gas Pty Ltd", Active: true,
				GSTRegistered: true, GSTEffectiveTo: &end,
			},
		},
		Chart: memChart{
			"400": {Code: "400", Name: "Advertising", Active: true, AllowedTaxCodes: []string{"GST", "FRE", "BAS Excluded"}},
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
				ExpectFail       string                  `json:"expect_fail"`
				ExpectVerdict    string                  `json:"expect_verdict"`
				Invoice          domain.ExtractedInvoice `json:"invoice"`
				Prior            []PriorBill             `json:"prior_bills"`
				History          []PriorBill             `json:"history"`
				Suppliers        []SupplierRef           `json:"suppliers"`
				SourceText       string                  `json:"source_text"`
				BankBSBToken     string                  `json:"bank_bsb_token"`
				BankAccountToken string                  `json:"bank_account_token"`
				Now              string                  `json:"now"`
			}
			if err := json.Unmarshal(b, &wrap); err != nil {
				t.Fatal(err)
			}
			ctx := baseCtx(wrap.Invoice)
			ctx.PriorBills = wrap.Prior
			ctx.History = wrap.History
			ctx.Suppliers = wrap.Suppliers
			ctx.SourceText = wrap.SourceText
			ctx.BankBSBToken = wrap.BankBSBToken
			ctx.BankAccountToken = wrap.BankAccountToken
			if wrap.Now != "" {
				now, err := time.Parse("2006-01-02", wrap.Now)
				if err != nil {
					t.Fatal(err)
				}
				ctx.Now = now
			}
			results := eng.RunAll(ctx)
			want := wrap.ExpectVerdict
			if want == "" {
				want = domain.VerdictFail
			}
			found := false
			for _, r := range results {
				if r.CheckID == wrap.ExpectFail && r.Verdict == want {
					found = true
					if want == domain.VerdictFail && r.Severity != domain.SeverityBlock {
						t.Fatalf("%s severity %q, want block", r.CheckID, r.Severity)
					}
					if want == domain.VerdictWarn && r.Severity != domain.SeverityWarn {
						t.Fatalf("%s severity %q, want warn", r.CheckID, r.Severity)
					}
				}
			}
			if !found {
				t.Fatalf("expected %s to %s, got %+v", wrap.ExpectFail, want, results)
			}
		})
	}
}

func textbookInvoice(ex, gst, total, tax string) domain.ExtractedInvoice {
	return domain.ExtractedInvoice{
		IsTaxInvoice:    true,
		SupplierName:    "Acme",
		SupplierABN:     "51 824 753 556",
		IssueDate:       "2026-10-01",
		Description:     "Widgets",
		LineAmountExGST: mustDec(ex),
		GSTAmount:       mustDec(gst),
		TotalIncGST:     mustDec(total),
		AccountCode:     "400",
		TaxCode:         tax,
		BuyerName:       "Buyer",
		Currency:        "AUD",
	}
}

func TestGSTArithAustralianTenPercent(t *testing.T) {
	pass := CheckGSTArith(textbookInvoice("100.00", "10.00", "110.00", "GST"))
	if pass.Verdict != domain.VerdictPass {
		t.Fatalf("$100 + $10 = $110 must pass, got %+v", pass)
	}
	// The old check treated GST as ex-GST/11 (9.09%). That is not Australian GST.
	old := CheckGSTArith(textbookInvoice("100.00", "9.09", "109.09", "GST"))
	if old.Verdict != domain.VerdictFail {
		t.Fatal("9.09% of ex-GST must fail")
	}
	mismatch := CheckGSTArith(textbookInvoice("100.00", "10.00", "120.00", "GST"))
	if mismatch.Verdict != domain.VerdictFail {
		t.Fatal("ex-GST + GST must equal the total")
	}
	// Half-up: 10.05 / 10 = 1.005 → 1.01. Two-cent tolerance is inclusive.
	within := CheckGSTArith(textbookInvoice("100.00", "10.02", "110.02", "GST"))
	if within.Verdict != domain.VerdictPass {
		t.Fatalf("2c tolerance must pass, got %+v", within)
	}
	over := CheckGSTArith(textbookInvoice("100.00", "10.03", "110.03", "GST"))
	if over.Verdict != domain.VerdictFail {
		t.Fatal("3c GST difference must fail")
	}
	fromTotal := textbookInvoice("0", "10.00", "110.00", "GST")
	fromTotal.LineAmountExGST = decimal.Zero
	onlyTotal := CheckGSTArith(fromTotal)
	if onlyTotal.Verdict != domain.VerdictPass {
		t.Fatalf("total/11 must pass when ex-GST is absent, got %+v", onlyTotal)
	}
}

func TestGSTArithZeroRated(t *testing.T) {
	for _, tax := range []string{"FRE", "BAS Excluded"} {
		ok := CheckGSTArith(textbookInvoice("80.00", "0.00", "80.00", tax))
		if ok.Verdict != domain.VerdictPass {
			t.Fatalf("%s with zero GST must pass, got %+v", tax, ok)
		}
		charged := CheckGSTArith(textbookInvoice("80.00", "8.00", "88.00", tax))
		if charged.Verdict != domain.VerdictFail {
			t.Fatalf("%s must reject a GST charge", tax)
		}
	}
}

func TestRunAllTextbookTaxInvoice(t *testing.T) {
	inv := textbookInvoice("100.00", "10.00", "110.00", "GST")
	results := NewEngine().RunAll(baseCtx(inv))
	if AnyBlocking(results) {
		t.Fatalf("textbook invoice blocked: %+v", results)
	}
}

func TestGSTABNReportsWhenRegistrationEnded(t *testing.T) {
	end := time.Date(2024, 6, 30, 0, 0, 0, 0, time.UTC)
	inv := textbookInvoice("220.00", "22.00", "242.00", "GST")
	inv.SupplierABN = "94 003 322 122"
	inv.IssueDate = "2026-11-09"
	ctx := baseCtx(inv)
	ctx.ABN = memABN{
		"94003322122": {
			ABN: "94003322122", EntityName: "Lane Cove Catering Pty Ltd", Active: true,
			GSTRegistered: false, GSTEffectiveTo: &end,
		},
	}
	got := CheckGSTABN(ctx)
	if got.Verdict != domain.VerdictFail || !strings.Contains(got.Detail, "30 June 2024") {
		t.Fatalf("got %+v", got)
	}
}

func TestInvFieldsAllowsZeroGSTOnFree(t *testing.T) {
	inv := textbookInvoice("80.00", "0.00", "80.00", "FRE")
	r := CheckInvFields(inv)
	if r.Verdict != domain.VerdictPass {
		t.Fatalf("FRE zero GST must satisfy fields, got %+v", r)
	}
}
