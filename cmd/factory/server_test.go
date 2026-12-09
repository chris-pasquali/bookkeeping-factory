package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	abnconn "github.com/chris-pasquali/bookkeeping-factory/internal/connectors/abn"
	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
)

func TestClientsDoesNotPanicOnUnknownClient(t *testing.T) {
	s, err := newServer()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.store.UpsertItem(domain.Item{ID: "item-unknown", ClientID: "not-a-client", Status: "pending_review"}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	s.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/clients", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Unknown client") {
		t.Fatalf("body %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Harbour") {
		t.Fatalf("seeded clients missing: %s", rec.Body.String())
	}
}

func TestApproveBlockedIsRejected(t *testing.T) {
	s, err := newServer()
	if err != nil {
		t.Fatal(err)
	}
	from := "2020-01-01"
	s.ap.ABN = abnconn.NewMirror([]abnconn.Entry{
		{ABN: "51824753556", EntityName: "Acme", Active: true, GSTRegistered: true, GSTEffectiveFrom: &from},
	})
	body := map[string]any{
		"client_id": defaultClientID,
		"text": `TAX INVOICE
Supplier: Acme Pty Ltd
ABN: 51 824 753 556
Invoice: INV-HTTP
Date: 2026-10-01
Description: Widgets
ex_gst: 100.00
gst: 9.09
total: 109.09
buyer: Pilot Co
account: 400
tax_code: GST
`,
	}
	raw, _ := json.Marshal(body)
	rec := httptest.NewRecorder()
	s.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/ingest", bytes.NewReader(raw)))
	if rec.Code != http.StatusOK {
		t.Fatalf("ingest %d %s", rec.Code, rec.Body.String())
	}
	var item domain.Item
	if err := json.Unmarshal(rec.Body.Bytes(), &item); err != nil {
		t.Fatal(err)
	}
	approve, _ := json.Marshal(map[string]any{
		"client_id":   defaultClientID,
		"item_ids":    []string{item.ID},
		"approver_id": "operator",
		"note":        "should fail",
		"attest":      true,
	})
	rec = httptest.NewRecorder()
	s.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/approve", bytes.NewReader(approve)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("approve %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "blocked") {
		t.Fatalf("body %s", rec.Body.String())
	}
	rec = httptest.NewRecorder()
	s.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/approvals", nil))
	if strings.Contains(rec.Body.String(), item.ID) {
		t.Fatalf("approval stored for blocked item: %s", rec.Body.String())
	}
}

func TestAuthAndCORS(t *testing.T) {
	t.Setenv("FACTORY_API_TOKEN", "pilot-token")
	t.Setenv("FACTORY_REVIEWER_ID", "reviewer-1")
	s, err := newServer()
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	s.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("health %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	s.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/items", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status %d", rec.Code)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/items", nil)
	req.Header.Set("Authorization", "Bearer pilot-token")
	req.Header.Set("Origin", "https://evil.example")
	rec = httptest.NewRecorder()
	s.handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("authed %d", rec.Code)
	}
	if rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("evil origin reflected: %s", rec.Header().Get("Access-Control-Allow-Origin"))
	}
	req = httptest.NewRequest(http.MethodGet, "/api/items", nil)
	req.Header.Set("Authorization", "Bearer pilot-token")
	req.Header.Set("Origin", "http://127.0.0.1:3000")
	rec = httptest.NewRecorder()
	s.handler().ServeHTTP(rec, req)
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "http://127.0.0.1:3000" {
		t.Fatalf("origin %q", got)
	}
	if strings.Contains(rec.Header().Get("Access-Control-Allow-Origin"), "*") {
		t.Fatal("wildcard CORS")
	}
}

func TestIngestPathStaysInInbox(t *testing.T) {
	inbox := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(inbox, "bill.txt"), []byte("TAX INVOICE\nSupplier: Acme\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FACTORY_INBOX_DIR", inbox)
	s, err := newServer()
	if err != nil {
		t.Fatal(err)
	}
	okBody, _ := json.Marshal(map[string]any{"client_id": defaultClientID, "path": "bill.txt"})
	rec := httptest.NewRecorder()
	s.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/ingest", bytes.NewReader(okBody)))
	if strings.Contains(rec.Body.String(), "outside the inbox") {
		t.Fatalf("inbox file rejected: %s", rec.Body.String())
	}
	badBody, _ := json.Marshal(map[string]any{"client_id": defaultClientID, "path": filepath.Join(outside, "secret.txt")})
	rec = httptest.NewRecorder()
	s.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/ingest", bytes.NewReader(badBody)))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "outside the inbox") {
		t.Fatalf("escape %d %s", rec.Code, rec.Body.String())
	}
}

func TestDerivationsEndpoint(t *testing.T) {
	s, err := newServer()
	if err != nil {
		t.Fatal(err)
	}
	from := "2020-01-01"
	s.ap.ABN = abnconn.NewMirror([]abnconn.Entry{
		{ABN: "51824753556", EntityName: "Acme", Active: true, GSTRegistered: true, GSTEffectiveFrom: &from},
	})
	body, _ := json.Marshal(map[string]any{
		"client_id": defaultClientID,
		"text": `TAX INVOICE
Supplier: Acme Pty Ltd
ABN: 51 824 753 556
Invoice: DL-HTTP
Date: 2026-11-07
Description: Linen
ex_gst: 200.00
gst: 25.00
total: 225.00
buyer: Pilot Co
account: 400
tax_code: GST
`,
	})
	rec := httptest.NewRecorder()
	s.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/ingest", bytes.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("ingest %d %s", rec.Code, rec.Body.String())
	}
	var item domain.Item
	if err := json.Unmarshal(rec.Body.Bytes(), &item); err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	s.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/items/"+item.ID+"/derivations", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("derivations %d %s", rec.Code, rec.Body.String())
	}
	var view struct {
		SHA256 string `json:"sha256"`
		Lines  []struct {
			ID       string `json:"id"`
			Stated   string `json:"stated"`
			Computed string `json:"computed"`
			Formula  string `json:"formula"`
		} `json:"lines"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if view.SHA256 == "" {
		t.Fatal("missing derivation hash")
	}
	var gstFound bool
	for _, line := range view.Lines {
		if line.ID != "gst" {
			continue
		}
		gstFound = true
		if line.Stated != "25.00" || line.Computed != "20.00" || line.Formula != "round(ex_gst / 10, 2)" {
			t.Fatalf("gst %+v", line)
		}
	}
	if !gstFound {
		t.Fatalf("gst line missing: %s", rec.Body.String())
	}
	preview, _ := json.Marshal(map[string]any{"line_amount_ex_gst": "200.00", "gst_amount": "20.00", "total_inc_gst": "220.00", "tax_code": "GST"})
	req := httptest.NewRequest(http.MethodPost, "/api/items/"+item.ID+"/derivations", bytes.NewReader(preview))
	rec = httptest.NewRecorder()
	s.handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("preview %d %s", rec.Code, rec.Body.String())
	}
	view.Lines = nil
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	for _, line := range view.Lines {
		if line.ID == "gst" && (line.Stated != "20.00" || line.Computed != "20.00") {
			t.Fatalf("preview gst %+v", line)
		}
	}
	rec = httptest.NewRecorder()
	s.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/items/"+item.ID, nil))
	if strings.Contains(rec.Body.String(), `"gst_amount":"20`) {
		t.Fatalf("preview persisted: %s", rec.Body.String())
	}
}
