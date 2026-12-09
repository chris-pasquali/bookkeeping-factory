package extract

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/chris-pasquali/bookkeeping-factory/internal/gateway"
	"github.com/chris-pasquali/bookkeeping-factory/internal/tfn"
)

// Document is raw intake before extraction.
type Document struct {
	ClientID string
	Path     string
	Text     string
	Mime     string
}

// Extractor produces the constrained invoice schema.
type Extractor interface {
	Extract(ctx context.Context, doc Document) (domain.ExtractedInvoice, error)
	Name() string
}

// MockExtractor parses deterministic fixture text / sidecar JSON.
type MockExtractor struct{}

func (MockExtractor) Name() string { return "mock" }

func (MockExtractor) Extract(ctx context.Context, doc Document) (domain.ExtractedInvoice, error) {
	// Prefer sibling .json ground-truth / label file if present.
	if doc.Path != "" {
		for _, cand := range []string{
			strings.TrimSuffix(doc.Path, ".txt") + ".extract.json",
			strings.TrimSuffix(doc.Path, ".pdf") + ".extract.json",
			doc.Path + ".extract.json",
		} {
			if b, err := os.ReadFile(cand); err == nil {
				var inv domain.ExtractedInvoice
				if err := json.Unmarshal(b, &inv); err != nil {
					return domain.ExtractedInvoice{}, err
				}
				return inv, nil
			}
		}
	}
	return parseSimpleText(doc.Text)
}

func parseSimpleText(text string) (domain.ExtractedInvoice, error) {
	// Extremely small deterministic parser for synthetic fixtures:
	// lines like "Key: value"
	inv := domain.ExtractedInvoice{Currency: "AUD", IsTaxInvoice: true, Confidence: 0.95}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.EqualFold(line, "TAX INVOICE") {
			inv.IsTaxInvoice = true
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k = strings.TrimSpace(strings.ToLower(k))
		v = strings.TrimSpace(v)
		switch k {
		case "supplier", "supplier_name":
			inv.SupplierName = v
		case "abn", "supplier_abn":
			inv.SupplierABN = v
		case "invoice", "invoice_number":
			inv.InvoiceNumber = v
		case "date", "issue_date":
			inv.IssueDate = v
		case "description":
			inv.Description = v
		case "ex_gst", "line_amount_ex_gst":
			_ = inv.LineAmountExGST.UnmarshalJSON([]byte(`"` + v + `"`))
		case "gst", "gst_amount":
			_ = inv.GSTAmount.UnmarshalJSON([]byte(`"` + v + `"`))
		case "total", "total_inc_gst":
			_ = inv.TotalIncGST.UnmarshalJSON([]byte(`"` + v + `"`))
		case "buyer", "buyer_name":
			inv.BuyerName = v
		case "buyer_abn":
			inv.BuyerABN = v
		case "account", "account_code":
			inv.AccountCode = v
		case "tax_code":
			inv.TaxCode = v
		}
	}
	if inv.TaxCode == "" {
		inv.TaxCode = "GST"
	}
	if inv.AccountCode == "" {
		inv.AccountCode = "400"
	}
	if inv.SupplierName == "" {
		return inv, fmt.Errorf("mock extract: could not parse supplier")
	}
	return inv, nil
}

// LLMExtractor calls the gateway with a constrained JSON schema prompt.
type LLMExtractor struct {
	Gateway      *gateway.Gateway
	Model        string
	ProviderID   string
	Jurisdiction string
}

func (l LLMExtractor) Name() string { return "llm" }

func (l LLMExtractor) Extract(ctx context.Context, doc Document) (domain.ExtractedInvoice, error) {
	if tfn.ContainsTFN(doc.Text) {
		return domain.ExtractedInvoice{}, fmt.Errorf("refusing extract: document still contains TFN — tokenise first")
	}
	if tfn.PlaintextBank(doc.Text) {
		return domain.ExtractedInvoice{}, fmt.Errorf("refusing extract: document still contains a BSB or bank account — tokenise first")
	}
	prompt := `Extract a Australian tax invoice into JSON with keys:
supplier_name, supplier_abn, invoice_number, issue_date, description,
line_amount_ex_gst, gst_amount, total_inc_gst, buyer_name, buyer_abn,
account_code, tax_code, is_tax_invoice, currency, confidence.
Return JSON only.`
	resp, err := l.Gateway.Complete(ctx, gateway.Request{
		ClientID:       doc.ClientID,
		ProviderID:     l.ProviderID,
		Jurisdiction:   l.Jurisdiction,
		Classification: gateway.ClassBusiness,
		Messages:       []string{prompt, doc.Text},
		Model:          l.Model,
	})
	if err != nil {
		return domain.ExtractedInvoice{}, err
	}
	var inv domain.ExtractedInvoice
	if err := json.Unmarshal([]byte(resp.Text), &inv); err != nil {
		return domain.ExtractedInvoice{}, fmt.Errorf("llm extract schema: %w", err)
	}
	return inv, nil
}

// FromEnv selects mock (default) or llm extractor.
// An AU-cloud provider is used only when that region's key and base URL are set.
// Otherwise an llm backend stays on the local provider.
func FromEnv(g *gateway.Gateway) Extractor {
	switch strings.ToLower(os.Getenv("EXTRACTOR_BACKEND")) {
	case "llm":
		if os.Getenv("AU_CLOUD_LLM_API_KEY") != "" && os.Getenv("AU_CLOUD_LLM_BASE_URL") != "" {
			return LLMExtractor{
				Gateway:      g,
				Model:        firstEnv("AU_CLOUD_LLM_MODEL", "LOCAL_LLM_MODEL", "extract-model"),
				ProviderID:   "au-cloud",
				Jurisdiction: "au",
			}
		}
		return LLMExtractor{
			Gateway:      g,
			Model:        firstEnv("LOCAL_LLM_MODEL", "extract-model"),
			ProviderID:   "local-ollama",
			Jurisdiction: "local",
		}
	default:
		return MockExtractor{}
	}
}

func firstEnv(keys ...string) string {
	for _, k := range keys {
		if v := os.Getenv(k); v != "" {
			return v
		}
	}
	return keys[len(keys)-1]
}
