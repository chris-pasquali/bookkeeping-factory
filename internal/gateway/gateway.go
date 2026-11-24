package gateway

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/chris-pasquali/bookkeeping-factory/internal/tfn"
)

var (
	// ErrTFNInPayload is returned when a model call would include a TFN.
	ErrTFNInPayload = errors.New("gateway: TFN detected in model payload — call refused")
	// ErrResidency blocks non-AU cloud for personal data when configured.
	ErrResidency = errors.New("gateway: provider residency not allowed for this classification")
	// ErrConsent blocks providers not named in the client's consent.
	ErrConsent = errors.New("gateway: provider not covered by client consent")
)

// Classification of payload data.
type Classification string

const (
	ClassPublic     Classification = "public"
	ClassBusiness   Classification = "business"
	ClassPersonal   Classification = "personal"
	ClassRestricted Classification = "restricted"
)

// Request is a model call before it hits any provider.
type Request struct {
	ClientID       string
	ProviderID     string
	Jurisdiction   string // e.g. "au", "local"
	Classification Classification
	ConsentedProviders []string
	Messages       []string
	Model          string
}

// Response from a successful model call.
type Response struct {
	Text     string
	Provider string
	Model    string
}

// Completer is the underlying LLM (local or AU cloud).
type Completer interface {
	Complete(ctx context.Context, model string, messages []string) (string, error)
}

// Gateway wraps all model calls with TFN fail, residency and consent checks.
type Gateway struct {
	Local  Completer
	Cloud  Completer
	Vault  *tfn.Vault // optional; used only for diagnostics
}

func New(local, cloud Completer) *Gateway {
	return &Gateway{Local: local, Cloud: cloud}
}

// Complete runs policy then the selected completer. Never silently redacts TFNs —
// detection fails the call.
func (g *Gateway) Complete(ctx context.Context, req Request) (Response, error) {
	joined := strings.Join(req.Messages, "\n")
	if tfn.ContainsTFN(joined) {
		return Response{}, fmt.Errorf("%w: refuse model call", ErrTFNInPayload)
	}
	if req.Classification == ClassRestricted {
		return Response{}, fmt.Errorf("%w: restricted classification never reaches a model", ErrTFNInPayload)
	}
	if req.Classification == ClassPersonal {
		j := strings.ToLower(req.Jurisdiction)
		if j != "au" && j != "local" && j != "self-hosted" {
			return Response{}, ErrResidency
		}
	}
	if len(req.ConsentedProviders) > 0 {
		ok := false
		for _, p := range req.ConsentedProviders {
			if p == req.ProviderID {
				ok = true
				break
			}
		}
		if !ok {
			return Response{}, ErrConsent
		}
	}

	var c Completer
	switch {
	case req.Jurisdiction == "local" || req.Jurisdiction == "self-hosted":
		c = g.Local
	default:
		c = g.Cloud
		if c == nil {
			c = g.Local
		}
	}
	if c == nil {
		return Response{}, errors.New("gateway: no completer configured")
	}
	text, err := c.Complete(ctx, req.Model, req.Messages)
	if err != nil {
		return Response{}, err
	}
	// Defence in depth: reject if model somehow echoed a TFN.
	if tfn.ContainsTFN(text) {
		return Response{}, fmt.Errorf("%w: model response contained TFN", ErrTFNInPayload)
	}
	return Response{Text: text, Provider: req.ProviderID, Model: req.Model}, nil
}

// StaticCompleter returns fixed text (tests / offline).
type StaticCompleter struct {
	Text string
}

func (s StaticCompleter) Complete(ctx context.Context, model string, messages []string) (string, error) {
	return s.Text, nil
}
