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
	ClientID           string
	ProviderID         string
	Jurisdiction       string // e.g. "au", "local"
	Classification     Classification
	ConsentedProviders []string
	Messages           []string
	Model              string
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

// ConsentSource is the client's current, unexpired provider list.
// ok is false when no consent is on file or the latest one has expired.
type ConsentSource interface {
	ConsentedProviders(clientID string) (providers []string, ok bool)
}

// Gateway wraps all model calls with TFN fail, residency and consent checks.
type Gateway struct {
	Local    Completer
	Cloud    Completer
	Vault    *tfn.Vault // optional; used only for diagnostics
	Consents ConsentSource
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
	if err := g.allowProvider(req); err != nil {
		return Response{}, err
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

func (g *Gateway) allowProvider(req Request) error {
	j := strings.ToLower(req.Jurisdiction)
	local := j == "local" || j == "self-hosted"
	if local {
		if len(req.ConsentedProviders) > 0 && !containsProvider(req.ConsentedProviders, req.ProviderID) {
			return ErrConsent
		}
		return nil
	}
	if g.Consents != nil {
		looked, ok := g.Consents.ConsentedProviders(req.ClientID)
		if !ok || !containsProvider(looked, req.ProviderID) {
			return ErrConsent
		}
		return nil
	}
	if !containsProvider(req.ConsentedProviders, req.ProviderID) {
		return ErrConsent
	}
	return nil
}

func containsProvider(list []string, id string) bool {
	for _, p := range list {
		if p == id {
			return true
		}
	}
	return false
}

// StaticCompleter returns fixed text (tests / offline).
type StaticCompleter struct {
	Text string
}

func (s StaticCompleter) Complete(ctx context.Context, model string, messages []string) (string, error) {
	return s.Text, nil
}
