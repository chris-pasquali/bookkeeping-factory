package bas

import (
	"testing"

	"github.com/chris-pasquali/bookkeeping-factory/internal/playbook"
	"github.com/chris-pasquali/bookkeeping-factory/internal/store"
	"github.com/chris-pasquali/bookkeeping-factory/internal/synth"
)

func TestServicePersistsWorkflowAndExport(t *testing.T) {
	st := store.NewMemory()
	if err := synth.InstallBASSources(st); err != nil {
		t.Fatal(err)
	}
	books, err := playbook.Load()
	if err != nil {
		t.Fatal(err)
	}
	svc := &Service{Store: st, Playbooks: books}
	clientID := "01JBKFAC000000000000000101"
	view, err := svc.Assemble(clientID, "2026-27-Q2", "", Actor{ID: "op", Role: RoleOperator, Name: "Op"})
	if err != nil {
		t.Fatal(err)
	}
	if view.Workflow.State != StateAssembled {
		t.Fatalf("state %s", view.Workflow.State)
	}
	if mustLabel(t, view.Assembly, LabelG1).ExactCents == 0 {
		t.Fatal("demo sales missing from G1")
	}
	saved, ok := st.GetBASWorkflow(clientID, "2026-27-Q2")
	if !ok || saved.State != StateAssembled {
		t.Fatalf("workflow not persisted %+v", saved)
	}
	if _, err := svc.Act(clientID, "2026-27-Q2", "signoff", Actor{ID: "op", Role: RoleOperator, Name: "Op", Attested: true, TPBRegistration: "x"}, ""); err == nil {
		t.Fatal("operator sign-off succeeded")
	}
	pack, body, _, err := svc.Export(clientID, "2026-27-Q2", "csv", Actor{ID: "op", Role: RoleOperator})
	if err != nil {
		t.Fatal(err)
	}
	if pack.Banner == "" || body == "" {
		t.Fatal("empty export")
	}
	rows := st.ProvenanceFor(SubjectID(clientID, "2026-27-Q2"))
	if len(rows) < 2 {
		t.Fatalf("provenance %d", len(rows))
	}
}
