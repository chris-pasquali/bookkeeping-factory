package abn

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/chris-pasquali/bookkeeping-factory/internal/checks"
	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
)

// Entry in the local ABN mirror.
type Entry struct {
	ABN              string  `json:"abn"`
	EntityName       string  `json:"entity_name"`
	Active           bool    `json:"active"`
	GSTRegistered    bool    `json:"gst_registered"`
	GSTEffectiveFrom *string `json:"gst_effective_from,omitempty"`
	GSTEffectiveTo   *string `json:"gst_effective_to,omitempty"`
}

// Mirror is a local bulk-extract stand-in for ABR ABN Lookup.
type Mirror struct {
	byABN map[string]Entry
}

func NewMirror(entries []Entry) *Mirror {
	m := &Mirror{byABN: map[string]Entry{}}
	for _, e := range entries {
		m.byABN[domain.NormaliseABN(e.ABN)] = e
	}
	return m
}

func LoadMirror(path string) (*Mirror, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var entries []Entry
	if err := json.Unmarshal(b, &entries); err != nil {
		return nil, err
	}
	return NewMirror(entries), nil
}

func (m *Mirror) Lookup(abn string, asAt time.Time) (checks.ABNStatus, error) {
	e, ok := m.byABN[domain.NormaliseABN(abn)]
	if !ok {
		return checks.ABNStatus{ABN: abn, Active: false, GSTRegistered: false}, nil
	}
	st := checks.ABNStatus{
		ABN:           domain.NormaliseABN(e.ABN),
		EntityName:    e.EntityName,
		Active:        e.Active,
		GSTRegistered: e.GSTRegistered,
	}
	if e.GSTEffectiveFrom != nil {
		t, err := time.Parse("2006-01-02", *e.GSTEffectiveFrom)
		if err != nil {
			return st, err
		}
		st.GSTEffectiveFrom = &t
	}
	if e.GSTEffectiveTo != nil {
		t, err := time.Parse("2006-01-02", *e.GSTEffectiveTo)
		if err != nil {
			return st, err
		}
		st.GSTEffectiveTo = &t
		if asAt.After(t) {
			st.GSTRegistered = false
		}
	}
	return st, nil
}

// LiveClient would call ABR when GUID is configured; Phase 0 uses mirror only.
type LiveClient struct {
	GUID     string
	BaseURL  string
	Fallback *Mirror
}

func (c *LiveClient) Lookup(abn string, asAt time.Time) (checks.ABNStatus, error) {
	if c.GUID == "" {
		if c.Fallback == nil {
			return checks.ABNStatus{}, fmt.Errorf("abn: no GUID and no mirror")
		}
		return c.Fallback.Lookup(abn, asAt)
	}
	// Real HTTP call deferred until Chris adds ABN_LOOKUP_GUID.
	// For now always fall back to mirror so CI stays offline.
	if c.Fallback != nil {
		return c.Fallback.Lookup(abn, asAt)
	}
	return checks.ABNStatus{}, fmt.Errorf("abn: live lookup not implemented without mirror fallback")
}
