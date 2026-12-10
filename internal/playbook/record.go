package playbook

import (
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/chris-pasquali/bookkeeping-factory/internal/store"
	"github.com/chris-pasquali/bookkeeping-factory/internal/tfn"
)

const (
	eventStep     = "playbook_step"
	eventComplete = "playbook_complete"
	maxNote       = 500
	maxName       = 120
	maxTPB        = 40
)

var (
	labelledBSB  = regexp.MustCompile(`(?i)\b(?:bsb|b\.s\.b\.)\b[:\s]*(\d{3}[\s\-]\d{3}|\d{6})\b`)
	labelledAcct = regexp.MustCompile(`(?i)\b(?:bank account|account(?:\s+(?:no|number))?|a/c)\b[:\s#]*(\d(?:[\d\s\-]{4,12})\d)\b`)
)

// RecordRequest is one step a registered agent records.
type RecordRequest struct {
	PlaybookID      string
	StepID          string
	ClientID        string
	ItemID          string
	PeriodID        string
	AgentName       string
	AgentRole       string
	TPBRegistration string
	Attested        bool
	Outcome         string
	Note            string
}

// RecordResult is the audit row that was written, or the existing row when
// the same outcome is sent again.
type RecordResult struct {
	Provenance domain.ProvenanceRecord `json:"provenance"`
	Complete   bool                    `json:"complete"`
	Idempotent bool                    `json:"idempotent"`
}

// Preview is a playbook with check results filled in and no audit write.
type Preview struct {
	Playbook  Playbook   `json:"playbook"`
	Period    PeriodView `json:"period"`
	SubjectID string     `json:"subject_id"`
	Steps     []StepView `json:"steps"`
	Complete  bool       `json:"complete"`
}

// PeriodView is a quarter as the console shows it.
type PeriodView struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Start string `json:"start"`
	End   string `json:"end"`
	Count int    `json:"item_count,omitempty"`
}

// Recorder reads the queue and appends step outcomes.
type Recorder struct {
	Books *Catalog
	Store store.Store
	Now   func() time.Time
}

// NewRecorder binds a catalog to a store.
func NewRecorder(books *Catalog, st store.Store) *Recorder {
	return &Recorder{Books: books, Store: st, Now: time.Now}
}

func (r *Recorder) now() time.Time {
	if r == nil || r.Now == nil {
		return time.Now().UTC()
	}
	return r.Now().UTC()
}

// Periods lists quarters that contain this client's documents.
func (r *Recorder) Periods(clientID string) ([]PeriodView, error) {
	if _, ok := r.Store.Client(clientID); !ok {
		return nil, errStatus(400, "unknown client_id")
	}
	counts := PeriodsIn(r.Store.ListItems(clientID, ""))
	out := make([]PeriodView, len(counts))
	for i, count := range counts {
		out[i] = viewPeriod(count.Period, count.Count)
	}
	return out, nil
}

// Preview evaluates the effective playbook and does not write the audit trail.
func (r *Recorder) Preview(playbookID, clientID, itemID, periodID string) (Preview, error) {
	book, err := r.effective(playbookID)
	if err != nil {
		return Preview{}, err
	}
	in, subjectID, period, err := r.load(book, clientID, itemID, periodID)
	if err != nil {
		return Preview{}, err
	}
	steps, err := Evaluate(book, in)
	if err != nil {
		return Preview{}, err
	}
	rows := r.Store.ProvenanceFor(subjectID)
	recorded := indexSteps(rows, book)
	for i := range steps {
		if row, ok := recorded[steps[i].ID]; ok {
			steps[i].Recorded = recordedView(row)
		}
	}
	return Preview{
		Playbook:  book,
		Period:    viewPeriod(period, 0),
		SubjectID: subjectID,
		Steps:     steps,
		Complete:  completeRecorded(rows, book),
	}, nil
}

// Record appends one step outcome. Deterministic outcomes are recomputed.
// A repeated identical outcome does not append a second row.
func (r *Recorder) Record(req RecordRequest) (RecordResult, error) {
	if err := validateAgent(req); err != nil {
		return RecordResult{}, err
	}
	book, err := r.effective(req.PlaybookID)
	if err != nil {
		return RecordResult{}, err
	}
	in, subjectID, _, err := r.load(book, req.ClientID, req.ItemID, req.PeriodID)
	if err != nil {
		return RecordResult{}, err
	}
	steps, err := Evaluate(book, in)
	if err != nil {
		return RecordResult{}, err
	}
	idx := -1
	for i, step := range book.Steps {
		if step.ID == req.StepID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return RecordResult{}, errStatus(404, "unknown step")
	}
	rows := r.Store.ProvenanceFor(subjectID)
	recorded := indexSteps(rows, book)
	for i := 0; i < idx; i++ {
		if _, ok := recorded[book.Steps[i].ID]; !ok {
			return RecordResult{}, errStatus(409, "record %s first", book.Steps[i].ID)
		}
	}
	proposed := steps[idx]
	outcome, detail, evidence, checkID, resolution, err := decide(book.Steps[idx], proposed, req.Outcome)
	if err != nil {
		return RecordResult{}, err
	}
	if existing, ok := recorded[req.StepID]; ok {
		if existingOutcome(existing) != outcome {
			return RecordResult{}, errStatus(409, "this step is already recorded")
		}
		result := RecordResult{Provenance: existing, Idempotent: true, Complete: completeRecorded(rows, book)}
		if idx == len(book.Steps)-1 && !result.Complete {
			wrote, err := r.appendComplete(book, req, subjectID)
			if err != nil {
				return RecordResult{}, err
			}
			result.Complete = true
			result.Provenance = wrote
		}
		return result, nil
	}
	record := map[string]any{
		"event":            eventStep,
		"playbook_id":      book.ID,
		"playbook_version": book.Version,
		"effective_from":   book.EffectiveFrom,
		"case_type":        book.CaseType,
		"step_id":          book.Steps[idx].ID,
		"question":         book.Steps[idx].Question,
		"resolution":       resolution,
		"outcome":          outcome,
		"detail":           detail,
		"evidence":         evidence,
		"agent_name":       strings.TrimSpace(req.AgentName),
		"agent_role":       RoleRegistered,
		"tpb_registration": strings.TrimSpace(req.TPBRegistration),
		"subject_kind":     book.Scope,
		"subject_id":       subjectID,
		"period_id":        req.PeriodID,
		"client_id":        req.ClientID,
		"note":             strings.TrimSpace(req.Note),
		"attested":         true,
		"disposition":      Disposition,
		"lodgement":        Lodgement,
	}
	if checkID != "" {
		record["check_id"] = checkID
	}
	if err := scrub(record); err != nil {
		return RecordResult{}, err
	}
	wrote, err := r.Store.AppendProvenance(subjectID, req.ClientID, record)
	if err != nil {
		return RecordResult{}, err
	}
	result := RecordResult{Provenance: wrote}
	if idx == len(book.Steps)-1 {
		if _, err := r.appendComplete(book, req, subjectID); err != nil {
			return RecordResult{}, err
		}
		result.Complete = true
	}
	return result, nil
}

func (r *Recorder) appendComplete(book Playbook, req RecordRequest, subjectID string) (domain.ProvenanceRecord, error) {
	record := map[string]any{
		"event":            eventComplete,
		"playbook_id":      book.ID,
		"playbook_version": book.Version,
		"effective_from":   book.EffectiveFrom,
		"case_type":        book.CaseType,
		"agent_name":       strings.TrimSpace(req.AgentName),
		"agent_role":       RoleRegistered,
		"tpb_registration": strings.TrimSpace(req.TPBRegistration),
		"subject_kind":     book.Scope,
		"subject_id":       subjectID,
		"period_id":        req.PeriodID,
		"client_id":        req.ClientID,
		"steps":            len(book.Steps),
		"attested":         true,
		"disposition":      Disposition,
		"lodgement":        Lodgement,
	}
	if err := scrub(record); err != nil {
		return domain.ProvenanceRecord{}, err
	}
	return r.Store.AppendProvenance(subjectID, req.ClientID, record)
}

func (r *Recorder) effective(id string) (Playbook, error) {
	book, ok := r.Books.Effective(id, r.now())
	if !ok {
		return Playbook{}, errStatus(404, "unknown playbook")
	}
	return book, nil
}

func (r *Recorder) load(book Playbook, clientID, itemID, periodID string) (Input, string, Period, error) {
	if _, ok := r.Store.Client(clientID); !ok {
		return Input{}, "", Period{}, errStatus(400, "unknown client_id")
	}
	period, err := ParsePeriod(periodID)
	if err != nil {
		return Input{}, "", Period{}, err
	}
	switch book.Scope {
	case ScopeItem:
		if strings.TrimSpace(itemID) == "" {
			return Input{}, "", Period{}, errStatus(400, "item_id is required")
		}
		it, ok := r.Store.GetItem(itemID)
		if !ok {
			return Input{}, "", Period{}, errStatus(404, "unknown item")
		}
		if it.ClientID != clientID {
			return Input{}, "", Period{}, errStatus(400, "item belongs to another client")
		}
		return Input{Item: &it, Period: period}, it.ID, period, nil
	case ScopeBASPeriod:
		items := r.Store.ListItems(clientID, "")
		return Input{Items: items, Period: period}, "bas:" + clientID + ":" + period.ID, period, nil
	default:
		return Input{}, "", Period{}, errStatus(400, "unknown playbook scope")
	}
}

func decide(step Step, proposed StepView, requested string) (outcome, detail string, evidence map[string]any, checkID, resolution string, err error) {
	requested = strings.TrimSpace(requested)
	switch step.Resolution() {
	case "deterministic":
		if proposed.Outcome == OutcomeBlocked {
			return "", "", nil, "", "", errStatus(409, "this check cannot decide from the documents")
		}
		if requested != "" && requested != proposed.Outcome {
			return "", "", nil, "", "", errStatus(400, "a deterministic step records the check result")
		}
		return proposed.Outcome, proposed.Detail, proposed.Evidence, proposed.CheckID, "deterministic", nil
	case "human":
		if requested == "" {
			return "", "", nil, "", "", errStatus(400, "a confirmation is required")
		}
		allowed := false
		for _, choice := range step.Human.Outcomes {
			if choice.ID == requested {
				allowed = true
				break
			}
		}
		if !allowed {
			return "", "", nil, "", "", errStatus(400, "confirmation is not one of the playbook answers")
		}
		return requested, "Registered agent confirmed.", nil, "", "human", nil
	default:
		return "", "", nil, "", "", errStatus(400, "unknown step resolution")
	}
}

func validateAgent(req RecordRequest) error {
	name := strings.TrimSpace(req.AgentName)
	tpb := strings.TrimSpace(req.TPBRegistration)
	note := strings.TrimSpace(req.Note)
	if name == "" || len(name) > maxName {
		return errStatus(400, "agent name is required")
	}
	if req.AgentRole != RoleRegistered {
		return errStatus(400, "only a registered agent can record a playbook step")
	}
	if tpb == "" || len(tpb) > maxTPB {
		return errStatus(400, "TPB registration is required")
	}
	if !req.Attested {
		return errStatus(400, "attestation is required")
	}
	if len(note) > maxNote {
		return errStatus(400, "note is too long")
	}
	if tfn.ContainsTFN(name) || tfn.ContainsTFN(tpb) || tfn.ContainsTFN(note) {
		return errStatus(400, "a tax file number cannot be recorded on a playbook step")
	}
	if labelledBSB.MatchString(note) || labelledAcct.MatchString(note) {
		return errStatus(400, "a bank account cannot be recorded on a playbook step")
	}
	return nil
}

func scrub(record map[string]any) error {
	raw, err := json.Marshal(record)
	if err != nil {
		return err
	}
	text := string(raw)
	if tfn.ContainsTFN(text) {
		return errStatus(400, "a tax file number cannot be recorded on a playbook step")
	}
	if labelledBSB.MatchString(text) || labelledAcct.MatchString(text) {
		return errStatus(400, "a bank account cannot be recorded on a playbook step")
	}
	return nil
}

func indexSteps(rows []domain.ProvenanceRecord, book Playbook) map[string]domain.ProvenanceRecord {
	out := map[string]domain.ProvenanceRecord{}
	for _, row := range rows {
		if row.Record["event"] != eventStep {
			continue
		}
		if row.Record["playbook_id"] != book.ID || row.Record["playbook_version"] != book.Version {
			continue
		}
		id, _ := row.Record["step_id"].(string)
		if id != "" {
			out[id] = row
		}
	}
	return out
}

func completeRecorded(rows []domain.ProvenanceRecord, book Playbook) bool {
	for _, row := range rows {
		if row.Record["event"] == eventComplete &&
			row.Record["playbook_id"] == book.ID &&
			row.Record["playbook_version"] == book.Version {
			return true
		}
	}
	return false
}

func existingOutcome(row domain.ProvenanceRecord) string {
	outcome, _ := row.Record["outcome"].(string)
	return outcome
}

func recordedView(row domain.ProvenanceRecord) *Recorded {
	return &Recorded{
		Outcome:         existingOutcome(row),
		PlaybookVersion: stringField(row, "playbook_version"),
		AgentName:       stringField(row, "agent_name"),
		Hash:            row.Hash,
		At:              row.CreatedAt.UTC().Format(time.RFC3339),
	}
}

func stringField(row domain.ProvenanceRecord, key string) string {
	value, _ := row.Record[key].(string)
	return value
}

func viewPeriod(p Period, count int) PeriodView {
	return PeriodView{
		ID:    p.ID,
		Label: p.Label,
		Start: p.Start.Format("2006-01-02"),
		End:   p.End.Format("2006-01-02"),
		Count: count,
	}
}
