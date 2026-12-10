package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/chris-pasquali/bookkeeping-factory/internal/playbook"
)

func (s *server) handlePlaybooks(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET only", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, s.playbooks.List(s.playNow()))
}

func (s *server) handlePlaybook(w http.ResponseWriter, r *http.Request) {
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/playbooks/"), "/")
	if rest == "" {
		http.NotFound(w, r)
		return
	}
	parts := strings.Split(rest, "/")
	switch {
	case len(parts) == 1 && parts[0] == "periods" && r.Method == http.MethodGet:
		s.handlePlaybookPeriods(w, r)
	case len(parts) == 1 && r.Method == http.MethodGet:
		book, ok := s.playbooks.Effective(parts[0], s.playNow())
		if !ok {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, book)
	case len(parts) == 2 && parts[1] == "preview" && r.Method == http.MethodPost:
		s.handlePlaybookPreview(w, r, parts[0])
	case len(parts) == 3 && parts[1] == "steps" && r.Method == http.MethodPost:
		s.handlePlaybookStep(w, r, parts[0], parts[2])
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *server) handlePlaybookPeriods(w http.ResponseWriter, r *http.Request) {
	clientID := r.URL.Query().Get("client_id")
	if clientID == "" {
		http.Error(w, "client_id is required", http.StatusBadRequest)
		return
	}
	periods, err := s.playRecorder().Periods(clientID)
	if err != nil {
		writePlaybookErr(w, err)
		return
	}
	writeJSON(w, periods)
}

func (s *server) handlePlaybookPreview(w http.ResponseWriter, r *http.Request, playbookID string) {
	var body struct {
		ClientID string `json:"client_id"`
		ItemID   string `json:"item_id"`
		PeriodID string `json:"period_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	preview, err := s.playRecorder().Preview(playbookID, body.ClientID, body.ItemID, body.PeriodID)
	if err != nil {
		writePlaybookErr(w, err)
		return
	}
	writeJSON(w, preview)
}

func (s *server) handlePlaybookStep(w http.ResponseWriter, r *http.Request, playbookID, stepID string) {
	var body struct {
		ClientID        string `json:"client_id"`
		ItemID          string `json:"item_id"`
		PeriodID        string `json:"period_id"`
		AgentName       string `json:"agent_name"`
		AgentRole       string `json:"agent_role"`
		TPBRegistration string `json:"tpb_registration"`
		Attested        bool   `json:"attested"`
		Outcome         string `json:"outcome"`
		Note            string `json:"note"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	result, err := s.playRecorder().Record(playbook.RecordRequest{
		PlaybookID:      playbookID,
		StepID:          stepID,
		ClientID:        body.ClientID,
		ItemID:          body.ItemID,
		PeriodID:        body.PeriodID,
		AgentName:       body.AgentName,
		AgentRole:       body.AgentRole,
		TPBRegistration: body.TPBRegistration,
		Attested:        body.Attested,
		Outcome:         body.Outcome,
		Note:            body.Note,
	})
	if err != nil {
		writePlaybookErr(w, err)
		return
	}
	writeJSON(w, result)
}

func (s *server) playRecorder() *playbook.Recorder {
	rec := playbook.NewRecorder(s.playbooks, s.store)
	rec.Now = s.playNow
	return rec
}

func writePlaybookErr(w http.ResponseWriter, err error) {
	var pe *playbook.Error
	if errors.As(err, &pe) {
		http.Error(w, pe.Error(), pe.Status)
		return
	}
	http.Error(w, err.Error(), http.StatusInternalServerError)
}
