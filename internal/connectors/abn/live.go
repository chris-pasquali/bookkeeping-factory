package abn

import (
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/chris-pasquali/bookkeeping-factory/internal/checks"
	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
)

func (c *LiveClient) lookupABR(abn string, asAt time.Time) (checks.ABNStatus, error) {
	base := strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	if base == "" {
		base = "https://abr.business.gov.au/abrxmlsearch"
	}
	if !strings.Contains(base, "SearchByABNv202001") {
		base += "/AbrXmlSearch.asmx/SearchByABNv202001"
	}
	u, err := url.Parse(base)
	if err != nil {
		return checks.ABNStatus{}, err
	}
	q := u.Query()
	q.Set("searchString", domain.NormaliseABN(abn))
	q.Set("includeHistoricalDetails", "Y")
	q.Set("authenticationGuid", c.GUID)
	u.RawQuery = q.Encode()

	req, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		return checks.ABNStatus{}, err
	}
	client := c.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return checks.ABNStatus{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return checks.ABNStatus{}, err
	}
	if resp.StatusCode >= 300 {
		return checks.ABNStatus{}, fmt.Errorf("abn: ABR HTTP %d", resp.StatusCode)
	}
	return parseABR(body, abn, asAt)
}

func parseABR(body []byte, abn string, asAt time.Time) (checks.ABNStatus, error) {
	dec := xml.NewDecoder(strings.NewReader(string(body)))
	st := checks.ABNStatus{ABN: domain.NormaliseABN(abn)}
	var inGST, inStatus, inName, sawGST bool
	var gstFrom, gstTo string
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return checks.ABNStatus{}, err
		}
		switch el := tok.(type) {
		case xml.StartElement:
			switch el.Name.Local {
			case "goodsAndServicesTax":
				inGST = true
				sawGST = true
			case "entityStatus":
				inStatus = true
			case "mainName", "legalName":
				inName = true
			case "identifierValue", "entityStatusCode", "organisationName", "effectiveFrom", "effectiveTo":
				var val string
				if err := dec.DecodeElement(&val, &el); err != nil {
					return checks.ABNStatus{}, err
				}
				val = strings.TrimSpace(val)
				switch el.Name.Local {
				case "identifierValue":
					if norm := domain.NormaliseABN(val); len(norm) == 11 {
						st.ABN = norm
					}
				case "entityStatusCode":
					if inStatus {
						st.Active = strings.EqualFold(val, "Active")
					}
				case "organisationName":
					if inName && st.EntityName == "" {
						st.EntityName = val
					}
				case "effectiveFrom":
					if inGST {
						gstFrom = val
					}
				case "effectiveTo":
					if inGST {
						gstTo = val
					}
				}
			}
		case xml.EndElement:
			switch el.Name.Local {
			case "goodsAndServicesTax":
				inGST = false
			case "entityStatus":
				inStatus = false
			case "mainName", "legalName":
				inName = false
			}
		}
	}
	st.GSTRegistered = sawGST
	if gstFrom != "" {
		if t, err := time.Parse("2006-01-02", gstFrom[:min(10, len(gstFrom))]); err == nil {
			st.GSTEffectiveFrom = &t
		}
	}
	if gstTo != "" {
		if t, err := time.Parse("2006-01-02", gstTo[:min(10, len(gstTo))]); err == nil && t.Year() > 1 {
			st.GSTEffectiveTo = &t
			if asAt.After(t) {
				st.GSTRegistered = false
			}
		}
	}
	return st, nil
}
