package eval

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/chris-pasquali/bookkeeping-factory/internal/checks"
	abnconn "github.com/chris-pasquali/bookkeeping-factory/internal/connectors/abn"
	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/chris-pasquali/bookkeeping-factory/internal/store"
	"github.com/chris-pasquali/bookkeeping-factory/internal/tfn"
	"github.com/shopspring/decimal"
)

// Floors are the lowest thresholds a versioned set is allowed to declare.
// A manifest that asks for less is refused, so the gate cannot be edited into a pass.
const (
	FloorFieldAccuracy = 0.90
	FloorFieldMin      = 0.85
	FloorCheckAccuracy = 1.0
	FloorFraudAccuracy = 1.0
)

// ScoredFields are the fields printed on the invoice. Account and tax codes
// are coding inputs for the checks, not extraction targets.
var ScoredFields = []string{
	"supplier_name",
	"supplier_abn",
	"invoice_number",
	"issue_date",
	"description",
	"line_amount_ex_gst",
	"gst_amount",
	"total_inc_gst",
	"buyer_name",
	"buyer_abn",
	"currency",
	"is_tax_invoice",
}

// TextExtractor reads invoice text. Implementations must not open the truth directory.
type TextExtractor interface {
	ExtractText(text string) (domain.ExtractedInvoice, error)
}

// DocumentParser is the deterministic reader used when no model is called.
type DocumentParser struct{}

func (DocumentParser) ExtractText(text string) (domain.ExtractedInvoice, error) {
	return ParseInvoice(text), nil
}

// Options controls one eval run.
type Options struct {
	Dir       string
	LocalDir  string
	Timings   string
	Extractor TextExtractor
	// LLM, when non-nil, is scored and reported. It does not change Pass
	// unless GateLLM is set.
	LLM      TextExtractor
	LLMName  string
	GateLLM  bool
	LLMFloor float64
}

// Report is the golden eval result.
type Report struct {
	Kind                    string             `json:"kind"`
	Version                 string             `json:"version"`
	InvoiceCount            int                `json:"invoice_count"`
	FieldAccuracy           float64            `json:"field_accuracy"`
	FieldAccuracyByField    map[string]float64 `json:"field_accuracy_by_field"`
	FieldThreshold          float64            `json:"field_threshold"`
	FieldMinThreshold       float64            `json:"field_min_threshold"`
	CheckAccuracy           float64            `json:"check_accuracy"`
	CheckAccuracyByCheck    map[string]float64 `json:"check_accuracy_by_check"`
	CheckThreshold          float64            `json:"check_threshold"`
	FraudFlagAccuracy       float64            `json:"fraud_flag_accuracy"`
	FraudFlagAccuracyByFlag map[string]float64 `json:"fraud_flag_accuracy_by_flag"`
	FraudThreshold          float64            `json:"fraud_threshold"`
	HardCases               []HardScore        `json:"hard_cases"`
	Misses                  []string           `json:"misses,omitempty"`
	ReviewTimeSource        string             `json:"review_time_source"`
	MedianReviewSeconds     *float64           `json:"median_review_seconds,omitempty"`
	LLM                     *LLMReport         `json:"llm,omitempty"`
	Local                   *LocalReport       `json:"local,omitempty"`
	Pass                    bool               `json:"pass"`
	Notes                   []string           `json:"notes"`
}

// HardScore is field accuracy on one known-hard tag.
type HardScore struct {
	Tag           string  `json:"tag"`
	Cases         int     `json:"cases"`
	FieldAccuracy float64 `json:"field_accuracy"`
}

// LLMReport is the optional model run. Skipped means no keys were set.
type LLMReport struct {
	Status        string   `json:"status"`
	Reason        string   `json:"reason,omitempty"`
	Provider      string   `json:"provider,omitempty"`
	FieldAccuracy float64  `json:"field_accuracy,omitempty"`
	Gated         bool     `json:"gated"`
	Misses        []string `json:"misses,omitempty"`
}

// LocalReport scores redacted invoices kept on this machine. It is not a gate.
type LocalReport struct {
	InvoiceCount  int     `json:"invoice_count"`
	FieldAccuracy float64 `json:"field_accuracy"`
	CheckAccuracy float64 `json:"check_accuracy"`
	Note          string  `json:"note"`
}

type manifest struct {
	Version     string `json:"version"`
	Corpus      string `json:"corpus"`
	ClientFiles bool   `json:"client_files"`
	Training    bool   `json:"training"`
	Thresholds  struct {
		FieldAccuracy     float64 `json:"field_accuracy"`
		FieldMin          float64 `json:"field_min"`
		CheckAccuracy     float64 `json:"check_accuracy"`
		FraudFlagAccuracy float64 `json:"fraud_flag_accuracy"`
	} `json:"thresholds"`
	ScoredFields []string       `json:"scored_fields"`
	Cases        []manifestCase `json:"cases"`
}

type manifestCase struct {
	ID    string   `json:"id"`
	Hard  []string `json:"hard"`
	Shape string   `json:"shape,omitempty"`
}

// Truth is the answer key for one invoice. The extractor is not given this file.
type Truth struct {
	ID         string                  `json:"id"`
	ClientID   string                  `json:"client_id"`
	Hard       []string                `json:"hard"`
	Note       string                  `json:"note,omitempty"`
	Fields     domain.ExtractedInvoice `json:"fields"`
	Checks     map[string]string       `json:"checks"`
	FraudFlags map[string]string       `json:"fraud_flags"`
	World      World                   `json:"world"`
}

// World is the books the checks see: supplier master, history, and the ABN mirror.
// Bank numbers here are synthetic fixture values. They are tokenised before use.
type World struct {
	AsOf        string          `json:"as_of"`
	Suppliers   []WorldSupplier `json:"suppliers"`
	History     []WorldBill     `json:"history"`
	Priors      []WorldBill     `json:"priors"`
	ABNRegister []abnconn.Entry `json:"abn_register"`
}

// WorldSupplier is one master row. BSB and Account are synthetic, not a client's.
type WorldSupplier struct {
	Name          string `json:"name"`
	ABN           string `json:"abn"`
	BSB           string `json:"bsb,omitempty"`
	Account       string `json:"account,omitempty"`
	TypicalAmount string `json:"typical_amount"`
	PaymentCount  int    `json:"payment_count"`
}

// WorldBill is an earlier bill used for duplicate, near-duplicate, and split checks.
type WorldBill struct {
	SupplierName  string `json:"supplier_name"`
	SupplierABN   string `json:"supplier_abn"`
	InvoiceNumber string `json:"invoice_number"`
	Amount        string `json:"amount"`
	IssueDate     string `json:"issue_date"`
	BSB           string `json:"bsb,omitempty"`
	Account       string `json:"account,omitempty"`
}

type loadedCase struct {
	Meta  manifestCase
	Text  string
	Truth Truth
}

// Run scores the versioned golden set. Field scores use the extractor.
// Check and fraud scores run the Checks Engine on the labeled invoice, not on
// the extractor output, so a check regression fails even when parsing is perfect.
func Run(opts Options) (Report, error) {
	if opts.Extractor == nil {
		opts.Extractor = DocumentParser{}
	}
	set, man, err := loadSet(opts.Dir)
	if err != nil {
		return Report{}, err
	}
	rep, err := scoreLoaded(set, man, opts.Extractor)
	if err != nil {
		return Report{}, err
	}
	rep.ReviewTimeSource = "not_measured"
	if opts.Timings != "" {
		med, err := medianTimings(opts.Timings)
		if err != nil {
			return Report{}, err
		}
		rep.ReviewTimeSource = "console"
		rep.MedianReviewSeconds = &med
		rep.Notes = append(rep.Notes, "Median review seconds are the median of the console timing file. They are not simulated.")
	} else {
		rep.Notes = append(rep.Notes, "Review time was not measured. This run does not invent one. Pass a console timing file to record a median.")
	}
	if opts.LLM != nil {
		llm, err := scoreLLM(set, opts.LLM, opts.LLMName, opts.GateLLM, opts.LLMFloor)
		if err != nil {
			return Report{}, err
		}
		rep.LLM = llm
		if llm.Gated && llm.Status == "ran" && llm.FieldAccuracy < opts.LLMFloor {
			rep.Pass = false
			rep.Misses = append(rep.Misses, fmt.Sprintf("llm field accuracy %.4f is below %.2f", llm.FieldAccuracy, opts.LLMFloor))
		}
	} else {
		rep.LLM = &LLMReport{Status: "skipped", Reason: "no LLM API key and base URL"}
	}
	if opts.LocalDir != "" {
		local, err := scoreLocal(opts.LocalDir, opts.Extractor)
		if err != nil {
			return Report{}, err
		}
		rep.Local = local
	}
	return rep, nil
}

func scoreLoaded(set []loadedCase, man manifest, ex TextExtractor) (Report, error) {
	fieldHits := map[string]int{}
	fieldTotal := map[string]int{}
	checkHits := map[string]int{}
	checkTotal := map[string]int{}
	fraudHits := map[string]int{}
	fraudTotal := map[string]int{}
	hardHits := map[string]int{}
	hardTotal := map[string]int{}
	hardCases := map[string]int{}
	var misses []string

	vault := tfn.NewVault("golden-eval-dev-key")
	mem := store.NewMemory()
	chart := memChart{mem}

	for _, c := range set {
		got, err := ex.ExtractText(c.Text)
		if err != nil {
			return Report{}, fmt.Errorf("%s: extract: %w", c.Meta.ID, err)
		}
		for _, f := range ScoredFields {
			fieldTotal[f]++
			for _, tag := range c.Meta.Hard {
				hardTotal[tag]++
			}
			if fieldEqual(got, c.Truth.Fields, f) {
				fieldHits[f]++
				for _, tag := range c.Meta.Hard {
					hardHits[tag]++
				}
			} else {
				misses = append(misses, fmt.Sprintf("%s field %s", c.Meta.ID, f))
			}
		}
		for _, tag := range c.Meta.Hard {
			hardCases[tag]++
		}
		results, err := runChecks(c, vault, chart)
		if err != nil {
			return Report{}, fmt.Errorf("%s: checks: %w", c.Meta.ID, err)
		}
		gotVerdict := map[string]string{}
		for _, r := range results {
			gotVerdict[r.CheckID] = normVerdict(r.Verdict)
		}
		if err := scoreVerdicts(c.Meta.ID, c.Truth.Checks, gotVerdict, false, checkHits, checkTotal, &misses); err != nil {
			return Report{}, err
		}
		if err := scoreVerdicts(c.Meta.ID, c.Truth.FraudFlags, gotVerdict, true, fraudHits, fraudTotal, &misses); err != nil {
			return Report{}, err
		}
	}

	byField := ratios(fieldHits, fieldTotal, ScoredFields)
	checkIDs := sortedKeys(checkTotal)
	fraudIDs := sortedKeys(fraudTotal)
	byCheck := ratios(checkHits, checkTotal, checkIDs)
	byFraud := ratios(fraudHits, fraudTotal, fraudIDs)
	fieldAcc := ratioAll(fieldHits, fieldTotal)
	checkAcc := ratioAll(checkHits, checkTotal)
	fraudAcc := ratioAll(fraudHits, fraudTotal)

	var hard []HardScore
	tags := sortedKeys(hardCases)
	for _, tag := range tags {
		acc := 0.0
		if hardTotal[tag] > 0 {
			acc = float64(hardHits[tag]) / float64(hardTotal[tag])
		}
		hard = append(hard, HardScore{Tag: tag, Cases: hardCases[tag], FieldAccuracy: round4(acc)})
	}

	rep := Report{
		Kind:                    "golden",
		Version:                 man.Version,
		InvoiceCount:            len(set),
		FieldAccuracy:           round4(fieldAcc),
		FieldAccuracyByField:    byField,
		FieldThreshold:          man.Thresholds.FieldAccuracy,
		FieldMinThreshold:       man.Thresholds.FieldMin,
		CheckAccuracy:           round4(checkAcc),
		CheckAccuracyByCheck:    byCheck,
		CheckThreshold:          man.Thresholds.CheckAccuracy,
		FraudFlagAccuracy:       round4(fraudAcc),
		FraudFlagAccuracyByFlag: byFraud,
		FraudThreshold:          man.Thresholds.FraudFlagAccuracy,
		HardCases:               hard,
		Misses:                  misses,
		Notes: []string{
			"Golden eval. The extractor sees rendered text only. Truth JSON is not an input.",
			"Check and fraud scores compare the Checks Engine on the labeled invoice with the answer key.",
			"Synthetic fixtures only. This set is not client files and is not used for training.",
			"Account code and tax code are coding inputs for the checks. They are not extraction fields.",
		},
	}
	rep.Pass = rep.FieldAccuracy >= rep.FieldThreshold &&
		rep.CheckAccuracy >= rep.CheckThreshold &&
		rep.FraudFlagAccuracy >= rep.FraudThreshold &&
		minField(byField) >= rep.FieldMinThreshold
	return rep, nil
}

func scoreVerdicts(id string, want, got map[string]string, fraud bool, hits, total map[string]int, misses *[]string) error {
	if len(want) == 0 {
		return fmt.Errorf("%s: missing %s labels", id, labelKind(fraud))
	}
	for checkID, expected := range want {
		if fraud && !strings.HasPrefix(checkID, "CHK-FRAUD-") {
			return fmt.Errorf("%s: %s is not a fraud flag", id, checkID)
		}
		if !fraud && strings.HasPrefix(checkID, "CHK-FRAUD-") {
			return fmt.Errorf("%s: %s belongs under fraud_flags", id, checkID)
		}
		total[checkID]++
		g, ok := got[checkID]
		if !ok {
			*misses = append(*misses, fmt.Sprintf("%s %s missing from engine", id, checkID))
			continue
		}
		if g == normVerdict(expected) {
			hits[checkID]++
		} else {
			*misses = append(*misses, fmt.Sprintf("%s %s: got %s want %s", id, checkID, g, normVerdict(expected)))
		}
	}
	// An engine check with no label is a miss. New checks fail the set until labeled.
	prefixOK := func(checkID string) bool {
		isFraud := strings.HasPrefix(checkID, "CHK-FRAUD-")
		return isFraud == fraud
	}
	for checkID := range got {
		if !prefixOK(checkID) {
			continue
		}
		if _, ok := want[checkID]; !ok {
			total[checkID]++
			*misses = append(*misses, fmt.Sprintf("%s %s: engine produced a verdict with no label", id, checkID))
		}
	}
	return nil
}

func labelKind(fraud bool) string {
	if fraud {
		return "fraud flag"
	}
	return "check"
}

func runChecks(c loadedCase, vault *tfn.Vault, chart memChart) ([]domain.CheckResult, error) {
	tok, err := tfn.Tokenise(c.Text, vault)
	if err != nil {
		return nil, err
	}
	bsb, acct := tfn.ExtractBankTokens(tok.Text)
	asOf, err := time.Parse("2006-01-02", c.Truth.World.AsOf)
	if err != nil {
		return nil, fmt.Errorf("as_of: %w", err)
	}
	suppliers := make([]checks.SupplierRef, 0, len(c.Truth.World.Suppliers))
	for _, s := range c.Truth.World.Suppliers {
		typical, err := decimal.NewFromString(s.TypicalAmount)
		if err != nil {
			return nil, fmt.Errorf("typical amount: %w", err)
		}
		bsbTok, acctTok, err := bankTokens(vault, s.BSB, s.Account)
		if err != nil {
			return nil, err
		}
		suppliers = append(suppliers, checks.SupplierRef{
			Name:          s.Name,
			ABN:           s.ABN,
			BSBToken:      bsbTok,
			AccountToken:  acctTok,
			TypicalAmount: typical,
			PaymentCount:  s.PaymentCount,
		})
	}
	history, err := worldBills(c.Truth.World.History, vault)
	if err != nil {
		return nil, err
	}
	priors, err := worldBills(c.Truth.World.Priors, vault)
	if err != nil {
		return nil, err
	}
	eng := checks.NewEngine()
	return eng.RunAll(checks.Context{
		Invoice:          c.Truth.Fields,
		ClientID:         c.Truth.ClientID,
		ABN:              abnconn.NewMirror(c.Truth.World.ABNRegister),
		Chart:            chart,
		PriorBills:       priors,
		History:          history,
		Suppliers:        suppliers,
		SourceText:       tok.Text,
		BankBSBToken:     bsb,
		BankAccountToken: acct,
		Now:              asOf,
	}), nil
}

func worldBills(rows []WorldBill, vault *tfn.Vault) ([]checks.PriorBill, error) {
	out := make([]checks.PriorBill, 0, len(rows))
	for _, row := range rows {
		amount, err := decimal.NewFromString(row.Amount)
		if err != nil {
			return nil, fmt.Errorf("history amount: %w", err)
		}
		issued, err := time.Parse("2006-01-02", row.IssueDate)
		if err != nil {
			return nil, fmt.Errorf("history date: %w", err)
		}
		bsbTok, acctTok, err := bankTokens(vault, row.BSB, row.Account)
		if err != nil {
			return nil, err
		}
		out = append(out, checks.PriorBill{
			SupplierABN:   row.SupplierABN,
			SupplierName:  row.SupplierName,
			InvoiceNumber: row.InvoiceNumber,
			Amount:        amount,
			IssueDate:     issued,
			BSBToken:      bsbTok,
			AccountToken:  acctTok,
		})
	}
	return out, nil
}

func bankTokens(vault *tfn.Vault, bsb, account string) (string, string, error) {
	var bsbTok, acctTok string
	var err error
	if strings.TrimSpace(bsb) != "" {
		bsbTok, err = vault.Put("bsb", digitsOnly(bsb))
		if err != nil {
			return "", "", err
		}
	}
	if strings.TrimSpace(account) != "" {
		acctTok, err = vault.Put("acct", digitsOnly(account))
		if err != nil {
			return "", "", err
		}
	}
	return bsbTok, acctTok, nil
}

func digitsOnly(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

type memChart struct{ m *store.Memory }

func (c memChart) Get(clientID, code string) (domain.Account, bool) {
	return c.m.GetAccount(clientID, code)
}

func loadSet(dir string) ([]loadedCase, manifest, error) {
	var man manifest
	b, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return nil, man, fmt.Errorf("golden manifest: %w", err)
	}
	if err := json.Unmarshal(b, &man); err != nil {
		return nil, man, fmt.Errorf("golden manifest: %w", err)
	}
	if err := validateManifest(man); err != nil {
		return nil, man, err
	}
	docDir := filepath.Join(dir, "documents")
	entries, err := os.ReadDir(docDir)
	if err != nil {
		return nil, man, err
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasSuffix(name, ".json") || strings.Contains(strings.ToLower(name), "truth") {
			return nil, man, fmt.Errorf("documents/ must not contain answer files (%s)", name)
		}
	}
	var set []loadedCase
	seen := map[string]bool{}
	for _, meta := range man.Cases {
		if seen[meta.ID] {
			return nil, man, fmt.Errorf("duplicate case %s", meta.ID)
		}
		seen[meta.ID] = true
		textPath := filepath.Join(docDir, meta.ID+".txt")
		text, err := os.ReadFile(textPath)
		if err != nil {
			return nil, man, fmt.Errorf("%s: %w", meta.ID, err)
		}
		if err := requireRendering(docDir, meta.ID, string(text)); err != nil {
			return nil, man, err
		}
		tb, err := os.ReadFile(filepath.Join(dir, "truth", meta.ID+".json"))
		if err != nil {
			return nil, man, fmt.Errorf("%s truth: %w", meta.ID, err)
		}
		var truth Truth
		if err := json.Unmarshal(tb, &truth); err != nil {
			return nil, man, fmt.Errorf("%s truth: %w", meta.ID, err)
		}
		if truth.ID != meta.ID {
			return nil, man, fmt.Errorf("%s truth id is %s", meta.ID, truth.ID)
		}
		if strings.Contains(string(text), `"fraud_flags"`) || strings.Contains(string(text), `"line_amount_ex_gst"`) {
			return nil, man, fmt.Errorf("%s document contains answer-key JSON", meta.ID)
		}
		set = append(set, loadedCase{Meta: meta, Text: string(text), Truth: truth})
	}
	if len(set) == 0 {
		return nil, man, fmt.Errorf("golden set has no cases")
	}
	return set, man, nil
}

func requireRendering(docDir, id, text string) error {
	for _, name := range []string{id + ".pdf", id + ".png"} {
		if _, err := os.Stat(filepath.Join(docDir, name)); err != nil {
			return fmt.Errorf("%s: missing %s (go run ./cmd/eval -render)", id, name)
		}
	}
	pages := PageCount(text)
	for p := 2; p <= pages; p++ {
		name := fmt.Sprintf("%s-p%d.png", id, p)
		if _, err := os.Stat(filepath.Join(docDir, name)); err != nil {
			return fmt.Errorf("%s: missing %s", id, name)
		}
	}
	return nil
}

func validateManifest(man manifest) error {
	if man.Version == "" {
		return fmt.Errorf("golden manifest has no version")
	}
	if man.ClientFiles || man.Training {
		return fmt.Errorf("golden manifest must set client_files and training to false")
	}
	if man.Thresholds.FieldAccuracy < FloorFieldAccuracy ||
		man.Thresholds.FieldMin < FloorFieldMin ||
		man.Thresholds.CheckAccuracy < FloorCheckAccuracy ||
		man.Thresholds.FraudFlagAccuracy < FloorFraudAccuracy {
		return fmt.Errorf("golden thresholds are below the floor (field %.2f, per-field %.2f, check %.2f, fraud %.2f)",
			FloorFieldAccuracy, FloorFieldMin, FloorCheckAccuracy, FloorFraudAccuracy)
	}
	if len(man.ScoredFields) != len(ScoredFields) {
		return fmt.Errorf("scored_fields must list the extraction fields")
	}
	for i, f := range ScoredFields {
		if man.ScoredFields[i] != f {
			return fmt.Errorf("scored_fields[%d] = %s, want %s", i, man.ScoredFields[i], f)
		}
	}
	return nil
}

// RenderDir writes a PDF and PNG next to each document from the text alone.
func RenderDir(dir string) (int, error) {
	manPath := filepath.Join(dir, "manifest.json")
	var man manifest
	b, err := os.ReadFile(manPath)
	if err != nil {
		return 0, err
	}
	if err := json.Unmarshal(b, &man); err != nil {
		return 0, err
	}
	docDir := filepath.Join(dir, "documents")
	n := 0
	for _, meta := range man.Cases {
		text, err := os.ReadFile(filepath.Join(docDir, meta.ID+".txt"))
		if err != nil {
			return n, err
		}
		degrade := hasTag(meta.Hard, "poor-scan")
		if err := writeRenderings(docDir, meta.ID, string(text), degrade); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

func writeRenderings(docDir, id, text string, degrade bool) error {
	if err := os.WriteFile(filepath.Join(docDir, id+".pdf"), RenderPDF(text), 0o644); err != nil {
		return err
	}
	pages := splitPages(text)
	if len(pages) == 0 {
		pages = []string{text}
	}
	for i := range pages {
		name := id + ".png"
		if i > 0 {
			name = fmt.Sprintf("%s-p%d.png", id, i+1)
		}
		// Degrade every page of a poor scan, using the full text as the noise seed.
		if err := os.WriteFile(filepath.Join(docDir, name), RenderPNG(text, i+1, degrade), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func hasTag(tags []string, want string) bool {
	for _, t := range tags {
		if t == want {
			return true
		}
	}
	return false
}

func scoreLocal(dir string, ex TextExtractor) (*LocalReport, error) {
	truthDir := filepath.Join(dir, "truth")
	entries, err := os.ReadDir(truthDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var cases []loadedCase
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(truthDir, e.Name()))
		if err != nil {
			return nil, err
		}
		var truth Truth
		if err := json.Unmarshal(b, &truth); err != nil {
			return nil, fmt.Errorf("local %s: %w", e.Name(), err)
		}
		text, err := os.ReadFile(filepath.Join(dir, "documents", truth.ID+".txt"))
		if err != nil {
			return nil, fmt.Errorf("local %s: %w", truth.ID, err)
		}
		cases = append(cases, loadedCase{
			Meta:  manifestCase{ID: truth.ID, Hard: truth.Hard},
			Text:  string(text),
			Truth: truth,
		})
	}
	if len(cases) == 0 {
		return nil, nil
	}
	man := manifest{}
	man.Version = "local"
	man.Thresholds.FieldAccuracy = FloorFieldAccuracy
	man.Thresholds.FieldMin = FloorFieldMin
	man.Thresholds.CheckAccuracy = FloorCheckAccuracy
	man.Thresholds.FraudFlagAccuracy = FloorFraudAccuracy
	man.ScoredFields = append([]string{}, ScoredFields...)
	rep, err := scoreLoaded(cases, man, ex)
	if err != nil {
		return nil, err
	}
	return &LocalReport{
		InvoiceCount:  rep.InvoiceCount,
		FieldAccuracy: rep.FieldAccuracy,
		CheckAccuracy: rep.CheckAccuracy,
		Note:          "Local redacted invoices are reported only. They are not part of the CI gate, not committed, and not used for training.",
	}, nil
}

func scoreLLM(set []loadedCase, ex TextExtractor, name string, gate bool, floor float64) (*LLMReport, error) {
	hits, total := 0, 0
	var misses []string
	vault := tfn.NewVault("golden-eval-llm-key")
	for _, c := range set {
		safe, err := ModelInput(c.Text, vault)
		if err != nil {
			return &LLMReport{Status: "error", Provider: name, Reason: c.Meta.ID + ": " + err.Error(), Gated: gate}, nil
		}
		got, err := ex.ExtractText(safe)
		if err != nil {
			return &LLMReport{Status: "error", Provider: name, Reason: c.Meta.ID + ": " + err.Error(), Gated: gate}, nil
		}
		for _, f := range ScoredFields {
			total++
			if fieldEqual(got, c.Truth.Fields, f) {
				hits++
			} else if len(misses) < 20 {
				misses = append(misses, c.Meta.ID+" "+f)
			}
		}
	}
	acc := 0.0
	if total > 0 {
		acc = float64(hits) / float64(total)
	}
	return &LLMReport{
		Status:        "ran",
		Provider:      name,
		FieldAccuracy: round4(acc),
		Gated:         gate,
		Misses:        misses,
		Reason:        llmReason(gate, floor),
	}, nil
}

func llmReason(gate bool, floor float64) string {
	if gate {
		return fmt.Sprintf("LLM field accuracy is gated at %.2f", floor)
	}
	return "LLM field accuracy is reported and does not change the exit code. Set EVAL_LLM_GATE=1 to gate on it."
}

// ModelInput is the text a model is allowed to see: TFNs and labelled bank
// numbers replaced with vault tokens. Raw bank details and TFNs are refused.
func ModelInput(text string, vault *tfn.Vault) (string, error) {
	if vault == nil {
		return "", fmt.Errorf("vault is required before a model call")
	}
	tok, err := tfn.Tokenise(text, vault)
	if err != nil {
		return "", err
	}
	if tfn.ContainsTFN(tok.Text) {
		return "", fmt.Errorf("refusing model input: TFN still present")
	}
	if tfn.PlaintextBank(tok.Text) {
		return "", fmt.Errorf("refusing model input: bank details still present")
	}
	return tok.Text, nil
}

type timingRow struct {
	ID      string  `json:"id"`
	Seconds float64 `json:"seconds"`
}

func medianTimings(path string) (float64, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, fmt.Errorf("review timings: %w", err)
	}
	var rows []timingRow
	if err := json.Unmarshal(b, &rows); err != nil {
		return 0, fmt.Errorf("review timings: %w", err)
	}
	if len(rows) == 0 {
		return 0, fmt.Errorf("review timings: file is empty")
	}
	xs := make([]float64, 0, len(rows))
	for _, row := range rows {
		if row.Seconds < 0 {
			return 0, fmt.Errorf("review timings: negative seconds for %s", row.ID)
		}
		xs = append(xs, row.Seconds)
	}
	sort.Float64s(xs)
	mid := len(xs) / 2
	if len(xs)%2 == 0 {
		return round4((xs[mid-1] + xs[mid]) / 2), nil
	}
	return round4(xs[mid]), nil
}

func fieldEqual(got, want domain.ExtractedInvoice, f string) bool {
	switch f {
	case "supplier_name":
		return normText(got.SupplierName) == normText(want.SupplierName)
	case "supplier_abn":
		return domain.NormaliseABN(got.SupplierABN) == domain.NormaliseABN(want.SupplierABN)
	case "invoice_number":
		return strings.TrimSpace(got.InvoiceNumber) == strings.TrimSpace(want.InvoiceNumber)
	case "issue_date":
		return got.IssueDate == want.IssueDate
	case "description":
		return normText(got.Description) == normText(want.Description)
	case "line_amount_ex_gst":
		return got.LineAmountExGST.Equal(want.LineAmountExGST)
	case "gst_amount":
		return got.GSTAmount.Equal(want.GSTAmount)
	case "total_inc_gst":
		return got.TotalIncGST.Equal(want.TotalIncGST)
	case "buyer_name":
		return normText(got.BuyerName) == normText(want.BuyerName)
	case "buyer_abn":
		return domain.NormaliseABN(got.BuyerABN) == domain.NormaliseABN(want.BuyerABN)
	case "currency":
		return strings.EqualFold(strings.TrimSpace(got.Currency), strings.TrimSpace(want.Currency))
	case "is_tax_invoice":
		return got.IsTaxInvoice == want.IsTaxInvoice
	default:
		return false
	}
}

func normText(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(s)), " ")
}

func normVerdict(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "pass":
		return "pass"
	case "fail":
		return "fail"
	case "warn":
		return "warn"
	default:
		return strings.ToLower(strings.TrimSpace(v))
	}
}

func ratios(hits, total map[string]int, keys []string) map[string]float64 {
	out := map[string]float64{}
	for _, k := range keys {
		n := total[k]
		if n == 0 {
			continue
		}
		out[k] = round4(float64(hits[k]) / float64(n))
	}
	return out
}

func ratioAll(hits, total map[string]int) float64 {
	h, n := 0, 0
	for k, t := range total {
		n += t
		h += hits[k]
	}
	if n == 0 {
		return 0
	}
	return float64(h) / float64(n)
}

func minField(by map[string]float64) float64 {
	if len(by) == 0 {
		return 0
	}
	min := 1.0
	for _, v := range by {
		if v < min {
			min = v
		}
	}
	return min
}

func sortedKeys(m map[string]int) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func round4(f float64) float64 {
	return float64(int(f*10000+0.5)) / 10000
}

// FormatHuman renders the eval for the terminal.
func FormatHuman(r Report) string {
	status := "FAIL"
	if r.Pass {
		status = "PASS"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Golden invoice eval (%s): %s\n", r.Version, status)
	fmt.Fprintf(&b, "  invoices:              %d\n", r.InvoiceCount)
	fmt.Fprintf(&b, "  field accuracy:        %.2f%% (threshold %.0f%%, per-field floor %.0f%%)\n",
		r.FieldAccuracy*100, r.FieldThreshold*100, r.FieldMinThreshold*100)
	for _, f := range ScoredFields {
		if acc, ok := r.FieldAccuracyByField[f]; ok {
			fmt.Fprintf(&b, "    %-20s %.2f%%\n", f, acc*100)
		}
	}
	fmt.Fprintf(&b, "  check accuracy:        %.2f%% (threshold %.0f%%)\n", r.CheckAccuracy*100, r.CheckThreshold*100)
	fmt.Fprintf(&b, "  fraud flag accuracy:   %.2f%% (threshold %.0f%%)\n", r.FraudFlagAccuracy*100, r.FraudThreshold*100)
	for _, h := range r.HardCases {
		fmt.Fprintf(&b, "  hard %-16s %d cases, field accuracy %.2f%%\n", h.Tag, h.Cases, h.FieldAccuracy*100)
	}
	switch r.ReviewTimeSource {
	case "console":
		if r.MedianReviewSeconds != nil {
			fmt.Fprintf(&b, "  median review seconds: %.2f (measured from console timings)\n", *r.MedianReviewSeconds)
		}
	default:
		fmt.Fprintf(&b, "  median review seconds: not measured\n")
	}
	if r.LLM != nil {
		switch r.LLM.Status {
		case "skipped":
			fmt.Fprintf(&b, "  llm extractor:         skipped (%s)\n", r.LLM.Reason)
		case "ran":
			fmt.Fprintf(&b, "  llm extractor:         %s field accuracy %.2f%%\n", r.LLM.Provider, r.LLM.FieldAccuracy*100)
		default:
			fmt.Fprintf(&b, "  llm extractor:         %s (%s)\n", r.LLM.Status, r.LLM.Reason)
		}
	}
	if r.Local != nil {
		fmt.Fprintf(&b, "  local invoices:        %d (not gated, field %.2f%%)\n", r.Local.InvoiceCount, r.Local.FieldAccuracy*100)
	}
	if len(r.Misses) > 0 {
		limit := len(r.Misses)
		if limit > 12 {
			limit = 12
		}
		fmt.Fprintf(&b, "  misses: %d\n", len(r.Misses))
		for _, m := range r.Misses[:limit] {
			fmt.Fprintf(&b, "    %s\n", m)
		}
	}
	return b.String()
}
