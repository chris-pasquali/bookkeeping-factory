package scorecard

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/chris-pasquali/bookkeeping-factory/internal/checks"
	abnconn "github.com/chris-pasquali/bookkeeping-factory/internal/connectors/abn"
	"github.com/chris-pasquali/bookkeeping-factory/internal/connectors/xero"
	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/chris-pasquali/bookkeeping-factory/internal/extract"
	"github.com/chris-pasquali/bookkeeping-factory/internal/pipeline"
	"github.com/chris-pasquali/bookkeeping-factory/internal/store"
	"github.com/chris-pasquali/bookkeeping-factory/internal/synth"
	"github.com/chris-pasquali/bookkeeping-factory/internal/tfn"
	"github.com/shopspring/decimal"
)

// Report is the Phase 0 smoke scorecard.
// It is not the golden eval. Field accuracy reads mock sidecars, and the
// review-time figure is simulated. `make eval` is the gate that can fail.
type Report struct {
	Kind                 string             `json:"kind"`
	InvoiceCount         int                `json:"invoice_count"`
	FieldAccuracy        float64            `json:"field_accuracy"`
	FieldAccuracyByField map[string]float64 `json:"field_accuracy_by_field"`
	SeededErrorCount     int                `json:"seeded_error_count"`
	SeededErrorsCaught   int                `json:"seeded_errors_caught"`
	SeededErrorCatchRate float64            `json:"seeded_error_catch_rate"`
	MedianReviewSeconds  float64            `json:"median_review_seconds"`
	ReviewTimeSource     string             `json:"review_time_source"`
	TFNLeaks             int                `json:"tfn_leaks"`
	TFNLeakSamples       []string           `json:"tfn_leak_samples,omitempty"`
	DraftBillsStaged     int                `json:"draft_bills_staged"`
	FraudCases           int                `json:"fraud_cases"`
	FraudCaught          int                `json:"fraud_caught"`
	FraudMissed          int                `json:"fraud_missed"`
	FraudMissedIDs       []string           `json:"fraud_missed_ids,omitempty"`
	Pass                 bool               `json:"pass"`
	Notes                []string           `json:"notes"`
}

// Run executes the scorecard against a fixtures directory.
func Run(fixturesDir string) (Report, error) {
	truthPath := filepath.Join(fixturesDir, "ground-truth.json")
	b, err := os.ReadFile(truthPath)
	if err != nil {
		return Report{}, fmt.Errorf("load ground truth: %w (run make generate)", err)
	}
	var truths []domain.GroundTruth
	if err := json.Unmarshal(b, &truths); err != nil {
		return Report{}, err
	}

	mirrorPath := filepath.Join(filepath.Dir(fixturesDir), "abn-mirror", "mirror.json")
	mirror, err := abnconn.LoadMirror(mirrorPath)
	if err != nil {
		return Report{}, err
	}

	mem := store.NewMemory()
	vault := tfn.NewVault("scorecard-dev-key")
	if err := synth.InstallSupplierMaster(mem, vault); err != nil {
		return Report{}, err
	}
	fakeXero := xero.NewFake()
	ap := &pipeline.AP{
		Store:     mem,
		Extractor: extract.MockExtractor{},
		Checks:    checks.NewEngine(),
		ABN:       mirror,
		Xero:      fakeXero,
		Vault:     vault,
	}

	ctx := context.Background()
	fieldHits := map[string]int{}
	fieldTotal := map[string]int{}
	fields := []string{
		"supplier_name", "supplier_abn", "invoice_number", "issue_date",
		"description", "line_amount_ex_gst", "gst_amount", "total_inc_gst",
		"account_code", "tax_code",
	}

	seeded := 0
	caught := 0
	fraudCases := 0
	fraudCaught := 0
	var fraudMissed []string
	var reviewSecs []float64

	// Build prior index for dup checks: process in fixture order, keeping staged clean items as priors.
	eng := checks.NewEngine()

	for i, gt := range truths {
		txtPath := filepath.Join(fixturesDir, gt.FixtureID+".txt")
		raw, err := os.ReadFile(txtPath)
		if err != nil {
			return Report{}, err
		}
		caseID := "case-scorecard"
		item, err := ap.IngestDocument(ctx, gt.ClientID, caseID, extract.Document{
			ClientID: gt.ClientID,
			Path:     txtPath,
			Text:     string(raw),
			Mime:     "text/plain",
		})
		if err != nil {
			return Report{}, err
		}
		item.GroundTruth = &gt

		// Re-run checks with corpus priors for fair dup detection.
		// Fraud inputs (master, history, bank tokens) come from this client only.
		priors := priorsFromTruths(truths[:i])
		results := eng.RunAll(ap.ContextFor(item, priors, time.Now().UTC()))
		item.CheckResults = results
		if checks.AnyBlocking(results) {
			item.Status = "blocked"
		} else {
			item.Status = "pending_review"
		}
		if err := mem.UpsertItem(item); err != nil {
			return Report{}, err
		}

		// Field accuracy vs ground truth (extraction sidecar should match truth invoice fields).
		compareFields(item.Extraction, gt.ExtractedInvoice, fields, fieldHits, fieldTotal)

		if len(gt.SeededErrors) > 0 {
			seeded++
			if caughtSeeded(results, gt.SeededErrors) {
				caught++
			}
		}
		if ids := fraudSeedIDs(gt.SeededErrors); len(ids) > 0 {
			fraudCases++
			if caughtSeeded(results, ids) {
				fraudCaught++
			} else {
				fraudMissed = append(fraudMissed, gt.FixtureID+": "+strings.Join(ids, ","))
			}
		}

		// Simulated review timing: blocked items slightly slower; clean items ~4–7s.
		sec := 4.0 + float64((i*7)%40)/10.0
		if item.Status == "blocked" {
			sec += 3
		}
		_ = ap.SimulateReviewTiming(item.ID, "operator-chris", sec)
		reviewSecs = append(reviewSecs, sec)

		// Stage clean items after "approval".
		if item.Status == "pending_review" {
			_, err := ap.BatchApprove(ctx, gt.ClientID, "operator-chris", []string{item.ID}, "scorecard attestation")
			if err != nil {
				return Report{}, err
			}
		}
	}

	byField := map[string]float64{}
	totalHit, totalN := 0, 0
	for _, f := range fields {
		n := fieldTotal[f]
		h := fieldHits[f]
		totalHit += h
		totalN += n
		if n > 0 {
			byField[f] = float64(h) / float64(n)
		}
	}
	fieldAcc := 0.0
	if totalN > 0 {
		fieldAcc = float64(totalHit) / float64(totalN)
	}

	leaks := tfn.ScanForLeaks(mem.TextsForTFNScan())
	catchRate := 0.0
	if seeded > 0 {
		catchRate = float64(caught) / float64(seeded)
	}

	rep := Report{
		Kind:                 "smoke",
		InvoiceCount:         len(truths),
		FieldAccuracy:        round4(fieldAcc),
		FieldAccuracyByField: byField,
		SeededErrorCount:     seeded,
		SeededErrorsCaught:   caught,
		SeededErrorCatchRate: round4(catchRate),
		MedianReviewSeconds:  round4(median(reviewSecs)),
		ReviewTimeSource:     "simulated",
		TFNLeaks:             len(leaks),
		TFNLeakSamples:       leaks,
		DraftBillsStaged:     len(fakeXero.Bills()),
		FraudCases:           fraudCases,
		FraudCaught:          fraudCaught,
		FraudMissed:          fraudCases - fraudCaught,
		FraudMissedIDs:       fraudMissed,
		Notes: []string{
			"Smoke test only. The mock extractor reads .extract.json sidecars, so field accuracy is not an independent measure.",
			"Review time is simulated from a formula. It is not the console stopwatch and it does not gate this result.",
			"The golden eval (make eval) scores rendered invoices against a separate answer key.",
			"Xero connector: fake (set XERO_* for live)",
			"ABN Lookup: local mirror",
			"Fraud checks: deterministic, no model, bank details compared as tokens",
		},
	}
	rep.Pass = rep.SeededErrorCatchRate >= 1.0 &&
		rep.TFNLeaks == 0 &&
		rep.FieldAccuracy >= 0.99 &&
		rep.FraudMissed == 0
	return rep, nil
}

func compareFields(got, want domain.ExtractedInvoice, fields []string, hits, total map[string]int) {
	for _, f := range fields {
		total[f]++
		if fieldEqual(got, want, f) {
			hits[f]++
		}
	}
}

func fieldEqual(got, want domain.ExtractedInvoice, f string) bool {
	switch f {
	case "supplier_name":
		return strings.EqualFold(got.SupplierName, want.SupplierName)
	case "supplier_abn":
		return domain.NormaliseABN(got.SupplierABN) == domain.NormaliseABN(want.SupplierABN)
	case "invoice_number":
		return got.InvoiceNumber == want.InvoiceNumber
	case "issue_date":
		return got.IssueDate == want.IssueDate
	case "description":
		return got.Description == want.Description
	case "line_amount_ex_gst":
		return decEq(got.LineAmountExGST, want.LineAmountExGST)
	case "gst_amount":
		return decEq(got.GSTAmount, want.GSTAmount)
	case "total_inc_gst":
		return decEq(got.TotalIncGST, want.TotalIncGST)
	case "account_code":
		return got.AccountCode == want.AccountCode
	case "tax_code":
		return got.TaxCode == want.TaxCode
	}
	return false
}

func decEq(a, b decimal.Decimal) bool { return a.Equal(b) }

func caughtSeeded(results []domain.CheckResult, expect []string) bool {
	hit := map[string]bool{}
	for _, r := range results {
		if r.Verdict == domain.VerdictFail || r.Verdict == domain.VerdictWarn {
			hit[r.CheckID] = true
		}
	}
	for _, e := range expect {
		if !hit[e] {
			return false
		}
	}
	return true
}

func fraudSeedIDs(seeds []string) []string {
	var out []string
	for _, s := range seeds {
		if strings.HasPrefix(s, "CHK-FRAUD-") {
			out = append(out, s)
		}
	}
	return out
}

func priorsFromTruths(prev []domain.GroundTruth) []checks.PriorBill {
	var out []checks.PriorBill
	for _, gt := range prev {
		// Only treat clean (non-seeded) as staged priors, plus earlier dup sources.
		if len(gt.SeededErrors) > 0 && gt.SeededErrors[0] != "CHK-DUP-PAYMENT" {
			// Still include clean ones only — for dup, we need the earlier twin.
			continue
		}
		if len(gt.SeededErrors) > 0 && gt.SeededErrors[0] == "CHK-DUP-PAYMENT" {
			continue
		}
		d, err := time.Parse("2006-01-02", gt.IssueDate)
		if err != nil {
			continue
		}
		out = append(out, checks.PriorBill{
			SupplierABN:   gt.SupplierABN,
			InvoiceNumber: gt.InvoiceNumber,
			Amount:        gt.TotalIncGST,
			IssueDate:     d,
		})
	}
	// Also include any previous items that share identity — for dup seeds the source was clean.
	return out
}

func median(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	cp := append([]float64{}, xs...)
	sort.Float64s(cp)
	mid := len(cp) / 2
	if len(cp)%2 == 0 {
		return (cp[mid-1] + cp[mid]) / 2
	}
	return cp[mid]
}

func round4(f float64) float64 {
	return math.Round(f*10000) / 10000
}

// FormatHuman renders a concise scorecard for CLI / PR description.
func FormatHuman(r Report) string {
	status := "FAIL"
	if r.Pass {
		status = "PASS"
	}
	return fmt.Sprintf(`Phase 0 smoke scorecard (not the golden eval): %s
  invoices:              %d
  field accuracy:        %.2f%%
  seeded errors:         %d / %d caught (%.0f%%)
  median review seconds: %.2f (simulated, not a gate)
  TFN leaks:             %d
  draft bills staged:    %d
  fraud cases:           %d / %d caught (%d missed)
`, status, r.InvoiceCount, r.FieldAccuracy*100, r.SeededErrorsCaught, r.SeededErrorCount,
		r.SeededErrorCatchRate*100, r.MedianReviewSeconds, r.TFNLeaks, r.DraftBillsStaged,
		r.FraudCaught, r.FraudCases, r.FraudMissed)
}
