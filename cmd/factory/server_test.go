package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	abnconn "github.com/chris-pasquali/bookkeeping-factory/internal/connectors/abn"
	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
)

func TestClientsDoesNotPanicOnUnknownClient(t *testing.T) {
	s := newServer()
	s.store.UpsertItem(domain.Item{ID: "item-unknown", ClientID: "not-a-client", Status: "pending_review"})
	rec := httptest.NewRecorder()
	s.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/clients", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Unknown client") {
		t.Fatalf("body %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Pilot Co") {
		t.Fatalf("seeded clients missing: %s", rec.Body.String())
	}
}

func TestApproveBlockedIsRejected(t *testing.T) {
	s := newServer()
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
