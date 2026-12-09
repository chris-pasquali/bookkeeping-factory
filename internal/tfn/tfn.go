package tfn

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// Token prefixes for opaque secrets. The value after the colon is a keyed HMAC,
// not a hash of the plaintext, so it cannot be reversed by enumerating TFNs.
const (
	TokenPrefix = "tfn:"
	BSBPrefix   = "bsb:"
	AcctPrefix  = "acct:"
)

// Separators that appear in real invoices and PDF text. Newlines are absent on
// purpose: a digit run must not cross a line break.
const tfnSep = "[ \u00a0\\-.\u2013\u2014/]*"

// tfnCandidate matches 8–11 digits with those separators. Longer runs (ABNs)
// are consumed whole and then rejected, so a 9-digit window is never sliced
// out of an 11-digit ABN.
var tfnCandidate = regexp.MustCompile(`\d(?:` + tfnSep + `\d){7,10}`)

var bsbLabeled = regexp.MustCompile(`(?i)\b(?:bsb|b\.s\.b\.)\b[:\s]*(\d{3}[\s\-]\d{3}|\d{6})\b`)
var acctLabeled = regexp.MustCompile(`(?i)\b(?:bank account|account(?:\s+(?:no|number))?|a/c|acc)\b[:\s#]*(\d(?:[\d\s\-]{4,12})\d)\b`)

var isoDate = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
var auDate = regexp.MustCompile(`^\d{2}[./\-]\d{2}[./\-]\d{4}$`)
var tokenRE = regexp.MustCompile(`(?:tfn|bsb|acct):[a-f0-9]+`)

// Access is one reveal or store of a vaulted secret.
type Access struct {
	Token    string
	Kind     string
	Accessor string
	Purpose  string
	At       time.Time
}

// AccessSink persists vault access. Nil means the in-memory log only.
type AccessSink interface {
	RecordSensitiveAccess(token, accessor, purpose string) error
}

// CipherStore persists the encrypted secret so a later process can reveal it.
type CipherStore interface {
	StoreCiphertext(token string, ciphertext []byte, keyID string) error
}

// Vault holds secrets encrypted at rest. Tokens are HMAC-SHA256 under the vault key.
type Vault struct {
	mu      sync.RWMutex
	entries map[string][]byte
	access  []Access
	key     []byte
	keyID   string
	sink    AccessSink
}

func NewVault(keyMaterial string) *Vault {
	sum := sha256.Sum256([]byte(keyMaterial))
	return &Vault{
		entries: map[string][]byte{},
		key:     sum[:],
		keyID:   "local-hmac-sha256",
	}
}

func (v *Vault) KeyID() string { return v.keyID }

func (v *Vault) SetAccessSink(sink AccessSink) {
	v.mu.Lock()
	v.sink = sink
	v.mu.Unlock()
}

// Put stores plaintext under a keyed token. kind is "tfn", "bsb", or "acct".
func (v *Vault) Put(kind, plaintext string) (string, error) {
	if kind != "tfn" && kind != "bsb" && kind != "acct" {
		return "", fmt.Errorf("tfn: unknown secret kind %q", kind)
	}
	ct, err := v.encrypt([]byte(plaintext))
	if err != nil {
		return "", err
	}
	token := v.tokenFor(kind, plaintext)
	v.mu.Lock()
	v.entries[token] = ct
	sink := v.sink
	keyID := v.keyID
	v.mu.Unlock()
	if cs, ok := sink.(CipherStore); ok {
		if err := cs.StoreCiphertext(token, ct, keyID); err != nil {
			return "", err
		}
	}
	v.record(token, kind, "system", "store")
	return token, nil
}

// Import installs ciphertext that was stored earlier. It does not write an access log.
func (v *Vault) Import(token string, ciphertext []byte) {
	v.mu.Lock()
	v.entries[token] = append([]byte(nil), ciphertext...)
	v.mu.Unlock()
}

// Reveal decrypts a token and writes an access-log entry.
func (v *Vault) Reveal(token, accessor, purpose string) (string, bool) {
	v.mu.RLock()
	ct, ok := v.entries[token]
	v.mu.RUnlock()
	if !ok {
		return "", false
	}
	pt, err := v.decrypt(ct)
	if err != nil {
		return "", false
	}
	kind := "tfn"
	switch {
	case strings.HasPrefix(token, BSBPrefix):
		kind = "bsb"
	case strings.HasPrefix(token, AcctPrefix):
		kind = "acct"
	}
	if accessor == "" {
		accessor = "system"
	}
	if purpose == "" {
		purpose = "reveal"
	}
	v.record(token, kind, accessor, purpose)
	return string(pt), true
}

func (v *Vault) Get(token string) (string, bool) {
	return v.Reveal(token, "system", "reveal")
}

func (v *Vault) AccessLog() []Access {
	v.mu.RLock()
	defer v.mu.RUnlock()
	out := make([]Access, len(v.access))
	copy(out, v.access)
	return out
}

func (v *Vault) Tokens() []string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	out := make([]string, 0, len(v.entries))
	for t := range v.entries {
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

func (v *Vault) record(token, kind, accessor, purpose string) {
	entry := Access{Token: token, Kind: kind, Accessor: accessor, Purpose: purpose, At: time.Now().UTC()}
	v.mu.Lock()
	v.access = append(v.access, entry)
	sink := v.sink
	v.mu.Unlock()
	if sink != nil {
		_ = sink.RecordSensitiveAccess(token, accessor, purpose)
	}
}

func (v *Vault) tokenFor(kind, plaintext string) string {
	mac := hmac.New(sha256.New, v.key)
	_, _ = mac.Write([]byte(kind))
	_, _ = mac.Write([]byte{0})
	_, _ = mac.Write([]byte(plaintext))
	sum := mac.Sum(nil)
	prefix := TokenPrefix
	switch kind {
	case "bsb":
		prefix = BSBPrefix
	case "acct":
		prefix = AcctPrefix
	}
	return prefix + hex.EncodeToString(sum[:16])
}

func (v *Vault) encrypt(pt []byte) ([]byte, error) {
	block, err := aes.NewCipher(v.key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	return gcm.Seal(nonce, nonce, pt, nil), nil
}

func (v *Vault) decrypt(ct []byte) ([]byte, error) {
	block, err := aes.NewCipher(v.key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(ct) < gcm.NonceSize() {
		return nil, fmt.Errorf("ciphertext too short")
	}
	nonce, raw := ct[:gcm.NonceSize()], ct[gcm.NonceSize():]
	return gcm.Open(nil, nonce, raw, nil)
}

// ValidTFN checks the ATO modulus for 8- or 9-digit numbers.
// All-zero values pass the modulus and are rejected.
func ValidTFN(raw string) bool {
	digits := digitsOnly(raw)
	if allZero(digits) {
		return false
	}
	switch len(digits) {
	case 8:
		return checkTFN8(digits)
	case 9:
		return checkTFN9(digits)
	default:
		return false
	}
}

func digitsOnly(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func allZero(d string) bool {
	if d == "" {
		return false
	}
	for _, r := range d {
		if r != '0' {
			return false
		}
	}
	return true
}

var weights9 = []int{1, 4, 3, 7, 5, 8, 6, 9, 10}
var weights8 = []int{10, 7, 8, 4, 6, 3, 5, 1}

func checkTFN9(d string) bool {
	sum := 0
	for i, w := range weights9 {
		n, _ := strconv.Atoi(string(d[i]))
		sum += n * w
	}
	return sum%11 == 0
}

func checkTFN8(d string) bool {
	sum := 0
	for i, w := range weights8 {
		n, _ := strconv.Atoi(string(d[i]))
		sum += n * w
	}
	return sum%11 == 0
}

type span struct {
	start  int
	end    int
	kind   string
	secret string
}

// FindTFNs returns the distinct valid TFN digit strings in text.
func FindTFNs(text string) []string {
	var found []string
	seen := map[string]bool{}
	for _, sp := range tfnSpans(text) {
		if !seen[sp.secret] {
			seen[sp.secret] = true
			found = append(found, sp.secret)
		}
	}
	return found
}

func tfnSpans(text string) []span {
	var out []span
	for _, loc := range tfnCandidate.FindAllStringIndex(text, -1) {
		raw := text[loc[0]:loc[1]]
		if hexBounded(text, loc[0], loc[1]) || isDateText(raw) {
			continue
		}
		d := digitsOnly(raw)
		if len(d) != 8 && len(d) != 9 {
			continue
		}
		if looksLikeCompactDate(d) || allZero(d) {
			continue
		}
		if !ValidTFN(d) {
			continue
		}
		out = append(out, span{start: loc[0], end: loc[1], kind: "tfn", secret: d})
	}
	return out
}

func bankSpans(text string) []span {
	var out []span
	for _, m := range bsbLabeled.FindAllStringSubmatchIndex(text, -1) {
		// submatch 1 is the number.
		if len(m) < 4 {
			continue
		}
		raw := text[m[2]:m[3]]
		d := digitsOnly(raw)
		if len(d) != 6 || allZero(d) {
			continue
		}
		out = append(out, span{start: m[2], end: m[3], kind: "bsb", secret: d})
	}
	for _, m := range acctLabeled.FindAllStringSubmatchIndex(text, -1) {
		if len(m) < 4 {
			continue
		}
		raw := text[m[2]:m[3]]
		d := digitsOnly(raw)
		if len(d) < 6 || len(d) > 10 || allZero(d) {
			continue
		}
		out = append(out, span{start: m[2], end: m[3], kind: "acct", secret: d})
	}
	return out
}

// hexBounded reports a digit run sitting inside a hex digest. SHA-256 text
// often contains 8 or 9 decimal digits between a-f letters; those are not TFNs.
func hexBounded(text string, start, end int) bool {
	if start > 0 {
		r, size := utf8.DecodeLastRuneInString(text[:start])
		if size == 1 && isHexLetter(byte(r)) {
			return true
		}
	}
	if end < len(text) {
		r, size := utf8.DecodeRuneInString(text[end:])
		if size == 1 && isHexLetter(byte(r)) {
			return true
		}
	}
	return false
}

func isHexLetter(b byte) bool {
	return (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

func isDateText(raw string) bool {
	s := strings.TrimSpace(raw)
	s = strings.Map(func(r rune) rune {
		switch r {
		case '\u00a0':
			return ' '
		case '\u2013', '\u2014':
			return '-'
		default:
			return r
		}
	}, s)
	s = strings.TrimSpace(s)
	if isoDate.MatchString(s) {
		_, err := time.Parse("2006-01-02", s)
		return err == nil
	}
	if auDate.MatchString(s) {
		norm := strings.NewReplacer(".", "-", "/", "-").Replace(s)
		_, err := time.Parse("02-01-2006", norm)
		return err == nil
	}
	return false
}

func looksLikeCompactDate(d string) bool {
	if len(d) != 8 {
		return false
	}
	y := d[0:4]
	if y < "1900" || y > "2100" {
		return false
	}
	mo := d[4:6]
	day := d[6:8]
	if mo < "01" || mo > "12" || day < "01" || day > "31" {
		return false
	}
	_, err := time.Parse("20060102", d)
	return err == nil
}

// ContainsTFN reports whether text includes a valid TFN.
func ContainsTFN(text string) bool {
	return len(FindTFNs(text)) > 0
}

// TokeniseResult is the redacted text plus the tokens that replaced secrets.
type TokeniseResult struct {
	Text     string
	Tokens   []string
	Replaced int
}

// Tokenise replaces every TFN span the detector found, plus labelled BSB and
// bank-account numbers, with keyed vault tokens.
func Tokenise(text string, vault *Vault) (TokeniseResult, error) {
	if vault == nil {
		return TokeniseResult{}, fmt.Errorf("tfn: vault is required")
	}
	hits := append(tfnSpans(text), bankSpans(text)...)
	hits = dropOverlaps(hits)
	if len(hits) == 0 {
		return TokeniseResult{Text: text}, nil
	}
	sort.Slice(hits, func(i, j int) bool { return hits[i].start > hits[j].start })
	out := text
	tokens := make([]string, 0, len(hits))
	seen := map[string]bool{}
	for _, h := range hits {
		tok, err := vault.Put(h.kind, h.secret)
		if err != nil {
			return TokeniseResult{}, err
		}
		if !seen[tok] {
			seen[tok] = true
			tokens = append(tokens, tok)
		}
		out = out[:h.start] + tok + out[h.end:]
	}
	// tokens were collected from the end of the string; present them in text order.
	sort.SliceStable(tokens, func(i, j int) bool { return strings.Index(out, tokens[i]) < strings.Index(out, tokens[j]) })
	return TokeniseResult{Text: out, Tokens: tokens, Replaced: len(hits)}, nil
}

func dropOverlaps(hits []span) []span {
	if len(hits) < 2 {
		return hits
	}
	sort.Slice(hits, func(i, j int) bool { return hits[i].start < hits[j].start })
	out := []span{hits[0]}
	for _, h := range hits[1:] {
		prev := out[len(out)-1]
		if h.start < prev.end {
			// Prefer a labelled bank span over a TFN-shaped account number.
			if prev.kind == "tfn" && h.kind != "tfn" {
				out[len(out)-1] = h
			}
			continue
		}
		out = append(out, h)
	}
	return out
}

// ScanForLeaks searches haystacks for plaintext TFNs outside vault tokens.
func ScanForLeaks(texts []string) []string {
	var leaks []string
	for _, t := range texts {
		cleaned := tokenRE.ReplaceAllString(t, "")
		for _, hit := range FindTFNs(cleaned) {
			leaks = append(leaks, hit)
		}
	}
	return leaks
}

// ExtractBankTokens returns the first BSB token and the first account token in text.
// The values are vault tokens, not the account numbers.
func ExtractBankTokens(text string) (bsb, acct string) {
	for _, m := range tokenRE.FindAllString(text, -1) {
		switch {
		case bsb == "" && strings.HasPrefix(m, BSBPrefix):
			bsb = m
		case acct == "" && strings.HasPrefix(m, AcctPrefix):
			acct = m
		}
	}
	return bsb, acct
}

// PlaintextBank reports labelled BSB or account numbers still in text.
func PlaintextBank(text string) bool {
	cleaned := tokenRE.ReplaceAllString(text, "")
	return len(bankSpans(cleaned)) > 0
}
