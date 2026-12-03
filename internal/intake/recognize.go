package intake

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"
)

// OCR reads text out of a PDF or image. The default implementation is disabled.
type OCR interface {
	Recognize(ctx context.Context, name string, raw []byte) (string, error)
}

// Disabled refuses PDF and image intake until OCR_HTTP_URL is configured.
type Disabled struct{}

func (Disabled) Recognize(ctx context.Context, name string, raw []byte) (string, error) {
	return "", errors.New("intake: OCR is disabled; set OCR_HTTP_URL to read PDF and image files")
}

// HTTP posts the file bytes to an operator-configured OCR endpoint and reads the text back.
type HTTP struct {
	URL    string
	Client *http.Client
}

func (h HTTP) Recognize(ctx context.Context, name string, raw []byte) (string, error) {
	if strings.TrimSpace(h.URL) == "" {
		return Disabled{}.Recognize(ctx, name, raw)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.URL, bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	client := h.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode >= 300 {
		return "", errors.New("intake: OCR request failed")
	}
	var parsed struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(body, &parsed) == nil && strings.TrimSpace(parsed.Text) != "" {
		return parsed.Text, nil
	}
	if !utf8.Valid(body) {
		return "", errors.New("intake: OCR response was not text")
	}
	return string(body), nil
}

// NeedsOCR reports bytes that must not be treated as an invoice's text.
func NeedsOCR(raw []byte) bool {
	if bytes.HasPrefix(raw, []byte("%PDF")) {
		return true
	}
	if bytes.HasPrefix(raw, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		return true
	}
	if len(raw) >= 3 && raw[0] == 0xff && raw[1] == 0xd8 && raw[2] == 0xff {
		return true
	}
	return !utf8.Valid(raw)
}

// Recognize returns plain text as-is and sends PDF or image bytes to OCR.
func Recognize(ctx context.Context, ocr OCR, name string, raw []byte) (string, error) {
	if !NeedsOCR(raw) {
		return string(raw), nil
	}
	if ocr == nil {
		ocr = Disabled{}
	}
	return ocr.Recognize(ctx, name, raw)
}
