package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBASHTTPAssembleRoleGateAndNoLodgeRoute(t *testing.T) {
	s, err := newServer()
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	s.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/bas/periods?client_id="+defaultClientID, nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "2026-27-Q2") {
		t.Fatalf("periods %d %s", rec.Code, rec.Body.String())
	}
	body, _ := json.Marshal(map[string]any{
		"client_id": defaultClientID, "period_id": "2026-27-Q2",
		"actor_id": "operator", "actor_role": "operator", "actor_name": "Operator",
	})
	rec = httptest.NewRecorder()
	s.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/bas/assemble", bytes.NewReader(body)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"G1"`) {
		t.Fatalf("assemble %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "not_performed") {
		t.Fatalf("lodgement missing: %s", rec.Body.String())
	}
	sign, _ := json.Marshal(map[string]any{
		"client_id": defaultClientID, "period_id": "2026-27-Q2",
		"actor_id": "operator", "actor_role": "operator", "attested": true, "tpb_registration": "DEMO",
	})
	rec = httptest.NewRecorder()
	s.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/bas/signoff", bytes.NewReader(sign)))
	if rec.Code == http.StatusOK {
		t.Fatal("operator sign-off was accepted")
	}
	rec = httptest.NewRecorder()
	s.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/bas/lodge", bytes.NewReader(body)))
	if rec.Code == http.StatusOK {
		t.Fatal("lodge route exists")
	}
	rec = httptest.NewRecorder()
	s.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/bas/export?client_id="+defaultClientID+"&period_id=2026-27-Q2&format=html", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Not lodged with the ATO") {
		t.Fatalf("export %d %s", rec.Code, rec.Body.String())
	}
}
