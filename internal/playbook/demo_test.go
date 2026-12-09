package playbook

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chris-pasquali/bookkeeping-factory/internal/checks"
	abnconn "github.com/chris-pasquali/bookkeeping-factory/internal/connectors/abn"
	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/chris-pasquali/bookkeeping-factory/internal/synth"
	"github.com/shopspring/decimal"
)

func TestDemoCorpusCoversRuleOuts(t *testing.T) {
	root := t.TempDir()
	out := filepath.Join(root, "invoices")
	if _, err := synth.Generate(synth.Options{OutDir: out}); err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Clients []struct {
			ID   string `json:"ID"`
			Name string `json:"Name"`
		} `json:"clients"`
		Scenarios []struct {
			FixtureID string `json:"fixture_id"`
			Scenario  string `json:"scenario"`
		} `json:"scenarios"`
	}
	raw, err := os.ReadFile(filepath.Join(out, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	var truths []domain.GroundTruth
	gb, err := os.ReadFile(filepath.Join(out, "ground-truth.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(gb, &truths); err != nil {
		t.Fatal(err)
	}
	mirror, err := abnconn.LoadMirror(filepath.Join(root, "abn-mirror", "mirror.json"))
	if err != nil {
		t.Fatal(err)
	}
	scenario := map[string]string{}
	for _, row := range manifest.Scenarios {
		scenario[row.FixtureID] = row.Scenario
	}
	redgum := ""
	for _, client := range manifest.Clients {
		if strings.Contains(client.Name, "Redgum") {
			redgum = client.ID
		}
	}
	if redgum == "" {
		t.Fatal("redgum missing from the demo firm")
	}

	asOf := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	priors := map[string][]checks.PriorBill{}
	var items []domain.Item
	for _, gt := range truths {
		ctx := checks.Context{
			Invoice: gt.ExtractedInvoice, ClientID: gt.ClientID, ABN: mirror,
			PriorBills: priors[gt.ClientID], Now: asOf,
		}
		item := domain.Item{
			ID: gt.FixtureID, ClientID: gt.ClientID, Extraction: gt.ExtractedInvoice,
			CheckResults: []domain.CheckResult{
				checks.CheckInvFields(gt.ExtractedInvoice),
				checks.CheckInv1000(gt.ExtractedInvoice),
				checks.CheckGSTArith(gt.ExtractedInvoice),
				checks.CheckGSTABN(ctx),
				checks.CheckDupPayment(ctx),
			},
		}
		items = append(items, item)
		day, _ := time.Parse("2006-01-02", gt.IssueDate)
		amount := gt.TotalIncGST
		if amount.IsZero() {
			amount = gt.LineAmountExGST.Add(gt.GSTAmount)
		}
		priors[gt.ClientID] = append(priors[gt.ClientID], checks.PriorBill{
			SupplierABN: gt.SupplierABN, SupplierName: gt.SupplierName,
			InvoiceNumber: gt.InvoiceNumber, Amount: amount, IssueDate: day,
		})
	}

	cat, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	itemBook, ok := cat.Effective("gst-item-ruleout", asOf)
	if !ok {
		t.Fatal("item playbook")
	}
	periodBook, ok := cat.Effective("bas-period-ruleout", asOf)
	if !ok {
		t.Fatal("period playbook")
	}
	q2, err := ParsePeriod("2026-27-Q2")
	if err != nil {
		t.Fatal(err)
	}

	byScenario := map[string]domain.Item{}
	var redgumItems []domain.Item
	for _, item := range items {
		byScenario[scenario[item.ID]] = item
		if item.ClientID == redgum {
			redgumItems = append(redgumItems, item)
		}
	}

	assertStep := func(item domain.Item, step, want string, detailHas string) {
		t.Helper()
		views, err := Evaluate(itemBook, Input{Item: &item, Period: q2})
		if err != nil {
			t.Fatal(err)
		}
		got := findStep(t, views, step)
		if got.Outcome != want {
			t.Fatalf("%s %s outcome %s (%s), want %s", item.Extraction.InvoiceNumber, step, got.Outcome, got.Detail, want)
		}
		if detailHas != "" && !strings.Contains(got.Detail, detailHas) {
			t.Fatalf("%s %s detail %s", item.Extraction.InvoiceNumber, step, got.Detail)
		}
	}

	stationery := byScenario["clean"]
	// The first clean bill is not uniquely the stationery bill. Find HS-2204.
	for _, item := range items {
		if item.Extraction.InvoiceNumber == "HS-2204" {
			stationery = item
		}
	}
	assertStep(stationery, "gst-free", OutcomeRuledOut, "GST")
	assertStep(stationery, "input-taxed", OutcomeRuledOut, "Input-taxed")
	assertStep(stationery, "bas-excluded", OutcomeRuledOut, "")
	assertStep(stationery, "tax-invoice-82-50", OutcomePresent, "70.95")
	assertStep(stationery, "tax-invoice-under-1000", OutcomeRuledOut, "")
	assertStep(stationery, "tax-invoice-1000", OutcomeRuledOut, "")
	assertStep(stationery, "supplier-registration", OutcomeRuledOut, "")
	assertStep(stationery, "gst-arithmetic", OutcomeRuledOut, "")
	assertStep(stationery, "duplicate", OutcomeRuledOut, "")
	assertStep(stationery, "prior-period", OutcomeRuledOut, "")

	assertStep(byScenario["gst-free-food"], "gst-free", OutcomePresent, "GST-free")
	assertStep(byScenario["gst-free-food"], "input-taxed", OutcomeRuledOut, "")
	assertStep(byScenario["bas-excluded"], "bas-excluded", OutcomePresent, "BAS Excluded")
	assertStep(byScenario["not-tax-invoice"], "tax-invoice-under-1000", OutcomePresent, checks.CHKInvFields)
	assertStep(byScenario["buyer-missing-1000"], "tax-invoice-1000", OutcomePresent, checks.CHKInv1000)
	assertStep(byScenario["gst-registration-ended"], "supplier-registration", OutcomePresent, "registration")
	assertStep(byScenario["gst-wrong-rate"], "gst-arithmetic", OutcomePresent, checks.CHKGSTArith)
	assertStep(byScenario["duplicate-copy"], "duplicate", OutcomePresent, checks.CHKDupPayment)

	rent := inputTaxedFixture(t)
	assertStep(rent, "input-taxed", OutcomePresent, "Input-taxed")
	assertStep(rent, "gst-free", OutcomeRuledOut, "")

	views, err := Evaluate(periodBook, Input{Items: redgumItems, Period: q2})
	if err != nil {
		t.Fatal(err)
	}
	mix := findStep(t, views, "supply-mix")
	if mix.Outcome != OutcomePresent || !strings.Contains(mix.Detail, "YF-331") {
		t.Fatalf("mix %+v", mix)
	}
	if strings.TrimSpace(mix.Evidence["input_taxed"].(string)) != "" {
		t.Fatalf("input-taxed in the November period: %v", mix.Evidence["input_taxed"])
	}
	bas := findStep(t, views, "bas-excluded")
	if bas.Outcome != OutcomePresent || !strings.Contains(bas.Detail, "QS-19") {
		t.Fatalf("bas %+v", bas)
	}
	low := findStep(t, views, "tax-invoice-82-50")
	if low.Outcome != OutcomePresent || !strings.Contains(low.Detail, "MF-12") {
		t.Fatalf("low value %+v", low)
	}
	buyer := findStep(t, views, "tax-invoice-1000")
	if buyer.Outcome != OutcomePresent || !strings.Contains(buyer.Detail, "CK-4410") {
		t.Fatalf("buyer %+v", buyer)
	}
	arith := findStep(t, views, "gst-arithmetic")
	if arith.Outcome != OutcomePresent || !strings.Contains(arith.Detail, "DL-778") {
		t.Fatalf("arith %+v", arith)
	}
	sub := findStep(t, views, "working-paper-subtotal")
	if sub.Outcome != OutcomePresent || !strings.Contains(sub.Detail, "Not lodged") || !strings.Contains(sub.Detail, "not label 1A") {
		t.Fatalf("subtotal %s", sub.Detail)
	}
	held, _ := sub.Evidence["held_back"].(string)
	if !strings.Contains(held, "DL-778") || !strings.Contains(held, "CK-4410") {
		t.Fatalf("held back %s", held)
	}
}

func inputTaxedFixture(t *testing.T) domain.Item {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "fixtures", "playbooks", "input-taxed-rent.json"))
	if err != nil {
		t.Fatal(err)
	}
	var inv domain.ExtractedInvoice
	if err := json.Unmarshal(raw, &inv); err != nil {
		t.Fatal(err)
	}
	if inv.GSTAmount.IsZero() == false && inv.TaxCode != "INPUTTAXED" {
		t.Fatal(inv)
	}
	if !inv.GSTAmount.Equal(decimal.Zero) {
		t.Fatal(inv.GSTAmount)
	}
	return domain.Item{
		ID: "input-taxed-rent", ClientID: "01JBKFAC000000000000000101", Extraction: inv,
		CheckResults: []domain.CheckResult{
			{CheckID: checks.CHKInvFields, Verdict: domain.VerdictPass},
			{CheckID: checks.CHKInv1000, Verdict: domain.VerdictPass},
			{CheckID: checks.CHKGSTArith, Verdict: domain.VerdictFail, Detail: "engine does not treat INPUTTAXED as zero-rated"},
			{CheckID: checks.CHKGSTABN, Verdict: domain.VerdictPass},
			{CheckID: checks.CHKDupPayment, Verdict: domain.VerdictPass},
		},
	}
}

func findStep(t *testing.T, steps []StepView, id string) StepView {
	t.Helper()
	for _, step := range steps {
		if step.ID == id {
			return step
		}
	}
	t.Fatalf("missing step %s", id)
	return StepView{}
}
