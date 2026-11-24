package gateway

import (
	"context"
	"errors"
	"testing"

	"github.com/chris-pasquali/bookkeeping-factory/internal/tfn"
)

func validTFN(t *testing.T) string {
	t.Helper()
	base := "87654321"
	for d := 0; d <= 9; d++ {
		cand := base + string(rune('0'+d))
		if tfn.ValidTFN(cand) {
			return cand
		}
	}
	t.Fatal("no TFN")
	return ""
}

func TestGatewayFailsOnTFN(t *testing.T) {
	g := New(StaticCompleter{Text: "ok"}, nil)
	tf := validTFN(t)
	_, err := g.Complete(context.Background(), Request{
		ClientID:           "c1",
		ProviderID:         "local-ollama",
		Jurisdiction:       "local",
		Classification:     ClassBusiness,
		ConsentedProviders: []string{"local-ollama"},
		Messages:           []string{"Extract invoice. TFN " + tf},
		Model:              "test",
	})
	if !errors.Is(err, ErrTFNInPayload) {
		t.Fatalf("expected ErrTFNInPayload, got %v", err)
	}
}

func TestGatewayAllowsCleanPayload(t *testing.T) {
	g := New(StaticCompleter{Text: `{"supplier_name":"Acme"}`}, nil)
	resp, err := g.Complete(context.Background(), Request{
		ClientID:           "c1",
		ProviderID:         "local-ollama",
		Jurisdiction:       "local",
		Classification:     ClassBusiness,
		ConsentedProviders: []string{"local-ollama"},
		Messages:           []string{"Extract fields from TAX INVOICE Acme ABN 51824753556"},
		Model:              "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Text == "" {
		t.Fatal("empty response")
	}
}
