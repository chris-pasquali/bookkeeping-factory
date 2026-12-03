package disclosure

import (
	"os"
	"strings"
	"testing"
)

func TestDisclosurePhrases(t *testing.T) {
	body := Markdown(Config{})
	for _, phrase := range []string{
		"APP 1.7",
		"Personal information",
		"made solely by a program",
		"None.",
		"substantially supports",
		"not yet been appointed",
		"ap_extraction",
		"gst_review",
		"bas_prep",
	} {
		if !strings.Contains(body, phrase) {
			t.Fatalf("missing %q", phrase)
		}
	}
	if strings.Contains(body, "made solely by a program.\n\nThe factory") {
		t.Fatal("disclosure claims a solely automated decision")
	}
	named := Markdown(Config{AgentName: "Example Practice", AgentTPB: "12345678"})
	if !strings.Contains(named, "Example Practice") || !strings.Contains(named, "TPB 12345678") {
		t.Fatalf("%s", named)
	}
	onDisk, err := os.ReadFile("../../docs/app-1.7-disclosure.md")
	if err != nil {
		t.Fatal(err)
	}
	if string(onDisk) != Markdown(Config{}) {
		t.Fatal("docs/app-1.7-disclosure.md is stale; run factory disclose")
	}
}
