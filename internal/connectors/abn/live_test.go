package abn

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const sampleABR = `<?xml version="1.0" encoding="utf-8"?>
<ABRPayloadSearchResults xmlns="http://abr.business.gov.au/ABRXMLSearch/">
  <response>
    <businessEntity202001>
      <ABN><identifierValue>51824753556</identifierValue></ABN>
      <entityStatus><entityStatusCode>Active</entityStatusCode></entityStatus>
      <mainName><organisationName>Live Acme Pty Ltd</organisationName></mainName>
      <goodsAndServicesTax>
        <effectiveFrom>2000-07-01</effectiveFrom>
        <effectiveTo>0001-01-01</effectiveTo>
      </goodsAndServicesTax>
    </businessEntity202001>
  </response>
</ABRPayloadSearchResults>`

func TestLiveUsesABRWhenGUIDSet(t *testing.T) {
	var sawGUID, sawABN bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawGUID = r.URL.Query().Get("authenticationGuid") == "guid-1"
		sawABN = r.URL.Query().Get("searchString") == "51824753556"
		_, _ = w.Write([]byte(sampleABR))
	}))
	defer srv.Close()

	mirror := NewMirror([]Entry{{ABN: "51824753556", EntityName: "Mirror Name", Active: true}})
	c := &LiveClient{GUID: "guid-1", BaseURL: srv.URL, Fallback: mirror, HTTP: srv.Client()}
	st, err := c.Lookup("51 824 753 556", time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if !sawGUID || !sawABN {
		t.Fatalf("guid %v abn %v", sawGUID, sawABN)
	}
	if st.EntityName != "Live Acme Pty Ltd" || !st.Active || !st.GSTRegistered {
		t.Fatalf("%+v", st)
	}
}

func TestLiveFallsBackToMirror(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusBadGateway)
	}))
	defer srv.Close()
	mirror := NewMirror([]Entry{{ABN: "51824753556", EntityName: "Mirror Name", Active: true, GSTRegistered: true}})
	c := &LiveClient{GUID: "guid-1", BaseURL: srv.URL, Fallback: mirror, HTTP: srv.Client()}
	st, err := c.Lookup("51824753556", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if st.EntityName != "Mirror Name" {
		t.Fatalf("%+v", st)
	}
}

func TestEmptyGUIDStaysOnMirror(t *testing.T) {
	mirror := NewMirror([]Entry{{ABN: "51824753556", EntityName: "Mirror Name", Active: true}})
	c := &LiveClient{Fallback: mirror, HTTP: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		t.Fatal("GUID-empty lookup made an HTTP call")
		return nil, nil
	})}}
	st, err := c.Lookup("51824753556", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(st.EntityName, "Mirror") {
		t.Fatalf("%+v", st)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
