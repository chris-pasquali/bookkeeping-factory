package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/chris-pasquali/bookkeeping-factory/internal/playbook"
	"github.com/shopspring/decimal"
)

func TestPlaybookHTTPRecordsVersion(t *testing.T) {
	s, err := newServer()
	if err != nil {
		t.Fatal(err)
	}
	item := domain.Item{
		ID: "item-http", ClientID: defaultClientID, Status: "pending_review",
		Extraction: domain.ExtractedInvoice{
			SupplierName: "Harbour Stationery Co Pty Ltd", InvoiceNumber: "HS-HTTP",
			IssueDate: "2026-11-18", Description: "Envelopes",
			LineAmountExGST: decimal.RequireFromString("64.50"),
			GSTAmount:       decimal.RequireFromString("6.45"),
			TotalIncGST:     decimal.RequireFromString("70.95"),
			TaxCode:         "GST", IsTaxInvoice: true,
		},
		CheckResults: []domain.CheckResult{
			{CheckID: "CHK-INV-FIELDS", Verdict: domain.VerdictPass},
			{CheckID: "CHK-INV-1000", Verdict: domain.VerdictPass},
			{CheckID: "CHK-GST-ARITH", Verdict: domain.VerdictPass},
			{CheckID: "CHK-GST-ABN", Verdict: domain.VerdictPass},
			{CheckID: "CHK-DUP-PAYMENT", Verdict: domain.VerdictPass},
		},
	}
	if err := s.store.UpsertItem(item); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	s.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/playbooks", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "2026.1") || !strings.Contains(rec.Body.String(), "gst-item-ruleout") {
		t.Fatalf("list %d %s", rec.Code, rec.Body.String())
	}
	before := len(s.store.Provenance())
	preview, _ := json.Marshal(map[string]string{
		"client_id": defaultClientID, "item_id": item.ID, "period_id": "2026-27-Q2",
	})
	rec = httptest.NewRecorder()
	s.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/playbooks/gst-item-ruleout/preview", bytes.NewReader(preview)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "tax-invoice-82-50") {
		t.Fatalf("preview %d %s", rec.Code, rec.Body.String())
	}
	if len(s.store.Provenance()) != before {
		t.Fatal("preview wrote provenance")
	}
	body, _ := json.Marshal(map[string]any{
		"client_id": defaultClientID, "item_id": item.ID, "period_id": "2026-27-Q2",
		"agent_name": "Demo Agent", "agent_role": "registered_agent",
		"tpb_registration": "DEMO-000", "attested": true,
	})
	rec = httptest.NewRecorder()
	s.handler().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/playbooks/gst-item-ruleout/steps/gst-free", bytes.NewReader(body)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"playbook_version": "2026.1"`) {
		t.Fatalf("record %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), playbook.Lodgement) {
		t.Fatalf("lodgement missing: %s", rec.Body.String())
	}
	rows := s.store.ProvenanceFor(item.ID)
	if len(rows) != 1 || rows[0].Record["playbook_version"] != "2026.1" {
		t.Fatalf("provenance %+v", rows)
	}
}
