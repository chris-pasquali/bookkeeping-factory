package main

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/chris-pasquali/bookkeeping-factory/internal/bas"
)

func (s *server) basService() *bas.Service {
	return &bas.Service{Store: s.store, Playbooks: s.playbooks, Now: s.playNow}
}

func (s *server) handleBAS(w http.ResponseWriter, r *http.Request) {
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/bas"), "/")
	switch {
	case rest == "" && r.Method == http.MethodGet:
		s.handleBASGet(w, r)
	case rest == "periods" && r.Method == http.MethodGet:
		s.handleBASPeriods(w, r)
	case rest == "assemble" && r.Method == http.MethodPost:
		s.handleBASAssemble(w, r)
	case rest == "submit" && r.Method == http.MethodPost:
		s.handleBASAct(w, r, "submit")
	case rest == "review" && r.Method == http.MethodPost:
		s.handleBASAct(w, r, "review")
	case rest == "signoff" && r.Method == http.MethodPost:
		s.handleBASAct(w, r, "signoff")
	case rest == "reopen" && r.Method == http.MethodPost:
		s.handleBASAct(w, r, "reopen")
	case rest == "note" && r.Method == http.MethodPost:
		s.handleBASNote(w, r)
	case rest == "export" && r.Method == http.MethodGet:
		s.handleBASExport(w, r)
	case rest == "derivations" && r.Method == http.MethodGet:
		s.handleBASDerivations(w, r)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *server) handleBASPeriods(w http.ResponseWriter, r *http.Request) {
	clientID := r.URL.Query().Get("client_id")
	if clientID == "" {
		http.Error(w, "client_id is required", http.StatusBadRequest)
		return
	}
	periods, err := s.basService().Periods(clientID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, periods)
}

func (s *server) handleBASGet(w http.ResponseWriter, r *http.Request) {
	clientID := r.URL.Query().Get("client_id")
	periodID := r.URL.Query().Get("period_id")
	if clientID == "" || periodID == "" {
		http.Error(w, "client_id and period_id are required", http.StatusBadRequest)
		return
	}
	view, err := s.basService().Get(clientID, periodID, r.URL.Query().Get("gst_basis"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, view)
}

func (s *server) handleBASAssemble(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ClientID  string `json:"client_id"`
		PeriodID  string `json:"period_id"`
		GSTBasis  string `json:"gst_basis"`
		ActorID   string `json:"actor_id"`
		ActorRole string `json:"actor_role"`
		ActorName string `json:"actor_name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	view, err := s.basService().Assemble(body.ClientID, body.PeriodID, body.GSTBasis, s.basActor(body.ActorID, body.ActorRole, body.ActorName, "", false))
	if err != nil {
		http.Error(w, err.Error(), statusForBAS(err))
		return
	}
	writeJSON(w, view)
}

func (s *server) handleBASAct(w http.ResponseWriter, r *http.Request, action string) {
	var body struct {
		ClientID        string `json:"client_id"`
		PeriodID        string `json:"period_id"`
		ActorID         string `json:"actor_id"`
		ActorRole       string `json:"actor_role"`
		ActorName       string `json:"actor_name"`
		TPBRegistration string `json:"tpb_registration"`
		Attested        bool   `json:"attested"`
		Reason          string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	view, err := s.basService().Act(body.ClientID, body.PeriodID, action, s.basActor(body.ActorID, body.ActorRole, body.ActorName, body.TPBRegistration, body.Attested), body.Reason)
	if err != nil {
		http.Error(w, err.Error(), statusForBAS(err))
		return
	}
	writeJSON(w, view)
}

func (s *server) handleBASNote(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ClientID  string `json:"client_id"`
		PeriodID  string `json:"period_id"`
		FindingID string `json:"finding_id"`
		Note      string `json:"note"`
		ActorID   string `json:"actor_id"`
		ActorRole string `json:"actor_role"`
		ActorName string `json:"actor_name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	view, err := s.basService().Note(body.ClientID, body.PeriodID, body.FindingID, body.Note, s.basActor(body.ActorID, body.ActorRole, body.ActorName, "", false))
	if err != nil {
		http.Error(w, err.Error(), statusForBAS(err))
		return
	}
	writeJSON(w, view)
}

func (s *server) handleBASExport(w http.ResponseWriter, r *http.Request) {
	clientID := r.URL.Query().Get("client_id")
	periodID := r.URL.Query().Get("period_id")
	format := r.URL.Query().Get("format")
	if format == "" {
		format = "json"
	}
	_, body, contentType, err := s.basService().Export(clientID, periodID, format, s.basActor(r.URL.Query().Get("actor_id"), r.URL.Query().Get("actor_role"), "", "", false))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", "attachment; filename=\"bas-workpaper."+format+"\"")
	_, _ = w.Write([]byte(body))
}

func (s *server) handleBASDerivations(w http.ResponseWriter, r *http.Request) {
	clientID := r.URL.Query().Get("client_id")
	periodID := r.URL.Query().Get("period_id")
	label := r.URL.Query().Get("label")
	view, err := s.basService().Get(clientID, periodID, r.URL.Query().Get("gst_basis"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	der, ok := view.Assembly.Derivations[label]
	if !ok {
		http.Error(w, "unknown BAS label", http.StatusBadRequest)
		return
	}
	writeJSON(w, der)
}

func (s *server) basActor(id, role, name, tpb string, attested bool) bas.Actor {
	if strings.TrimSpace(role) == "" {
		role = bas.RoleOperator
	}
	if strings.TrimSpace(id) == "" {
		id = s.reviewer(id)
	}
	if strings.TrimSpace(name) == "" {
		name = id
	}
	return bas.Actor{ID: id, Role: role, Name: name, TPBRegistration: tpb, Attested: attested}
}

func statusForBAS(err error) int {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "only "):
		return http.StatusForbidden
	case strings.Contains(msg, "unknown"):
		return http.StatusBadRequest
	default:
		return http.StatusConflict
	}
}
