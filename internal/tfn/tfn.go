package tfn

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"unicode"
)

// TokenPrefix marks opaque TFN tokens in working stores.
const TokenPrefix = "tfn:"

// digitRun matches a run of digits that may include spaces/hyphens as separators.
// We only accept runs that normalise to exactly 8 or 9 digits (ATO TFN length).
// Sliding windows over longer runs (ABNs, phones, amounts) are intentionally not TFNs.
var digitRun = regexp.MustCompile(`\d(?:[\d\s\-]{6,18})\d`)

// Vault holds plaintext TFNs encrypted at rest (in-memory for Phase 0 tests;
// production uses the tfn_vault table + KMS).
type Vault struct {
	mu      sync.RWMutex
	entries map[string][]byte // token -> ciphertext
	key     []byte
	keyID   string
}

func NewVault(keyMaterial string) *Vault {
	sum := sha256.Sum256([]byte(keyMaterial))
	return &Vault{
		entries: map[string][]byte{},
		key:     sum[:],
		keyID:   "local-sha256",
	}
}

func (v *Vault) KeyID() string { return v.keyID }

func (v *Vault) Put(plaintext string) (token string, err error) {
	ct, err := v.encrypt([]byte(plaintext))
	if err != nil {
		return "", err
	}
	token = TokenPrefix + shortHash(plaintext)
	v.mu.Lock()
	v.entries[token] = ct
	v.mu.Unlock()
	return token, nil
}

func (v *Vault) Get(token string) (string, bool) {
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
	return string(pt), true
}

func (v *Vault) Tokens() []string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	out := make([]string, 0, len(v.entries))
	for t := range v.entries {
		out = append(out, t)
	}
	return out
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

func shortHash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:12])
}

// ValidTFN checks the ATO TFN algorithm for 8- or 9-digit numbers.
func ValidTFN(raw string) bool {
	digits := digitsOnly(raw)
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

var weights9 = []int{1, 4, 3, 7, 5, 8, 6, 9, 10}
var weights8 = []int{10, 7, 8, 4, 6, 3, 5, 1} // legacy 8-digit weights used in tests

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

var isoDate = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// FindTFNs returns every valid TFN substring in text.
// Only digit-runs that normalise to exactly 8 or 9 digits are considered,
// so 11-digit ABNs and longer identifiers cannot produce false TFN hits.
// ISO dates (YYYY-MM-DD) are excluded — they are 8 digits once separators are stripped
// and can collide with the TFN checksum by chance.
func FindTFNs(text string) []string {
	var found []string
	seen := map[string]bool{}
	for _, m := range digitRun.FindAllString(text, -1) {
		trimmed := strings.TrimSpace(m)
		if isoDate.MatchString(trimmed) {
			continue
		}
		d := digitsOnly(m)
		if len(d) != 8 && len(d) != 9 {
			continue
		}
		// Also skip compact YYYYMMDD date shapes (20xx/19xx + month 01-12 + day 01-31).
		if looksLikeCompactDate(d) {
			continue
		}
		if ValidTFN(d) && !seen[d] {
			seen[d] = true
			found = append(found, d)
		}
	}
	return found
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
	if mo < "01" || mo > "12" {
		return false
	}
	if day < "01" || day > "31" {
		return false
	}
	return true
}

// ContainsTFN reports whether text includes a valid TFN.
func ContainsTFN(text string) bool {
	return len(FindTFNs(text)) > 0
}

// Result of tokenisation.
type TokeniseResult struct {
	Text     string
	Tokens   []string
	Replaced int
}

// Tokenise replaces every valid TFN in text with a vault token.
func Tokenise(text string, vault *Vault) (TokeniseResult, error) {
	tfns := FindTFNs(text)
	out := text
	tokens := make([]string, 0, len(tfns))
	for _, tfn := range tfns {
		tok, err := vault.Put(tfn)
		if err != nil {
			return TokeniseResult{}, err
		}
		tokens = append(tokens, tok)
		// Replace digit forms that match this TFN (with optional separators).
		out = replaceTFNForms(out, tfn, tok)
	}
	return TokeniseResult{Text: out, Tokens: tokens, Replaced: len(tokens)}, nil
}

func replaceTFNForms(text, tfn, token string) string {
	// Replace contiguous digit form first.
	text = strings.ReplaceAll(text, tfn, token)
	// Also replace spaced / hyphenated presentations of the same digits.
	patterns := []string{
		formatGrouped(tfn, 3, " "),
		formatGrouped(tfn, 3, "-"),
	}
	for _, p := range patterns {
		if p != tfn {
			text = strings.ReplaceAll(text, p, token)
		}
	}
	return text
}

func formatGrouped(digits string, group int, sep string) string {
	var parts []string
	for i := 0; i < len(digits); i += group {
		end := i + group
		if end > len(digits) {
			end = len(digits)
		}
		parts = append(parts, digits[i:end])
	}
	return strings.Join(parts, sep)
}

// ScanForLeaks searches haystacks for plaintext TFNs (outside vault tokens).
func ScanForLeaks(texts []string) []string {
	var leaks []string
	for _, t := range texts {
		// Strip already-tokenised markers so we don't false-positive on hashes.
		cleaned := regexp.MustCompile(TokenPrefix+`[a-f0-9]+`).ReplaceAllString(t, "")
		for _, hit := range FindTFNs(cleaned) {
			leaks = append(leaks, hit)
		}
	}
	return leaks
}
