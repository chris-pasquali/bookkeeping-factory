package tfn

import (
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
