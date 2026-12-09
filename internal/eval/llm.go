package eval

import (
	"context"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/chris-pasquali/bookkeeping-factory/internal/extract"
	"github.com/chris-pasquali/bookkeeping-factory/internal/gateway"
)

// LLMFromEnv builds the real extractor when a key and a base URL are both set.
// An AU-cloud pair wins over a local pair. With neither pair set, ok is false
// and the caller skips the model run.
func LLMFromEnv() (TextExtractor, string, bool) {
	if os.Getenv("AU_CLOUD_LLM_API_KEY") != "" && os.Getenv("AU_CLOUD_LLM_BASE_URL") != "" {
		return newLLM("au-cloud", "au", os.Getenv("AU_CLOUD_LLM_BASE_URL"), os.Getenv("AU_CLOUD_LLM_API_KEY"), firstSet("AU_CLOUD_LLM_MODEL", "LOCAL_LLM_MODEL")), "au-cloud", true
	}
	if os.Getenv("LOCAL_LLM_API_KEY") != "" && os.Getenv("LOCAL_LLM_BASE_URL") != "" {
		return newLLM("local-ollama", "local", os.Getenv("LOCAL_LLM_BASE_URL"), os.Getenv("LOCAL_LLM_API_KEY"), firstSet("LOCAL_LLM_MODEL")), "local", true
	}
	return nil, "", false
}

func firstSet(keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return "extract-model"
}

func newLLM(provider, jurisdiction, baseURL, apiKey, model string) TextExtractor {
	g := gateway.New(
		gateway.HTTPCompleter{BaseURL: baseURL, APIKey: apiKey, HTTP: &http.Client{Timeout: 45 * time.Second}},
		gateway.HTTPCompleter{BaseURL: baseURL, APIKey: apiKey, HTTP: &http.Client{Timeout: 45 * time.Second}},
	)
	g.Consents = syntheticConsent{provider: provider}
	return llmText{inner: extract.LLMExtractor{
		Gateway:      g,
		Model:        model,
		ProviderID:   provider,
		Jurisdiction: jurisdiction,
	}}
}

// syntheticConsent allows the configured provider for this eval run only.
// The golden invoices are synthetic. This does not consent a real client.
type syntheticConsent struct{ provider string }

func (s syntheticConsent) ConsentedProviders(string) ([]string, bool) {
	return []string{s.provider}, true
}

type llmText struct{ inner extract.LLMExtractor }

func (l llmText) ExtractText(text string) (domain.ExtractedInvoice, error) {
	// Path is empty so a sidecar next to a file cannot be read.
	return l.inner.Extract(context.Background(), extract.Document{Text: text, Mime: "text/plain"})
}
