package xero

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
)

func (l *Live) client() *http.Client {
	if l.HTTP != nil {
		return l.HTTP
	}
	return http.DefaultClient
}

func (l *Live) apiBase() string {
	if strings.TrimSpace(l.APIBase) != "" {
		return strings.TrimRight(l.APIBase, "/")
	}
	return "https://api.xero.com/api.xro/2.0"
}

func (l *Live) identityBase() string {
	if strings.TrimSpace(l.IdentityBase) != "" {
		return strings.TrimRight(l.IdentityBase, "/")
	}
	return "https://identity.xero.com"
}

func (l *Live) authorizeBase() string {
	if strings.TrimSpace(l.AuthorizeBase) != "" {
		return strings.TrimRight(l.AuthorizeBase, "/")
	}
	return "https://login.xero.com/identity/connect/authorize"
}

func (l *Live) requireToken() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.AccessToken == "" {
		return fmt.Errorf("xero: not authorised")
	}
	return nil
}

func NewCodeVerifier() (verifier, challenge string, err error) {
	buf := make([]byte, 32)
	if _, err = rand.Read(buf); err != nil {
		return "", "", err
	}
	verifier = base64.RawURLEncoding.EncodeToString(buf)
	sum := sha256.Sum256([]byte(verifier))
	challenge = base64.RawURLEncoding.EncodeToString(sum[:])
	return verifier, challenge, nil
}

// AuthorizeURL starts the PKCE authorisation-code flow. It is not part of Connector.
func (l *Live) AuthorizeURL(state, challenge, redirect string) string {
	if redirect == "" {
		redirect = l.RedirectURL
	}
	q := url.Values{}
	q.Set("response_type", "code")
	q.Set("client_id", l.ClientID)
	q.Set("redirect_uri", redirect)
	q.Set("scope", strings.Join(l.Scopes, " "))
	q.Set("state", state)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	return l.authorizeBase() + "?" + q.Encode()
}

// Exchange trades an authorisation code for tokens.
func (l *Live) Exchange(ctx context.Context, code, verifier, redirect string) error {
	if redirect == "" {
		redirect = l.RedirectURL
	}
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", redirect)
	form.Set("code_verifier", verifier)
	return l.tokenRequest(ctx, form)
}

// Refresh rotates the access token.
func (l *Live) Refresh(ctx context.Context) error {
	l.mu.Lock()
	refresh := l.RefreshToken
	l.mu.Unlock()
	if refresh == "" {
		return fmt.Errorf("xero: not authorised")
	}
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", refresh)
	return l.tokenRequest(ctx, form)
}

func (l *Live) tokenRequest(ctx context.Context, form url.Values) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, l.identityBase()+"/connect/token", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(l.ClientID, l.ClientSecret)
	resp, err := l.client().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		return fmt.Errorf("xero: token HTTP %d", resp.StatusCode)
	}
	var parsed struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return err
	}
	if parsed.AccessToken == "" {
		return fmt.Errorf("xero: token response missing access_token")
	}
	l.mu.Lock()
	l.AccessToken = parsed.AccessToken
	if parsed.RefreshToken != "" {
		l.RefreshToken = parsed.RefreshToken
	}
	l.mu.Unlock()
	return nil
}

func (l *Live) api(ctx context.Context, method, path string, payload []byte, contentType string) ([]byte, error) {
	if err := l.requireToken(); err != nil {
		return nil, err
	}
	var body io.Reader
	if payload != nil {
		body = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, l.apiBase()+path, body)
	if err != nil {
		return nil, err
	}
	l.mu.Lock()
	req.Header.Set("Authorization", "Bearer "+l.AccessToken)
	if l.TenantID != "" {
		req.Header.Set("Xero-Tenant-Id", l.TenantID)
	}
	l.mu.Unlock()
	req.Header.Set("Accept", "application/json")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := l.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("xero: %s %s HTTP %d", method, path, resp.StatusCode)
	}
	return raw, nil
}

func (l *Live) ReadOrg(ctx context.Context) (Org, error) {
	raw, err := l.api(ctx, http.MethodGet, "/Organisation", nil, "")
	if err != nil {
		return Org{}, err
	}
	var parsed struct {
		Organisations []struct {
			Name           string `json:"Name"`
			OrganisationID string `json:"OrganisationID"`
			Registration   string `json:"RegistrationNumber"`
		} `json:"Organisations"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return Org{}, err
	}
	if len(parsed.Organisations) == 0 {
		return Org{}, fmt.Errorf("xero: organisation response was empty")
	}
	org := parsed.Organisations[0]
	return Org{TenantID: org.OrganisationID, Name: org.Name, ABN: org.Registration}, nil
}

func (l *Live) StageDraftBill(ctx context.Context, draft domain.BillDraft, approval domain.ApprovalRecord) (domain.StagedRef, error) {
	if !approval.Attested || approval.RenderedPayloadSHA256 == "" {
		return domain.StagedRef{}, fmt.Errorf("xero: attested approval with rendered payload hash required")
	}
	status := strings.ToUpper(strings.TrimSpace(draft.Status))
	if status == "" {
		status = "DRAFT"
	}
	if status != "DRAFT" {
		return domain.StagedRef{}, fmt.Errorf("xero: only DRAFT bills permitted, got %s", draft.Status)
	}
	payload, err := json.Marshal(map[string]any{
		"Invoices": []map[string]any{{
			"Type":          "ACCPAY",
			"Status":        "DRAFT",
			"Contact":       map[string]string{"Name": draft.ContactName},
			"Date":          draft.Date,
			"InvoiceNumber": draft.InvoiceNumber,
			"LineItems": []map[string]any{{
				"Description": draft.Description,
				"Quantity":    1,
				"UnitAmount":  draft.LineAmount.StringFixed(2),
				"AccountCode": draft.AccountCode,
				"TaxType":     xeroTax(draft.TaxType),
				"LineAmount":  draft.LineAmount.StringFixed(2),
				"TaxAmount":   draft.GSTAmount.StringFixed(2),
			}},
		}},
	})
	if err != nil {
		return domain.StagedRef{}, err
	}
	raw, err := l.api(ctx, http.MethodPost, "/Invoices", payload, "application/json")
	if err != nil {
		return domain.StagedRef{}, err
	}
	var parsed struct {
		Invoices []struct {
			InvoiceID string `json:"InvoiceID"`
			Status    string `json:"Status"`
			Type      string `json:"Type"`
		} `json:"Invoices"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return domain.StagedRef{}, err
	}
	if len(parsed.Invoices) == 0 || parsed.Invoices[0].InvoiceID == "" {
		return domain.StagedRef{}, fmt.Errorf("xero: draft bill response missing InvoiceID")
	}
	if !strings.EqualFold(parsed.Invoices[0].Status, "DRAFT") || !strings.EqualFold(parsed.Invoices[0].Type, "ACCPAY") {
		return domain.StagedRef{}, fmt.Errorf("xero: refused a non-draft bill response")
	}
	return domain.StagedRef{LedgerID: parsed.Invoices[0].InvoiceID, Status: "DRAFT"}, nil
}

func (l *Live) AttachPDF(ctx context.Context, staged domain.StagedRef, pdfPath string) error {
	if staged.LedgerID == "" {
		return fmt.Errorf("xero: missing staged bill")
	}
	raw, err := os.ReadFile(pdfPath)
	if err != nil {
		return err
	}
	name := filepath.Base(pdfPath)
	if name == "" || name == "." {
		name = "invoice.pdf"
	}
	path := "/Invoices/" + url.PathEscape(staged.LedgerID) + "/Attachments/" + url.PathEscape(name)
	_, err = l.api(ctx, http.MethodPost, path, raw, mime.TypeByExtension(filepath.Ext(name)))
	return err
}

func (l *Live) SyncAccounts(ctx context.Context) ([]domain.Account, error) {
	raw, err := l.api(ctx, http.MethodGet, "/Accounts", nil, "")
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Accounts []struct {
			Code   string `json:"Code"`
			Name   string `json:"Name"`
			Status string `json:"Status"`
			System string `json:"SystemAccount"`
		} `json:"Accounts"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	out := make([]domain.Account, 0, len(parsed.Accounts))
	for _, a := range parsed.Accounts {
		if a.Code == "" || !strings.EqualFold(a.Status, "ACTIVE") {
			continue
		}
		out = append(out, domain.Account{
			Code:            a.Code,
			Name:            a.Name,
			Active:          true,
			SystemAccount:   a.System != "",
			AllowedTaxCodes: []string{"GST", "FRE", "BAS Excluded"},
		})
	}
	return out, nil
}

func xeroTax(code string) string {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "fre", "gst free", "gst-free":
		return "EXEMPTEXPENSES"
	case "bas excluded", "basexcluded":
		return "BASEXCLUDED"
	default:
		return "INPUT"
	}
}
