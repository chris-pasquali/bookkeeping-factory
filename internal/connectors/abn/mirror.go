package abn

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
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

// LiveClient calls ABR when GUID is set and falls back to the mirror on error.
// An empty GUID never leaves the machine.
type LiveClient struct {
	GUID     string
	BaseURL  string
	Fallback *Mirror
	HTTP     *http.Client
}

func (c *LiveClient) Lookup(abn string, asAt time.Time) (checks.ABNStatus, error) {
	if c == nil || strings.TrimSpace(c.GUID) == "" {
		if c == nil || c.Fallback == nil {
			return checks.ABNStatus{}, fmt.Errorf("abn: no GUID and no mirror")
		}
		return c.Fallback.Lookup(abn, asAt)
	}
	st, err := c.lookupABR(abn, asAt)
	if err == nil {
		return st, nil
	}
	if c.Fallback != nil {
		return c.Fallback.Lookup(abn, asAt)
	}
	return checks.ABNStatus{}, err
}
