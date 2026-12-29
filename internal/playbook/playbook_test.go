package playbook

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/chris-pasquali/bookkeeping-factory/internal/checks"
	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/chris-pasquali/bookkeeping-factory/internal/store"
	"github.com/chris-pasquali/bookkeeping-factory/internal/tfn"
	"github.com/shopspring/decimal"
)

func TestPlaybooksAreVersionedAndCited(t *testing.T) {
	cat, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	asOf := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	books := cat.List(asOf)
	if len(books) != 2 {
		t.Fatalf("playbooks %+v", books)
	}
	scopes := map[string]bool{}
	var questions []string
	for _, book := range books {
		if book.Version != "2026.1" || book.EffectiveFrom != "2026-07-01" {
			t.Fatalf("%s version %s from %s", book.ID, book.Version, book.EffectiveFrom)
		}
		if !strings.Contains(strings.ToLower(book.Boundary), "does not lodge") {
			t.Fatalf("%s boundary %s", book.ID, book.Boundary)
		}
		scopes[book.Scope] = true
		if len(book.Sources) == 0 {
			t.Fatalf("%s has no sources", book.ID)
		}
		for _, step := range book.Steps {
			questions = append(questions, step.Question)
			if (step.Deterministic == nil) == (step.Human == nil) {
				t.Fatalf("%s step %s must be a check or a confirmation", book.ID, step.ID)
			}
			if step.Human != nil && !step.Human.ConfirmationRequired {
				t.Fatalf("%s step %s confirmation not required", book.ID, step.ID)
			}
		}
	}
	if !scopes[ScopeItem] || !scopes[ScopeBASPeriod] {
		t.Fatalf("scopes %v", scopes)
	}
	blob := strings.ToLower(strings.Join(questions, "\n"))
	for _, phrase := range []string{"gst-free", "input-taxed", "bas", "$82.50", "$1,000", "creditable", "private", "adjustment"} {
		if !strings.Contains(blob, phrase) {
			t.Fatalf("playbook questions missing %q", phrase)
		}
	}

	future := books[0]
	future.Version = "2099.1"
	future.EffectiveFrom = "2099-01-01"
	future.effective = time.Date(2099, 1, 1, 0, 0, 0, 0, time.UTC)
	later := &Catalog{books: []Playbook{future}}
	if _, ok := later.Effective(future.ID, asOf); ok {
		t.Fatal("a future effective date must not be the version in force")
	}
}

func TestRecordStepIsAppendOnly(t *testing.T) {
	cat, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	st := store.NewMemory()
	rec := NewRecorder(cat, st)
	rec.Now = func() time.Time { return time.Date(2026, 12, 9, 1, 0, 0, 0, time.UTC) }
	item := stationeryItem()
	if err := st.UpsertItem(item); err != nil {
		t.Fatal(err)
	}
	before := len(st.Provenance())
	if _, err := rec.Preview("gst-item-ruleout", item.ClientID, item.ID, "2026-27-Q2"); err != nil {
		t.Fatal(err)
	}
	if len(st.Provenance()) != before {
		t.Fatal("preview wrote the audit trail")
	}

	req := RecordRequest{
		PlaybookID: "gst-item-ruleout", StepID: "gst-free",
		ClientID: item.ClientID, ItemID: item.ID, PeriodID: "2026-27-Q2",
		AgentName: "Demo Agent", AgentRole: "operator", TPBRegistration: "DEMO-000", Attested: true,
	}
	if _, err := rec.Record(req); err == nil {
		t.Fatal("operator role recorded a step")
	}
	req.AgentRole = RoleRegistered
	req.Attested = false
	if _, err := rec.Record(req); err == nil {
		t.Fatal("missing attestation recorded a step")
	}
	req.Attested = true
	req.Outcome = OutcomePresent
	if _, err := rec.Record(req); err == nil {
		t.Fatal("deterministic outcome was overridden")
	}
	req.Outcome = ""
	req.Note = "pay bsb 032-099"
	if _, err := rec.Record(req); err == nil {
		t.Fatal("bank details were accepted in a note")
	}
	req.Note = "TFN " + syntheticTFN(t)
	if _, err := rec.Record(req); err == nil {
		t.Fatal("a TFN was accepted in a note")
	}
	req.Note = ""

	book, _ := cat.Effective("gst-item-ruleout", rec.now())
	for i, step := range book.Steps {
		req.StepID = step.ID
		req.Outcome = ""
		req.Note = ""
		if step.Human != nil {
			req.Outcome = step.Human.Outcomes[0].ID
		}
		if _, err := rec.Record(req); err != nil {
			t.Fatalf("step %s: %v", step.ID, err)
		}
		if i == 0 {
			again, err := rec.Record(req)
			if err != nil || !again.Idempotent {
				t.Fatalf("repeat: %+v %v", again, err)
			}
			if _, err := rec.Record(RecordRequest{
				PlaybookID: req.PlaybookID, StepID: book.Steps[2].ID,
				ClientID: req.ClientID, ItemID: req.ItemID, PeriodID: req.PeriodID,
				AgentName: req.AgentName, AgentRole: RoleRegistered, TPBRegistration: req.TPBRegistration, Attested: true,
			}); err == nil {
				t.Fatal("a later step was recorded out of order")
			}
		}
	}
	rows := st.ProvenanceFor(item.ID)
	steps := 0
	var complete map[string]any
	blob, _ := json.Marshal(rows)
	if strings.Contains(string(blob), "032-099") || strings.Contains(string(blob), "99887766") {
		t.Fatal("audit trail contains a bank account from the source text")
	}
	for _, row := range rows {
		if row.Record["event"] == eventStep {
			steps++
			if row.Record["playbook_version"] != "2026.1" || row.Record["lodgement"] != Lodgement {
				t.Fatalf("step record %+v", row.Record)
			}
		}
		if row.Record["event"] == eventComplete {
			complete = row.Record
		}
	}
	if steps != len(book.Steps) {
		t.Fatalf("recorded %d steps, want %d", steps, len(book.Steps))
	}
	if complete["lodgement"] != "not_performed" || complete["disposition"] != Disposition {
		t.Fatalf("complete %+v", complete)
	}
}

func TestPeriodsMatchTheBASYear(t *testing.T) {
	q2 := PeriodContaining(time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC))
	if q2.ID != "2026-27-Q2" {
		t.Fatalf("november period %s", q2.ID)
	}
	parsed, err := ParsePeriod("2026-27-Q2")
	if err != nil {
		t.Fatal(err)
	}
	if !parsed.Contains(time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)) || !parsed.Contains(time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("bounds %+v", parsed)
	}
	if parsed.Contains(time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC)) || parsed.Contains(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatal("quarter spilled into the next one")
	}
	if _, err := ParsePeriod("2026-99-Q2"); err == nil {
		t.Fatal("bad period id accepted")
	}
	month, err := ParsePeriod("2026-27-M11")
	if err != nil {
		t.Fatal(err)
	}
	if !month.Contains(time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)) || month.Contains(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("month bounds %+v", month)
	}
}

func stationeryItem() domain.Item {
	return domain.Item{
		ID:       "item-hs",
		ClientID: "01JBKFAC000000000000000101",
		Extraction: domain.ExtractedInvoice{
			SupplierName:    "Harbour Stationery Co Pty Ltd",
			SupplierABN:     "15 098 765 450",
			InvoiceNumber:   "HS-2204",
			IssueDate:       "2026-11-18",
			Description:     "A4 letterhead and envelopes",
			LineAmountExGST: decimal.RequireFromString("64.50"),
			GSTAmount:       decimal.RequireFromString("6.45"),
			TotalIncGST:     decimal.RequireFromString("70.95"),
			BuyerName:       "Harbour & Co Consulting Pty Ltd",
			BuyerABN:        "33 102 417 032",
			AccountCode:     "461",
			TaxCode:         "GST",
			IsTaxInvoice:    true,
			Currency:        "AUD",
		},
		CheckResults: []domain.CheckResult{
			{CheckID: checks.CHKInvFields, Verdict: domain.VerdictPass},
			{CheckID: checks.CHKInv1000, Verdict: domain.VerdictPass},
			{CheckID: checks.CHKGSTArith, Verdict: domain.VerdictPass},
			{CheckID: checks.CHKGSTABN, Verdict: domain.VerdictPass},
			{CheckID: checks.CHKDupPayment, Verdict: domain.VerdictPass},
		},
		SourceText: "Please pay BSB: 032-099 account 99887766",
	}
}

func syntheticTFN(t *testing.T) string {
	t.Helper()
	for d := 0; d <= 9; d++ {
		cand := "12345678" + string(rune('0'+d))
		if tfn.ValidTFN(cand) {
			return cand
		}
	}
	t.Fatal("could not synthesise a TFN")
	return ""
}
