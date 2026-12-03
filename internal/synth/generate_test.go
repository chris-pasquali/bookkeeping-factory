package synth

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/shopspring/decimal"
)

func TestGeneratedGSTIsTenPercentAndCleanABNsAreRegistered(t *testing.T) {
	out := filepath.Join(t.TempDir(), "invoices")
	if err := Generate(Options{Count: 100, Seed: 42, OutDir: out}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(out, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Deregistered string `json:"deregistered_abn"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Deregistered == "" {
		t.Fatal("expected a deregistered ABN in the manifest")
	}
	gb, err := os.ReadFile(filepath.Join(out, "ground-truth.json"))
	if err != nil {
		t.Fatal(err)
	}
	var truths []domain.GroundTruth
	if err := json.Unmarshal(gb, &truths); err != nil {
		t.Fatal(err)
	}
	if len(truths) != 100 {
		t.Fatalf("count %d", len(truths))
	}
	for _, gt := range truths {
		seededABN := len(gt.SeededErrors) > 0 && gt.SeededErrors[0] == "CHK-GST-ABN"
		seededGST := len(gt.SeededErrors) > 0 && gt.SeededErrors[0] == "CHK-GST-ARITH"
		abn := domain.NormaliseABN(gt.SupplierABN)
		if !seededABN && abn == manifest.Deregistered {
			t.Fatalf("%s uses deregistered ABN %s without CHK-GST-ABN", gt.FixtureID, abn)
		}
		if seededABN && abn != manifest.Deregistered {
			t.Fatalf("%s seeded as CHK-GST-ABN but ABN is %s", gt.FixtureID, abn)
		}
		if len(gt.SeededErrors) > 0 && gt.SeededErrors[0] == "CHK-DUP-PAYMENT" {
			var source *domain.GroundTruth
			for i := range truths {
				prev := &truths[i]
				if prev.FixtureID == gt.FixtureID {
					break
				}
				if prev.InvoiceNumber == gt.InvoiceNumber && len(prev.SeededErrors) == 0 {
					source = prev
				}
			}
			if source == nil || source.ClientID != gt.ClientID {
				t.Fatalf("%s duplicate is not on the source client's books", gt.FixtureID)
			}
		}
		if seededGST {
			continue
		}
		want := gt.LineAmountExGST.Div(decimal.NewFromInt(10)).Round(2)
		if !gt.GSTAmount.Equal(want) {
			t.Fatalf("%s GST %s, want ex/10 = %s", gt.FixtureID, gt.GSTAmount, want)
		}
		if !gt.TotalIncGST.Equal(gt.LineAmountExGST.Add(want)) {
			t.Fatalf("%s total %s does not foot", gt.FixtureID, gt.TotalIncGST)
		}
	}
}
