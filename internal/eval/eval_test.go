package eval

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/chris-pasquali/bookkeeping-factory/internal/tfn"
	"github.com/shopspring/decimal"
)

func goldenDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join("..", "..", "fixtures", "golden", "v1")
	if _, err := os.Stat(filepath.Join(dir, "manifest.json")); err != nil {
		t.Fatalf("golden set: %v", err)
	}
	return dir
}

func TestParseReadsPaperNotSidecar(t *testing.T) {
	dir := goldenDir(t)
	text := mustRead(t, filepath.Join(dir, "documents", "g-clean.txt"))
	got := ParseInvoice(text)
	if got.SupplierName != "Northside Plumbing & Gas Pty Ltd" {
		t.Fatalf("supplier %q", got.SupplierName)
	}
	if got.InvoiceNumber != "NS-1842" || got.IssueDate != "2026-11-12" {
		t.Fatalf("identity %s %s", got.InvoiceNumber, got.IssueDate)
	}
	if !got.LineAmountExGST.Equal(mustDec("480.00")) || !got.GSTAmount.Equal(mustDec("48.00")) || !got.TotalIncGST.Equal(mustDec("528.00")) {
		t.Fatalf("amounts %s %s %s", got.LineAmountExGST, got.GSTAmount, got.TotalIncGST)
	}
	if !got.IsTaxInvoice || got.Currency != "AUD" {
		t.Fatalf("heading tax=%v currency=%s", got.IsTaxInvoice, got.Currency)
	}

	fx := ParseInvoice(mustRead(t, filepath.Join(dir, "documents", "g-fx.txt")))
	if fx.Currency != "USD" || !fx.TotalIncGST.Equal(mustDec("1175.40")) {
		t.Fatalf("fx currency %s total %s", fx.Currency, fx.TotalIncGST)
	}
	if fx.TotalIncGST.Equal(mustDec("1890.00")) {
		t.Fatal("fx used the approximate AUD figure")
	}

	mp := ParseInvoice(mustRead(t, filepath.Join(dir, "documents", "g-multipage.txt")))
	if !mp.TotalIncGST.Equal(mustDec("99.00")) || !strings.Contains(mp.Description, "Extra storage") {
		t.Fatalf("multipage lost page 2: total %s desc %q", mp.TotalIncGST, mp.Description)
	}

	free := ParseInvoice(mustRead(t, filepath.Join(dir, "documents", "g-gst-free.txt")))
	if !free.GSTAmount.IsZero() || !free.LineAmountExGST.Equal(mustDec("86.40")) {
		t.Fatalf("gst-free amounts %s %s", free.LineAmountExGST, free.GSTAmount)
	}

	quote := ParseInvoice(mustRead(t, filepath.Join(dir, "documents", "g-not-tax-invoice.txt")))
	if quote.IsTaxInvoice || quote.SupplierABN != "" {
		t.Fatalf("quotation tax=%v abn=%q", quote.IsTaxInvoice, quote.SupplierABN)
	}
	if quote.SupplierName != "Kingsford Print Pty Ltd" {
		t.Fatalf("quotation supplier %q", quote.SupplierName)
	}

	big := ParseInvoice(mustRead(t, filepath.Join(dir, "documents", "g-over-1000.txt")))
	if big.Description != "Staff Christmas lunch, 18 November" || !big.TotalIncGST.Equal(mustDec("2640.00")) {
		t.Fatalf("over-1000 desc %q total %s", big.Description, big.TotalIncGST)
	}
	bank := ParseInvoice(mustRead(t, filepath.Join(dir, "documents", "g-fraud-bank.txt")))
	if bank.Description != "Emergency make-safe, after-hours callout" || !bank.TotalIncGST.Equal(mustDec("2200.00")) {
		t.Fatalf("bank desc %q total %s", bank.Description, bank.TotalIncGST)
	}
}

func TestPoorScanIsActuallyHard(t *testing.T) {
	dir := goldenDir(t)
	text := mustRead(t, filepath.Join(dir, "documents", "g-poor-scan.txt"))
	if strings.Contains(text, "Northside Plumbing") {
		t.Fatal("poor-scan text contains the truth spelling")
	}
	got := ParseInvoice(text)
	truth := mustTruth(t, filepath.Join(dir, "truth", "g-poor-scan.json"))
	hits := 0
	for _, f := range ScoredFields {
		if fieldEqual(got, truth.Fields, f) {
			hits++
		}
	}
	if hits >= len(ScoredFields)-2 {
		t.Fatalf("poor scan matched %d of %d fields; it is not a hard case", hits, len(ScoredFields))
	}
}

func TestGoldenEvalPassesAndCanFail(t *testing.T) {
	dir := goldenDir(t)
	rep, err := Run(Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Pass {
		t.Fatalf("golden eval failed\n%s", FormatHuman(rep))
	}
	if rep.Kind != "golden" {
		t.Fatalf("kind %s", rep.Kind)
	}
	if rep.ReviewTimeSource != "not_measured" || rep.MedianReviewSeconds != nil {
		t.Fatal("review time should be unmeasured unless a console file is passed")
	}
	if rep.LLM == nil || rep.LLM.Status != "skipped" {
		t.Fatalf("llm %+v", rep.LLM)
	}
	if rep.CheckAccuracy < 1 || rep.FraudFlagAccuracy < 1 {
		t.Fatalf("checks %.2f fraud %.2f", rep.CheckAccuracy, rep.FraudFlagAccuracy)
	}
	for _, tag := range []string{"gst-free", "multi-page", "poor-scan", "foreign-currency"} {
		if !hasHard(rep, tag) {
			t.Fatalf("missing hard tag %s", tag)
		}
	}

	set, man, err := loadSet(dir)
	if err != nil {
		t.Fatal(err)
	}
	set[0].Truth.Checks["CHK-GST-ARITH"] = "fail"
	flipped, err := scoreLoaded(set, man, DocumentParser{})
	if err != nil {
		t.Fatal(err)
	}
	if flipped.Pass {
		t.Fatal("flipping a check label did not fail the eval")
	}

	blank, err := scoreLoaded(set, man, blankExtractor{})
	if err != nil {
		t.Fatal(err)
	}
	if blank.Pass || blank.FieldAccuracy > 0.2 {
		t.Fatalf("blank extractor passed with field accuracy %.2f", blank.FieldAccuracy)
	}
}

func TestReviewTimingsAreConsoleMeasurements(t *testing.T) {
	dir := goldenDir(t)
	path := filepath.Join(t.TempDir(), "timings.json")
	if err := os.WriteFile(path, []byte(`[{"id":"g-clean","seconds":4},{"id":"g-paper","seconds":8}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	rep, err := Run(Options{Dir: dir, Timings: path})
	if err != nil {
		t.Fatal(err)
	}
	if rep.ReviewTimeSource != "console" || rep.MedianReviewSeconds == nil || *rep.MedianReviewSeconds != 6 {
		t.Fatalf("timings %+v %v", rep.ReviewTimeSource, rep.MedianReviewSeconds)
	}
}

func TestModelInputStripsBankDetails(t *testing.T) {
	dir := goldenDir(t)
	raw := mustRead(t, filepath.Join(dir, "documents", "g-fraud-bank.txt"))
	if !strings.Contains(raw, "22222223") || !strings.Contains(raw, "999-999") {
		t.Fatal("fixture lost the synthetic bank details")
	}
	safe, err := ModelInput(raw, tfn.NewVault("golden-eval-test"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(safe, "22222223") || strings.Contains(safe, "999-999") || strings.Contains(safe, "11111111") {
		t.Fatalf("raw bank details reached model input: %s", safe)
	}
	if tfn.ContainsTFN(safe) || tfn.PlaintextBank(safe) {
		t.Fatal("model input still has a TFN or a bank number")
	}
	if !strings.Contains(safe, "new bank details") {
		t.Fatal("tokenising removed the payment-instruction phrase")
	}
	docs, err := os.ReadDir(filepath.Join(dir, "documents"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range docs {
		if !strings.HasSuffix(e.Name(), ".txt") {
			continue
		}
		text := mustRead(t, filepath.Join(dir, "documents", e.Name()))
		if tfn.ContainsTFN(text) {
			t.Fatalf("%s contains a TFN", e.Name())
		}
		if e.Name() != "g-fraud-bank.txt" && tfn.PlaintextBank(text) {
			t.Fatalf("%s contains bank details", e.Name())
		}
	}
	for _, name := range []string{"g-clean.txt", "g-poor-scan.txt", "g-fx.txt"} {
		text := mustRead(t, filepath.Join(dir, "documents", name))
		if strings.Contains(text, `"fraud_flags"`) || strings.Contains(text, "line_amount_ex_gst") {
			t.Fatalf("%s contains answer-key JSON", name)
		}
	}
}

func TestLLMFromEnvSkipsWithoutKeys(t *testing.T) {
	keys := []string{"AU_CLOUD_LLM_API_KEY", "AU_CLOUD_LLM_BASE_URL", "LOCAL_LLM_API_KEY", "LOCAL_LLM_BASE_URL"}
	old := map[string]string{}
	for _, k := range keys {
		old[k] = os.Getenv(k)
		os.Unsetenv(k)
	}
	t.Cleanup(func() {
		for k, v := range old {
			if v != "" {
				os.Setenv(k, v)
			}
		}
	})
	if _, _, ok := LLMFromEnv(); ok {
		t.Fatal("LLM extractor configured with no keys")
	}
}

func TestManifestCannotLowerTheFloor(t *testing.T) {
	setDir := goldenDir(t)
	_, man, err := loadSet(setDir)
	if err != nil {
		t.Fatal(err)
	}
	man.Thresholds.FieldAccuracy = 0.5
	if err := validateManifest(man); err == nil {
		t.Fatal("manifest field threshold 0.50 was accepted")
	}
	man.Thresholds.FieldAccuracy = FloorFieldAccuracy
	man.Thresholds.CheckAccuracy = 0.99
	if err := validateManifest(man); err == nil {
		t.Fatal("manifest check threshold below 1 was accepted")
	}
}

func TestRenderingsAreTheDocumentText(t *testing.T) {
	dir := goldenDir(t)
	text := mustRead(t, filepath.Join(dir, "documents", "g-clean.txt"))
	pdf := mustRead(t, filepath.Join(dir, "documents", "g-clean.pdf"))
	if !strings.HasPrefix(pdf, "%PDF") || !strings.Contains(pdf, "Northside Plumbing") {
		t.Fatal("clean PDF is not a rendering of the invoice text")
	}
	if strings.Contains(pdf, "fraud_flags") || strings.Contains(pdf, "line_amount_ex_gst") {
		t.Fatal("clean PDF contains the answer key")
	}
	committed := mustRead(t, filepath.Join(dir, "documents", "g-clean.png"))
	if len(committed) < 8 || committed[:8] != "\x89PNG\r\n\x1a\n" {
		t.Fatal("clean PNG is not a PNG")
	}
	if string(RenderPDF(text)) != pdf {
		t.Fatal("committed PDF does not match a fresh render of the text")
	}
	if string(RenderPNG(text, 1, false)) != committed {
		t.Fatal("committed PNG does not match a fresh render of the text")
	}

	poorText := mustRead(t, filepath.Join(dir, "documents", "g-poor-scan.txt"))
	poorPDF := mustRead(t, filepath.Join(dir, "documents", "g-poor-scan.pdf"))
	if strings.Contains(poorPDF, "Northside Plumbing") {
		t.Fatal("poor-scan PDF contains the truth spelling")
	}
	if !strings.Contains(poorPDF, "N0rthside") {
		t.Fatal("poor-scan PDF is not a rendering of the OCR text")
	}
	poorPNG := mustRead(t, filepath.Join(dir, "documents", "g-poor-scan.png"))
	if string(poorPNG) != string(RenderPNG(poorText, 1, true)) {
		t.Fatal("poor-scan PNG is not the degraded render")
	}

	mp := mustRead(t, filepath.Join(dir, "documents", "g-multipage.txt"))
	mpPDF := mustRead(t, filepath.Join(dir, "documents", "g-multipage.pdf"))
	if !strings.Contains(mpPDF, "Extra storage") || !strings.Contains(mpPDF, "Page 2 of 2") {
		t.Fatal("multipage PDF dropped page 2")
	}
	if _, err := os.Stat(filepath.Join(dir, "documents", "g-multipage-p2.png")); err != nil {
		t.Fatal(err)
	}
	if string(mpPDF) != string(RenderPDF(mp)) {
		t.Fatal("multipage PDF drifted from the text")
	}
}

type blankExtractor struct{}

func (blankExtractor) ExtractText(string) (domain.ExtractedInvoice, error) {
	return domain.ExtractedInvoice{}, nil
}

func hasHard(rep Report, tag string) bool {
	for _, h := range rep.HardCases {
		if h.Tag == tag && h.Cases > 0 {
			return true
		}
	}
	return false
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func mustTruth(t *testing.T, path string) Truth {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var truth Truth
	if err := json.Unmarshal(b, &truth); err != nil {
		t.Fatal(err)
	}
	return truth
}

func mustDec(s string) decimal.Decimal {
	d, err := decimal.NewFromString(s)
	if err != nil {
		panic(err)
	}
	return d
}
