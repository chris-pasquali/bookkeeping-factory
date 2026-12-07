package gateway

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHTTPCompleter(t *testing.T) {
	var gotAuth, gotPath, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"supplier_name\":\"Acme\"}"}}]}`))
	}))
	defer srv.Close()

	h := HTTPCompleter{BaseURL: srv.URL + "/", APIKey: "secret-key", HTTP: srv.Client()}
	out, err := h.Complete(context.Background(), "demo-model", []string{"extract this"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Acme") {
		t.Fatalf("body %s", out)
	}
	if gotPath != "/chat/completions" {
		t.Fatalf("path %s", gotPath)
	}
	if gotAuth != "Bearer secret-key" {
		t.Fatalf("auth %s", gotAuth)
	}
	if !strings.Contains(gotBody, "demo-model") || !strings.Contains(gotBody, "extract this") {
		t.Fatalf("request %s", gotBody)
	}
}

type consentMap map[string][]string

func (m consentMap) ConsentedProviders(clientID string) ([]string, bool) {
	p, ok := m[clientID]
	return p, ok
}

func TestCloudConsentFailsClosed(t *testing.T) {
	g := New(StaticCompleter{Text: "ok"}, StaticCompleter{Text: "ok"})
	req := Request{
		ClientID:       "01JBKFAC000000000000000102",
		ProviderID:     "au-cloud",
		Jurisdiction:   "au",
		Classification: ClassBusiness,
		Messages:       []string{"invoice text"},
		Model:          "m",
	}
	if _, err := g.Complete(context.Background(), req); !errors.Is(err, ErrConsent) {
		t.Fatalf("empty consent list: %v", err)
	}
	g.Consents = consentMap{}
	if _, err := g.Complete(context.Background(), req); !errors.Is(err, ErrConsent) {
		t.Fatalf("missing consent: %v", err)
	}
	g.Consents = consentMap{
		"01JBKFAC000000000000000102": {"local-ollama"},
		"01JBKFAC000000000000000101": {"local-ollama", "au-cloud"},
	}
	if _, err := g.Complete(context.Background(), req); !errors.Is(err, ErrConsent) {
		t.Fatalf("client 2 au-cloud: %v", err)
	}
	req.ClientID = "01JBKFAC000000000000000101"
	if _, err := g.Complete(context.Background(), req); err != nil {
		t.Fatal(err)
	}
}
