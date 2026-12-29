package bas

import (
	"fmt"
	"strings"
	"time"

	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/chris-pasquali/bookkeeping-factory/internal/playbook"
	"github.com/chris-pasquali/bookkeeping-factory/internal/store"
)

// Service loads source documents, assembles a workpaper, and persists the workflow.
type Service struct {
	Store     store.Store
	Playbooks *playbook.Catalog
	Now       func() time.Time
}

// View is what the console and API return for one client period.
type View struct {
	Client     domain.Client             `json:"client"`
	Periods    []PeriodView              `json:"periods"`
	Assembly   Assembly                  `json:"assembly"`
	Readiness  Readiness                 `json:"readiness"`
	Workflow   domain.BASWorkflow        `json:"workflow"`
	Playbook   PlaybookStatus            `json:"playbook"`
	Provenance []domain.ProvenanceRecord `json:"provenance"`
	Banner     string                    `json:"banner"`
}

// PeriodView is one selectable BAS period.
type PeriodView struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Kind      string `json:"kind"`
	Start     string `json:"start"`
	End       string `json:"end"`
	ItemCount int    `json:"item_count"`
}

// PlaybookStatus is the period rule-out gate.
type PlaybookStatus struct {
	ID       string `json:"id"`
	Complete bool   `json:"complete"`
	Href     string `json:"href"`
	Detail   string `json:"detail"`
}

func (s *Service) now() time.Time {
	if s == nil || s.Now == nil {
		return time.Now().UTC()
	}
	return s.Now().UTC()
}

// Periods lists quarterly and monthly periods that hold this client's documents.
func (s *Service) Periods(clientID string) ([]PeriodView, error) {
	if _, ok := s.Store.Client(clientID); !ok {
		return nil, fmt.Errorf("unknown client_id")
	}
	src := s.load(clientID, Period{}, "")
	counts := map[string]*PeriodView{}
	add := func(day time.Time) {
		for _, p := range []Period{QuarterContaining(day), MonthContaining(day)} {
			if counts[p.ID] == nil {
				counts[p.ID] = &PeriodView{
					ID: p.ID, Label: p.Label, Kind: p.Kind,
					Start: p.Start.Format("2006-01-02"), End: p.End.Format("2006-01-02"),
				}
			}
			counts[p.ID].ItemCount++
		}
	}
	for _, it := range src.Items {
		if day, ok := parseDay(it.Extraction.IssueDate); ok {
			add(day)
		}
	}
	for _, sale := range src.Sales {
		if day, ok := parseDay(sale.IssueDate); ok {
			add(day)
		}
	}
	for _, cap := range src.Capital {
		if day, ok := parseDay(cap.IssueDate); ok {
			add(day)
		}
	}
	out := make([]PeriodView, 0, len(counts))
	for _, row := range counts {
		out = append(out, *row)
	}
	sortPeriods(out)
	return out, nil
}

// Get returns the current workpaper, assembling a draft view if none is stored.
func (s *Service) Get(clientID, periodID, basis string) (View, error) {
	return s.view(clientID, periodID, basis, false, Actor{})
}

// Assemble rebuilds the workpaper and records the assembly event.
func (s *Service) Assemble(clientID, periodID, basis string, actor Actor) (View, error) {
	return s.view(clientID, periodID, basis, true, actor)
}

// Act runs a workflow transition.
func (s *Service) Act(clientID, periodID, action string, actor Actor, reason string) (View, error) {
	view, err := s.Get(clientID, periodID, "")
	if err != nil {
		return View{}, err
	}
	wf := view.Workflow
	if action == "reopen" && strings.TrimSpace(reason) != "" {
		wf.ReopenReason = strings.TrimSpace(reason)
	}
	next, record, err := Transition(wf, action, actor, view.Readiness, view.Assembly, s.now())
	if err != nil {
		return View{}, err
	}
	if action == "reopen" && strings.TrimSpace(reason) != "" {
		next.ReopenReason = strings.TrimSpace(reason)
		record["reason"] = next.ReopenReason
	}
	if err := s.Store.SaveBASWorkflow(next); err != nil {
		return View{}, err
	}
	if _, err := s.Store.AppendProvenance(SubjectID(clientID, periodID), clientID, record); err != nil {
		return View{}, err
	}
	return s.Get(clientID, periodID, next.GSTBasis)
}

// Note records an operator note against a finding.
func (s *Service) Note(clientID, periodID, findingID, note string, actor Actor) (View, error) {
	if !CanAssemble(actor.Role) {
		return View{}, fmt.Errorf("only an operator, bookkeeper, or registered agent can note an exception")
	}
	if err := validateActor(actor); err != nil {
		return View{}, err
	}
	view, err := s.Get(clientID, periodID, "")
	if err != nil {
		return View{}, err
	}
	wf := view.Workflow
	wf.ExceptionNotes = append(wf.ExceptionNotes, domain.BASExceptionNote{
		FindingID: findingID, Note: strings.TrimSpace(note), ActorID: actor.ID, ActorRole: actor.Role,
		At: s.now().Format(time.RFC3339),
	})
	if err := s.Store.SaveBASWorkflow(wf); err != nil {
		return View{}, err
	}
	record := eventRecord(EventNote, wf, actor, findingID)
	record["note"] = strings.TrimSpace(note)
	if _, err := s.Store.AppendProvenance(SubjectID(clientID, periodID), clientID, record); err != nil {
		return View{}, err
	}
	return s.Get(clientID, periodID, wf.GSTBasis)
}

// Export writes a provenance event and returns the pack.
func (s *Service) Export(clientID, periodID, format string, actor Actor) (Pack, string, string, error) {
	view, err := s.Get(clientID, periodID, "")
	if err != nil {
		return Pack{}, "", "", err
	}
	pack := Pack{Banner: exportBanner, Assembly: view.Assembly, Readiness: view.Readiness, Workflow: view.Workflow, Provenance: view.Provenance}
	if _, err := s.Store.AppendProvenance(SubjectID(clientID, periodID), clientID, eventRecord(EventExport, view.Workflow, actor, format)); err != nil {
		return Pack{}, "", "", err
	}
	switch format {
	case "csv":
		body, err := ExportCSV(pack)
		return pack, body, "text/csv; charset=utf-8", err
	case "html":
		return pack, ExportHTML(pack), "text/html; charset=utf-8", nil
	default:
		raw, err := ExportJSON(pack)
		return pack, string(raw), "application/json", err
	}
}

func (s *Service) view(clientID, periodID, basis string, write bool, actor Actor) (View, error) {
	client, ok := s.Store.Client(clientID)
	if !ok {
		return View{}, fmt.Errorf("unknown client_id")
	}
	period, err := ParsePeriod(periodID)
	if err != nil {
		return View{}, err
	}
	if basis == "" {
		basis = client.GSTBasis
	}
	src := s.load(clientID, period, basis)
	assembly := Assemble(src)
	prevPeriod := period.Previous()
	prevSrc := s.load(clientID, prevPeriod, basis)
	previous := Assemble(prevSrc)
	gate := s.playbookGate(clientID, periodID)
	ready := CheckReadiness(src, assembly, previous, gate)
	fingerprint := SourceFingerprint(src)

	wf, found := s.Store.GetBASWorkflow(clientID, periodID)
	if !found {
		wf = domain.BASWorkflow{ClientID: clientID, PeriodID: periodID, State: StateDraft, GSTBasis: assembly.GSTBasis}
	}
	if next, record, changed := InvalidateIfChanged(wf, fingerprint, s.now()); changed {
		wf = next
		_ = s.Store.SaveBASWorkflow(wf)
		_, _ = s.Store.AppendProvenance(SubjectID(clientID, periodID), clientID, record)
	}
	if write {
		next, record, err := Transition(wf, "assemble", actor, ready, assembly, s.now())
		if err != nil {
			return View{}, err
		}
		next.SourceHash = fingerprint
		next.AssemblyHash = assembly.Hash
		if err := s.Store.SaveBASWorkflow(next); err != nil {
			return View{}, err
		}
		if _, err := s.Store.AppendProvenance(SubjectID(clientID, periodID), clientID, record); err != nil {
			return View{}, err
		}
		wf = next
	}

	periods, _ := s.Periods(clientID)
	return View{
		Client: client, Periods: periods, Assembly: assembly, Readiness: ready, Workflow: wf,
		Playbook: PlaybookStatus{
			ID: "bas-period-ruleout", Complete: gate.Complete, Href: "/playbooks",
			Detail: gate.Detail,
		},
		Provenance: s.Store.ProvenanceFor(SubjectID(clientID, periodID)),
		Banner:     exportBanner,
	}, nil
}

func (s *Service) load(clientID string, period Period, basis string) Source {
	client, _ := s.Store.Client(clientID)
	if basis == "" {
		basis = client.GSTBasis
	}
	payments := map[string]string{}
	for _, p := range s.Store.ListItemPayments(clientID) {
		payments[p.ItemID] = p.PaymentDate
	}
	return Source{
		Client: client, Period: period, Basis: basis,
		Items: s.Store.ListItems(clientID, ""), Sales: s.Store.ListSales(clientID),
		Capital: s.Store.ListCapitalPurchases(clientID), Payroll: s.Store.ListPayroll(clientID),
		Payments: payments,
	}
}

func (s *Service) playbookGate(clientID, periodID string) PlaybookGate {
	if s.Playbooks == nil {
		return PlaybookGate{Detail: "Playbook catalog is not loaded."}
	}
	book, ok := s.Playbooks.Effective("bas-period-ruleout", s.now())
	if !ok {
		return PlaybookGate{Detail: "bas-period-ruleout is not effective."}
	}
	rows := s.Store.ProvenanceFor("bas:" + clientID + ":" + periodID)
	complete := false
	recorded := map[string]bool{}
	for _, row := range rows {
		if row.Record["event"] == "playbook_complete" && row.Record["playbook_id"] == book.ID {
			complete = true
		}
		if row.Record["event"] == "playbook_step" && row.Record["playbook_id"] == book.ID {
			if id, _ := row.Record["step_id"].(string); id != "" {
				recorded[id] = true
			}
		}
	}
	if complete {
		return PlaybookGate{Complete: true, Detail: "bas-period-ruleout is complete for this period."}
	}
	return PlaybookGate{Detail: fmt.Sprintf("bas-period-ruleout has %d of %d steps recorded.", len(recorded), len(book.Steps))}
}

func sortPeriods(rows []PeriodView) {
	for i := 0; i < len(rows); i++ {
		for j := i + 1; j < len(rows); j++ {
			if rows[j].Start < rows[i].Start || (rows[j].Start == rows[i].Start && rows[j].Kind < rows[i].Kind) {
				rows[i], rows[j] = rows[j], rows[i]
			}
		}
	}
}
