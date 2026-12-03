package xero

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/shopspring/decimal"
)

func TestLiveDraftBillIsAccpayDraft(t *testing.T) {
	var body []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/Invoices" {
			t.Errorf("path %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("auth %s", r.Header.Get("Authorization"))
		}
		body, _ = io.ReadAll(r.Body)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"Invoices": []map[string]string{{"InvoiceID": "inv-1", "Status": "DRAFT", "Type": "ACCPAY"}},
		})
	}))
	defer srv.Close()
	live := &Live{AccessToken: "tok", TenantID: "ten", APIBase: srv.URL, HTTP: srv.Client()}
	ref, err := live.StageDraftBill(context.Background(), domain.BillDraft{
		ContactName: "Acme", Date: "2026-10-01", InvoiceNumber: "INV-1",
		LineAmount: decimal.RequireFromString("100.00"), GSTAmount: decimal.RequireFromString("10.00"),
		AccountCode: "400", TaxType: "GST", Description: "Widgets", Status: "DRAFT",
	}, domain.ApprovalRecord{Attested: true, RenderedPayloadSHA256: "abc"})
	if err != nil {
		t.Fatal(err)
	}
	if ref.LedgerID != "inv-1" || ref.Status != "DRAFT" {
		t.Fatalf("%+v", ref)
	}
	if !strings.Contains(string(body), `"Type":"ACCPAY"`) || !strings.Contains(string(body), `"Status":"DRAFT"`) {
		t.Fatalf("body %s", body)
	}
	if _, err := live.StageDraftBill(context.Background(), domain.BillDraft{Status: "AUTHORISED"}, domain.ApprovalRecord{Attested: true, RenderedPayloadSHA256: "abc"}); err == nil {
		t.Fatal("non-draft status was accepted")
	}
}

func TestLiveRequiresToken(t *testing.T) {
	live := &Live{}
	if _, err := live.ReadOrg(context.Background()); err == nil || !strings.Contains(err.Error(), "not authorised") {
		t.Fatalf("%v", err)
	}
}

func TestExchangeAndAccounts(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/connect/token", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"access_token":"access-1","refresh_token":"refresh-1"}`))
	})
	mux.HandleFunc("/Accounts", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"Accounts":[{"Code":"400","Name":"Advertising","Status":"ACTIVE"},{"Code":"","Name":"skip","Status":"ACTIVE"},{"Code":"800","Name":"Old","Status":"ARCHIVED"}]}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	live := &Live{ClientID: "id", ClientSecret: "secret", IdentityBase: srv.URL, APIBase: srv.URL, HTTP: srv.Client()}
	if err := live.Exchange(context.Background(), "code", "verifier", "http://127.0.0.1/cb"); err != nil {
		t.Fatal(err)
	}
	if live.AccessToken != "access-1" || live.RefreshToken != "refresh-1" {
		t.Fatalf("tokens %s %s", live.AccessToken, live.RefreshToken)
	}
	accounts, err := live.SyncAccounts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(accounts) != 1 || accounts[0].Code != "400" {
		t.Fatalf("%+v", accounts)
	}
	verifier, challenge, err := NewCodeVerifier()
	if err != nil || verifier == "" || challenge == "" {
		t.Fatal(err)
	}
	url := live.AuthorizeURL("state", challenge, "http://127.0.0.1/cb")
	if !strings.Contains(url, "code_challenge_method=S256") || !strings.Contains(url, "code_challenge=") {
		t.Fatalf("url %s", url)
	}
	low := strings.ToLower(url)
	if strings.Contains(low, "bankfeeds") || strings.Contains(low, "lodge") {
		t.Fatalf("url scopes %s", url)
	}
}

func TestFromEnvRejectsBankfeeds(t *testing.T) {
	t.Setenv("XERO_CLIENT_ID", "id")
	t.Setenv("XERO_CLIENT_SECRET", "secret")
	t.Setenv("XERO_SCOPES", "openid accounting.transactions bankfeeds")
	if _, err := FromEnv(); err == nil || !strings.Contains(err.Error(), "bankfeeds") {
		t.Fatalf("%v", err)
	}
	for _, s := range AllowedScopes {
		if strings.Contains(strings.ToLower(s), "bankfeeds") {
			t.Fatalf("allow list contains %s", s)
		}
	}
}

func TestAttachReadsFile(t *testing.T) {
	var got int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = len(b)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "inv.pdf")
	if err := os.WriteFile(path, []byte("%PDF-1.4"), 0o644); err != nil {
		t.Fatal(err)
	}
	live := &Live{AccessToken: "tok", APIBase: srv.URL, HTTP: srv.Client()}
	if err := live.AttachPDF(context.Background(), domain.StagedRef{LedgerID: "inv-1"}, path); err != nil {
		t.Fatal(err)
	}
	if got != len("%PDF-1.4") {
		t.Fatalf("uploaded %d", got)
	}
}
