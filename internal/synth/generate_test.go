package synth

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chris-pasquali/bookkeeping-factory/internal/checks"
	abnconn "github.com/chris-pasquali/bookkeeping-factory/internal/connectors/abn"
	"github.com/chris-pasquali/bookkeeping-factory/internal/connectors/xero"
	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/chris-pasquali/bookkeeping-factory/internal/extract"
	"github.com/chris-pasquali/bookkeeping-factory/internal/pipeline"
	"github.com/chris-pasquali/bookkeeping-factory/internal/store"
	"github.com/chris-pasquali/bookkeeping-factory/internal/tfn"
	"github.com/shopspring/decimal"
)

func TestDemoCorpusIsARealisticFirm(t *testing.T) {
	root := t.TempDir()
	out := filepath.Join(root, "invoices")
	n, err := Generate(Options{Count: 100, Seed: 42, OutDir: out})
	if err != nil {
		t.Fatal(err)
	}
	if n != 26 {
		t.Fatalf("demo corpus has %d invoices, want 26", n)
	}

	var manifest struct {
		Deregistered string `json:"deregistered_abn"`
		Clients      []struct {
			ID   string `json:"ID"`
			Name string `json:"Name"`
			ABN  string `json:"ABN"`
		} `json:"clients"`
		Scenarios []struct {
			FixtureID     string   `json:"fixture_id"`
			InvoiceNumber string   `json:"invoice_number"`
			Scenario      string   `json:"scenario"`
			SeededErrors  []string `json:"seeded_errors"`
		} `json:"scenarios"`
	}
	raw, err := os.ReadFile(filepath.Join(out, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	if len(manifest.Clients) != 3 {
		t.Fatalf("clients %+v", manifest.Clients)
	}
	clientName := map[string]string{}
	clientABN := map[string]string{}
	for _, c := range manifest.Clients {
		clientName[c.ID] = c.Name
		clientABN[domain.NormaliseABN(c.ABN)] = c.Name
		if !domain.ValidABN(c.ABN) || strings.HasPrefix(domain.NormaliseABN(c.ABN), "0") {
			t.Fatalf("client ABN %s", c.ABN)
		}
	}

	gb, err := os.ReadFile(filepath.Join(out, "ground-truth.json"))
	if err != nil {
		t.Fatal(err)
	}
	var truths []domain.GroundTruth
	if err := json.Unmarshal(gb, &truths); err != nil {
		t.Fatal(err)
	}
	if len(truths) != n {
		t.Fatalf("ground truth %d", len(truths))
	}

	seenChecks := map[string]bool{}
	scenarios := map[string]string{}
	for _, row := range manifest.Scenarios {
		scenarios[row.FixtureID] = row.Scenario
		for _, id := range row.SeededErrors {
			seenChecks[id] = true
		}
	}
	for _, id := range []string{
		"CHK-INV-FIELDS", "CHK-INV-1000", "CHK-GST-ARITH", "CHK-GST-ABN", "CHK-DUP-PAYMENT", "CHK-ACCT-VALID",
		"CHK-FRAUD-BANK", "CHK-FRAUD-LOOKALIKE", "CHK-FRAUD-ABNNAME", "CHK-FRAUD-ABNSTATUS",
		"CHK-FRAUD-NEARDUP", "CHK-FRAUD-SPLIT", "CHK-FRAUD-REMIT", "CHK-FRAUD-AMOUNT", "CHK-FRAUD-ROUND", "CHK-FRAUD-DATE",
	} {
		if !seenChecks[id] {
			t.Fatalf("corpus has no %s example", id)
		}
	}

	mirror, err := abnconn.LoadMirror(filepath.Join(root, "abn-mirror", "mirror.json"))
	if err != nil {
		t.Fatal(err)
	}
	mem := store.NewMemory()
	vault := tfn.NewVault("demo-corpus-test")
	if err := InstallSupplierMaster(mem, vault); err != nil {
		t.Fatal(err)
	}
	for _, s := range mem.ListSuppliers(clientRedgum) {
		if strings.Contains(s.Name, "Northside") {
			t.Fatalf("Redgum supplier list includes Harbour supplier %s", s.Name)
		}
		if s.BSBToken != "" && !strings.HasPrefix(s.BSBToken, "bsb:") {
			t.Fatalf("supplier master stored a raw BSB: %s", s.BSBToken)
		}
	}
	if len(mem.ListSuppliers("")) != 0 || len(mem.ListSupplierPayments("")) != 0 {
		t.Fatal("empty client id must not list another client's suppliers")
	}
	ap := &pipeline.AP{
		Store:     mem,
		Extractor: extract.MockExtractor{},
		Checks:    checks.NewEngine(),
		ABN:       mirror,
		Xero:      xero.NewFake(),
		Vault:     vault,
	}

	var original *domain.GroundTruth
	for _, gt := range truths {
		if clientName[gt.ClientID] == "" {
			t.Fatalf("%s client %s is not in the demo firm", gt.FixtureID, gt.ClientID)
		}
		abn := domain.NormaliseABN(gt.SupplierABN)
		if abn != "" && !domain.ValidABN(gt.SupplierABN) {
			t.Fatalf("%s supplier ABN %s", gt.FixtureID, gt.SupplierABN)
		}
		if clientABN[abn] != "" {
			t.Fatalf("%s supplier ABN %s is also client %s", gt.FixtureID, abn, clientABN[abn])
		}
		seededABN := hasSeed(gt, "CHK-GST-ABN")
		if seededABN && abn != manifest.Deregistered {
			t.Fatalf("%s seeded ABN failure but ABN is %s", gt.FixtureID, abn)
		}
		if !seededABN && abn == manifest.Deregistered {
			t.Fatalf("%s uses the ended-GST supplier", gt.FixtureID)
		}
		if hasSeed(gt, "CHK-DUP-PAYMENT") {
			if original == nil || original.ClientID != gt.ClientID || original.InvoiceNumber != gt.InvoiceNumber {
				t.Fatalf("%s is not a copy of an earlier invoice on the same client", gt.FixtureID)
			}
		}
		if gt.InvoiceNumber == "BC-4402" && !hasSeed(gt, "CHK-DUP-PAYMENT") {
			cp := gt
			original = &cp
		}
		zeroRated := gt.TaxCode == "FRE" || gt.TaxCode == "BAS Excluded"
		if zeroRated {
			if !gt.GSTAmount.IsZero() || !gt.TotalIncGST.Equal(gt.LineAmountExGST) {
				t.Fatalf("%s zero-rated amounts gst %s total %s", gt.FixtureID, gt.GSTAmount, gt.TotalIncGST)
			}
		} else if !hasSeed(gt, "CHK-GST-ARITH") {
			want := gt.LineAmountExGST.Div(decimal.NewFromInt(10)).Round(2)
			if !gt.GSTAmount.Equal(want) || !gt.TotalIncGST.Equal(gt.LineAmountExGST.Add(want)) {
				t.Fatalf("%s GST %s total %s, want %s", gt.FixtureID, gt.GSTAmount, gt.TotalIncGST, want)
			}
		}
		if hasSeed(gt, "CHK-INV-1000") {
			if gt.BuyerName != "" || domain.ValidABN(gt.BuyerABN) {
				t.Fatalf("%s should be missing buyer identity", gt.FixtureID)
			}
		} else if gt.BuyerName != clientName[gt.ClientID] || domain.NormaliseABN(gt.BuyerABN) != domain.NormaliseABN(clientABNKey(manifest.Clients, gt.ClientID)) {
			t.Fatalf("%s buyer %q / %s, client is %s", gt.FixtureID, gt.BuyerName, gt.BuyerABN, clientName[gt.ClientID])
		}

		txt := filepath.Join(out, gt.FixtureID+".txt")
		body, err := os.ReadFile(txt)
		if err != nil {
			t.Fatal(err)
		}
		if scenarios[gt.FixtureID] == "extraction-gst" {
			if !strings.Contains(string(body), "GST: 15.00") || !strings.Contains(string(body), "Total: 165.00") {
				t.Fatalf("document should show the correct GST, got:\n%s", body)
			}
			if gt.GSTAmount.StringFixed(2) != "18.00" {
				t.Fatalf("extraction GST %s", gt.GSTAmount)
			}
		}

		item, err := ap.IngestDocument(context.Background(), gt.ClientID, "case-demo", extract.Document{
			ClientID: gt.ClientID,
			Path:     txt,
			Text:     string(body),
		})
		if err != nil {
			t.Fatalf("%s ingest: %v", gt.FixtureID, err)
		}
		if len(gt.SeededErrors) == 0 {
			if item.Status != "pending_review" {
				t.Fatalf("%s (%s) status %s, checks %+v", gt.FixtureID, gt.InvoiceNumber, item.Status, item.CheckResults)
			}
			for _, c := range item.CheckResults {
				if strings.HasPrefix(c.CheckID, "CHK-FRAUD-") && c.Verdict != domain.VerdictPass {
					t.Fatalf("%s clean bill tripped %s: %s", gt.FixtureID, c.CheckID, c.Detail)
				}
			}
			continue
		}
		if item.Status != "blocked" {
			t.Fatalf("%s should be blocked, status %s checks %+v", gt.FixtureID, item.Status, item.CheckResults)
		}
		hit := map[string]bool{}
		for _, c := range item.CheckResults {
			if c.Verdict == domain.VerdictFail || c.Verdict == domain.VerdictWarn {
				hit[c.CheckID] = true
			}
			if strings.Contains(c.Detail, "032-099") || strings.Contains(c.Detail, "99887766") || strings.Contains(c.Detail, "062-182") {
				t.Fatalf("%s check evidence contains a raw bank number: %s", gt.FixtureID, c.Detail)
			}
		}
		for _, want := range gt.SeededErrors {
			if !hit[want] {
				t.Fatalf("%s expected %s to fire, got %+v", gt.FixtureID, want, item.CheckResults)
			}
		}
		if gt.FixtureID == "inv-021" {
			if strings.Contains(item.SourceText, "032-099") || strings.Contains(item.SourceText, "99887766") {
				t.Fatalf("raw bank details survived tokenising:\n%s", item.SourceText)
			}
			if !strings.Contains(item.SourceText, "bsb:") || !strings.Contains(item.SourceText, "acct:") {
				t.Fatalf("tokenised bank details missing:\n%s", item.SourceText)
			}
		}
		if hasSeed(gt, "CHK-GST-ABN") && !hit["CHK-FRAUD-ABNSTATUS"] {
			t.Fatalf("%s should also raise CHK-FRAUD-ABNSTATUS, got %+v", gt.FixtureID, item.CheckResults)
		}
		if hasSeed(gt, "CHK-GST-ABN") {
			var detail string
			for _, c := range item.CheckResults {
				if c.CheckID == "CHK-GST-ABN" {
					detail = c.Detail
				}
			}
			if !strings.Contains(detail, "30 June 2024") {
				t.Fatalf("ended registration detail %q", detail)
			}
		}
	}
}

func hasSeed(gt domain.GroundTruth, id string) bool {
	for _, s := range gt.SeededErrors {
		if s == id {
			return true
		}
	}
	return false
}

func clientABNKey(clients []struct {
	ID   string `json:"ID"`
	Name string `json:"Name"`
	ABN  string `json:"ABN"`
}, id string) string {
	for _, c := range clients {
		if c.ID == id {
			return c.ABN
		}
	}
	return ""
}
