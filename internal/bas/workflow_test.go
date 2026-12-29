package bas

import (
	"testing"
	"time"

	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/shopspring/decimal"
)

// decimal is used by readiness fixtures.

func TestReadinessBlockersAndPlaybookGate(t *testing.T) {
	period, _ := ParsePeriod("2026-27-Q2")
	src := Source{
		Client: domain.Client{ID: "c1", GSTBasis: domain.GSTBasisAccrual},
		Period: period, Basis: domain.GSTBasisAccrual,
		Items: []domain.Item{
			{ID: "p1", ClientID: "c1", Status: "pending_review", Extraction: domain.ExtractedInvoice{InvoiceNumber: "P1", IssueDate: "2026-11-12", TotalIncGST: decimal.RequireFromString("110.00"), GSTAmount: decimal.RequireFromString("10.00"), TaxCode: "GST", SupplierABN: ""}},
			{ID: "p2", ClientID: "c1", Status: "blocked", CheckResults: []domain.CheckResult{{CheckID: "CHK-FRAUD-BANK", Verdict: domain.VerdictFail, Severity: domain.SeverityBlock}}, Extraction: domain.ExtractedInvoice{InvoiceNumber: "P2", IssueDate: "2026-11-13", TotalIncGST: decimal.RequireFromString("22.00"), GSTAmount: decimal.RequireFromString("2.00"), TaxCode: "GST", SupplierABN: "51824753556"}},
			{ID: "p3", ClientID: "c1", Status: "staged", Extraction: domain.ExtractedInvoice{InvoiceNumber: "P3", IssueDate: "2026-11-14", TotalIncGST: decimal.RequireFromString("10.00"), GSTAmount: decimal.RequireFromString("1.00"), TaxCode: "FRE", SupplierABN: "51824753556"}},
			{ID: "p4", ClientID: "c1", Status: "staged", Extraction: domain.ExtractedInvoice{InvoiceNumber: "P4", IssueDate: "2027-01-03", TotalIncGST: decimal.RequireFromString("11.00"), GSTAmount: decimal.RequireFromString("1.00"), TaxCode: "GST", SupplierABN: "51824753556"}},
		},
	}
	ready := CheckReadiness(src, Assemble(src), Assembly{}, PlaybookGate{Complete: false})
	if ready.Ready || ready.Blockers == 0 {
		t.Fatalf("expected blockers %+v", ready)
	}
	kinds := map[string]bool{}
	for _, f := range ready.Findings {
		kinds[f.Kind] = true
	}
	for _, kind := range []string{FindingPending, FindingFraud, FindingABN, FindingZeroGST, FindingPlaybook, FindingCutoff} {
		if !kinds[kind] {
			t.Fatalf("missing %s in %+v", kind, ready.Findings)
		}
	}
}

func TestWorkflowRolesSignoffAndReopen(t *testing.T) {
	now := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	assembly := Assembly{Hash: "abc", GSTBasis: domain.GSTBasisAccrual}
	ready := Readiness{Ready: true}
	wf := domain.BASWorkflow{ClientID: "c1", PeriodID: "2026-27-Q2", State: StateDraft}
	op := Actor{ID: "op", Role: RoleOperator, Name: "Op"}
	agent := Actor{ID: "ag", Role: RoleRegisteredAgent, Name: "Agent", TPBRegistration: "123", Attested: true}

	next, _, err := Transition(wf, "assemble", op, ready, assembly, now)
	if err != nil || next.State != StateAssembled {
		t.Fatalf("assemble %v %+v", err, next)
	}
	if _, _, err := Transition(next, "signoff", op, ready, assembly, now); err == nil {
		t.Fatal("operator signed off")
	}
	submitted, _, err := Transition(next, "submit", op, ready, assembly, now)
	if err != nil || submitted.State != StateReadyForSignoff {
		t.Fatalf("submit %v %+v", err, submitted)
	}
	if _, _, err := Transition(submitted, "submit", agent, ready, assembly, now); err == nil {
		t.Fatal("agent submitted")
	}
	signed, rec, err := Transition(submitted, "signoff", agent, ready, assembly, now)
	if err != nil || signed.State != StateLodgementReady || signed.Signoff == nil {
		t.Fatalf("signoff %v %+v", err, signed)
	}
	if rec["lodgement"] != "not_performed" {
		t.Fatalf("lodgement %+v", rec)
	}
	reopened, _, err := Transition(signed, "reopen", op, ready, assembly, now)
	if err != nil || reopened.State != StateAssembled || reopened.Signoff != nil {
		t.Fatalf("reopen %v %+v", err, reopened)
	}
	signed.SourceHash = "old"
	changed, _, ok := InvalidateIfChanged(signed, "new", now)
	if !ok || changed.Signoff != nil || changed.State != StateAssembled {
		t.Fatalf("invalidate %+v", changed)
	}
}

func TestWorkpaperEventsAreNotLodgement(t *testing.T) {
	for _, word := range []string{EventAssemble, EventSignoff, EventExport, StateLodgementReady} {
		if word == "lodgement" {
			t.Fatal(word)
		}
	}
}
