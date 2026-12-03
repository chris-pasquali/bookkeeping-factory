package intake

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPlainTextSkipsOCR(t *testing.T) {
	called := false
	ocr := HTTP{URL: "http://127.0.0.1/ocr", Client: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		called = true
		return nil, nil
	})}}
	got, err := Recognize(context.Background(), ocr, "inv.txt", []byte("TAX INVOICE\nTotal: 110.00\n"))
	if err != nil {
		t.Fatal(err)
	}
	if called || !strings.Contains(got, "TAX INVOICE") {
		t.Fatalf("called %v text %q", called, got)
	}
}

func TestPDFRequiresOCR(t *testing.T) {
	if _, err := Recognize(context.Background(), nil, "inv.pdf", []byte("%PDF-1.4")); err == nil || !strings.Contains(err.Error(), "OCR is disabled") {
		t.Fatalf("%v", err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"text":"TAX INVOICE from scan"}`))
	}))
	defer srv.Close()
	got, err := Recognize(context.Background(), HTTP{URL: srv.URL, Client: srv.Client()}, "inv.pdf", []byte("%PDF-1.4"))
	if err != nil {
		t.Fatal(err)
	}
	if got != "TAX INVOICE from scan" {
		t.Fatalf("%q", got)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
