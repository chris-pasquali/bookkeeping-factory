package main

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/chris-pasquali/bookkeeping-factory/internal/extract"
	"github.com/chris-pasquali/bookkeeping-factory/internal/intake"
	"github.com/chris-pasquali/bookkeeping-factory/internal/pipeline"
	"github.com/oklog/ulid/v2"
)

func (s *server) handleClients(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET only", http.StatusMethodNotAllowed)
		return
	}
	clients := s.store.ListClients()
	seen := map[string]bool{}
	for _, c := range clients {
		seen[c.ID] = true
	}
	for _, it := range s.store.ListAllItems() {
		if seen[it.ClientID] {
			continue
		}
		seen[it.ClientID] = true
		if c, ok := s.store.Client(it.ClientID); ok {
			clients = append(clients, c)
			continue
		}
		clients = append(clients, domain.Client{
			ID: it.ClientID, Name: "Unknown client", Status: "unknown",
		})
	}
	writeJSON(w, clients)
}

func (s *server) handleAccounts(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET only", http.StatusMethodNotAllowed)
		return
	}
	clientID := r.URL.Query().Get("client_id")
	if clientID == "" {
		http.Error(w, "client_id is required", http.StatusBadRequest)
		return
	}
	if _, ok := s.store.Client(clientID); !ok {
		http.Error(w, "unknown client_id", http.StatusBadRequest)
		return
	}
	writeJSON(w, s.store.ListAccounts(clientID))
}

func (s *server) handleItems(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET only", http.StatusMethodNotAllowed)
		return
	}
	clientID := r.URL.Query().Get("client_id")
	status := r.URL.Query().Get("status")
	writeJSON(w, s.store.ListItems(clientID, status))
}

func (s *server) handleItem(w http.ResponseWriter, r *http.Request) {
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/items/"), "/")
	if rest == "" {
		http.NotFound(w, r)
		return
	}
	itemID, action := rest, ""
	if i := strings.LastIndex(rest, "/"); i >= 0 {
		itemID, action = rest[:i], rest[i+1:]
	}
	switch {
	case r.Method == http.MethodPost && action == "timing":
		s.handleTiming(w, r, itemID)
	case r.Method == http.MethodPost && action == "decision":
		s.handleDecision(w, r, itemID)
	case r.Method == http.MethodPost && action == "fraud-override":
		s.handleFraudOverride(w, r, itemID)
	case (r.Method == http.MethodGet || r.Method == http.MethodPost) && action == "derivations":
		s.handleDerivations(w, r, itemID)
	case r.Method == http.MethodPatch && action == "":
		s.handleRecode(w, r, itemID)
	case r.Method == http.MethodGet && action == "":
		it, ok := s.store.GetItem(itemID)
		if !ok {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, it)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *server) handleDerivations(w http.ResponseWriter, r *http.Request, itemID string) {
	var edit *pipeline.FieldEdit
	if r.Method == http.MethodPost {
		var body pipeline.FieldEdit
		err := json.NewDecoder(r.Body).Decode(&body)
		if err != nil && err != io.EOF {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err == nil {
			edit = &body
		}
	}
	view, err := s.ap.Derivations(itemID, edit)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, view)
}

func (s *server) handleTiming(w http.ResponseWriter, r *http.Request, itemID string) {
	var body struct {
		Seconds    float64 `json:"seconds"`
		ReviewerID string  `json:"reviewer_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := s.ap.SimulateReviewTiming(itemID, s.reviewer(body.ReviewerID), body.Seconds); err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

func (s *server) handleRecode(w http.ResponseWriter, r *http.Request, itemID string) {
	var edit pipeline.FieldEdit
	if err := json.NewDecoder(r.Body).Decode(&edit); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	edit.ReviewerID = s.reviewer(edit.ReviewerID)
	item, err := s.ap.Recode(r.Context(), itemID, edit)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, item)
}

func (s *server) handleDecision(w http.ResponseWriter, r *http.Request, itemID string) {
	var decision pipeline.ReviewDecision
	if err := json.NewDecoder(r.Body).Decode(&decision); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	decision.ReviewerID = s.reviewer(decision.ReviewerID)
	item, err := s.ap.Decide(r.Context(), itemID, decision)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, item)
}

func (s *server) handleFraudOverride(w http.ResponseWriter, r *http.Request, itemID string) {
	var body struct {
		Reason     string `json:"reason"`
		Note       string `json:"note"`
		Attest     bool   `json:"attest"`
		ReviewerID string `json:"reviewer_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	approval, err := s.ap.OverrideFraud(r.Context(), itemID, s.reviewer(body.ReviewerID), body.Reason, body.Note, body.Attest)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, approval)
}

func (s *server) handleApprove(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		ClientID   string   `json:"client_id"`
		ItemIDs    []string `json:"item_ids"`
		ApproverID string   `json:"approver_id"`
		Note       string   `json:"note"`
		Attest     bool     `json:"attest"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if !body.Attest {
		http.Error(w, "attest=true required", http.StatusBadRequest)
		return
	}
	approval, err := s.ap.BatchApprove(r.Context(), body.ClientID, s.reviewer(body.ApproverID), body.ItemIDs, body.Note)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, approval)
}

func (s *server) handleIngest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		ClientID      string `json:"client_id"`
		CaseID        string `json:"case_id"`
		Path          string `json:"path"`
		Text          string `json:"text"`
		ContentBase64 string `json:"content_base64"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(body.ClientID) == "" {
		http.Error(w, "client_id is required", http.StatusBadRequest)
		return
	}
	if body.CaseID == "" {
		body.CaseID = ulid.Make().String()
	}
	var raw []byte
	switch {
	case strings.TrimSpace(body.ContentBase64) != "":
		decoded, err := base64.StdEncoding.DecodeString(body.ContentBase64)
		if err != nil {
			http.Error(w, "content_base64 is not valid base64", http.StatusBadRequest)
			return
		}
		raw = decoded
	case body.Text == "" && body.Path != "":
		b, err := readIngestPath(s.inboxDir, body.Path)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		raw = b
	default:
		raw = []byte(body.Text)
	}
	text, err := intake.Recognize(r.Context(), s.ocr, body.Path, raw)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	item, err := s.ap.IngestDocument(r.Context(), body.ClientID, body.CaseID, extract.Document{
		ClientID: body.ClientID,
		Path:     body.Path,
		Text:     text,
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, item)
}

func (s *server) handleApprovals(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET only", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, s.store.ListApprovals(r.URL.Query().Get("client_id")))
}

func (s *server) handleProvenance(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET only", http.StatusMethodNotAllowed)
		return
	}
	itemID := r.URL.Query().Get("item_id")
	if itemID == "" {
		http.Error(w, "item_id is required", http.StatusBadRequest)
		return
	}
	writeJSON(w, s.store.ProvenanceFor(itemID))
}

func (s *server) handleStaged(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "GET only", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, s.store.ListItems(r.URL.Query().Get("client_id"), "staged"))
}
