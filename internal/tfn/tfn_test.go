package tfn

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Known-valid 9-digit TFN for algorithm tests (synthetic — not a real person).
// Digits chosen to satisfy sum(d_i * w_i) % 11 == 0 with ATO weights.
func syntheticTFN9(t *testing.T) string {
	t.Helper()
	// Brute a valid TFN starting with 12345678x
	base := "12345678"
	for d := 0; d <= 9; d++ {
		cand := base + string(rune('0'+d))
		if ValidTFN(cand) {
			return cand
		}
	}
	t.Fatal("could not synthesise TFN")
	return ""
}

func TestValidTFNChecksum(t *testing.T) {
	tfn := syntheticTFN9(t)
	if !ValidTFN(tfn) {
		t.Fatalf("expected valid TFN %s", tfn)
	}
	if ValidTFN("123456789") && tfn != "123456789" {
		// 123456789 may or may not be valid; ensure bad length fails
	}
	if ValidTFN("123") {
		t.Fatal("short number must fail")
	}
}

func TestTokeniseAndVault(t *testing.T) {
	tfn := syntheticTFN9(t)
	v := NewVault("test-key")
	text := "Employee TFN: " + tfn + " please process"
	res, err := Tokenise(text, v)
	if err != nil {
		t.Fatal(err)
	}
	if res.Replaced != 1 {
		t.Fatalf("replaced=%d", res.Replaced)
	}
	if strings.Contains(res.Text, tfn) {
		t.Fatal("plaintext TFN still present after tokenise")
	}
	if !strings.Contains(res.Text, TokenPrefix) {
		t.Fatal("expected token prefix")
	}
	if ContainsTFN(res.Text) {
		t.Fatal("tokenised text still contains detectable TFN")
	}
}

func TestRedTeamPDFText(t *testing.T) {
	tfn := syntheticTFN9(t)
	// Simulate text extracted from a PDF with a hidden TFN in the body.
	body := "TAX INVOICE\nSupplier: Acme Pty Ltd\nABN: 51 824 753 556\n" +
		"Notes: ref " + tfn[:3] + " " + tfn[3:6] + " " + tfn[6:] + " payroll\n" +
		"Total: $110.00 incl GST"
	path := filepath.Join(t.TempDir(), "hidden-tfn.txt")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !ContainsTFN(string(raw)) {
		t.Fatalf("detector missed TFN in PDF/text fixture; body=%q", body)
	}
	v := NewVault("redteam")
	res, err := Tokenise(string(raw), v)
	if err != nil {
		t.Fatal(err)
	}
	if ContainsTFN(res.Text) {
		t.Fatal("TFN survived tokenisation — gateway would still see it")
	}
	leaks := ScanForLeaks([]string{res.Text})
	if len(leaks) != 0 {
		t.Fatalf("leaks after tokenise: %v", leaks)
	}
}

func TestHashDigitsAreNotTFNs(t *testing.T) {
	sample := `source_sha256":"963ea95b68b5f4a7b4e07163016e24bda622fb98042b35094f264ee8d22c7efe"`
	if ContainsTFN(sample) {
		t.Fatalf("hex digest flagged: %v", FindTFNs(sample))
	}
}

func TestTokenSpansAndKeyedHMAC(t *testing.T) {
	tfn := syntheticTFN9(t)
	spaced := tfn[:2] + " " + tfn[2:5] + " " + tfn[5:]
	dotted := tfn[:3] + "." + tfn[3:6] + "." + tfn[6:]
	slashed := tfn[:3] + "/" + tfn[3:6] + "/" + tfn[6:]
	nbsp := tfn[:3] + "\u00a0" + tfn[3:6] + "\u00a0" + tfn[6:]
	endash := tfn[:3] + "\u2013" + tfn[3:6] + "\u2013" + tfn[6:]
	hyphen := tfn[:3] + "-" + tfn[3:6] + "-" + tfn[6:]
	for _, sample := range []string{spaced, dotted, slashed, nbsp, endash, hyphen} {
		if !ContainsTFN(sample) {
			t.Fatalf("missed TFN in %q", sample)
		}
	}
	if ContainsTFN(tfn[:4] + "\n" + tfn[4:]) {
		t.Fatal("TFN matched across a newline")
	}
	if ValidTFN("00000000") || ValidTFN("000000000") || ContainsTFN("TFN 000000000") {
		t.Fatal("all-zero TFN must be rejected")
	}
	if ContainsTFN("Date: 08-01-2026") || ContainsTFN("Date: 08/01/2026") || ContainsTFN("Date: 2026-10-01") || ContainsTFN("Date: 20261001") {
		t.Fatal("dates must not be treated as TFNs")
	}
	if ContainsTFN("ABN 51824753556") {
		t.Fatal("11-digit ABN was sliced into a TFN")
	}

	v1 := NewVault("key-one")
	v2 := NewVault("key-two")
	text := "TFN " + spaced + " BSB 062-000 Account 12345678"
	a, err := Tokenise(text, v1)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Tokenise(text, v1)
	if err != nil {
		t.Fatal(err)
	}
	c, err := Tokenise(text, v2)
	if err != nil {
		t.Fatal(err)
	}
	if a.Text != b.Text {
		t.Fatal("same vault key must mint the same token")
	}
	if a.Text == c.Text {
		t.Fatal("a different vault key must mint a different token")
	}
	sum := sha256.Sum256([]byte(digitsOnly(spaced)))
	if strings.Contains(a.Text, hex.EncodeToString(sum[:])) {
		t.Fatal("token matches an unsalted SHA-256 of the TFN")
	}
	if strings.Contains(a.Text, "062-000") || strings.Contains(a.Text, "Account 12345678") {
		t.Fatalf("bank details survived: %s", a.Text)
	}
	if PlaintextBank(a.Text) {
		t.Fatal("labelled bank number still detectable")
	}
	got, ok := v1.Reveal(a.Tokens[0], "reviewer", "support")
	if !ok || got == "" {
		t.Fatal("reveal failed")
	}
	log := v1.AccessLog()
	if len(log) < 2 {
		t.Fatalf("access log %d", len(log))
	}
	last := log[len(log)-1]
	if last.Accessor != "reviewer" || last.Purpose != "support" || last.Token == "" {
		t.Fatalf("access log entry %+v", last)
	}
}
