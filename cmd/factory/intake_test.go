package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestShouldLoadSkipsSidecars(t *testing.T) {
	yes := []string{"inv-001.txt", "scan.PDF", "nested/invoice.txt"}
	no := []string{"inv-001.extract.json", "inv-001.truth.json", "ground-truth.json", "README.md", "manifest.json", ".hidden.txt"}
	for _, name := range yes {
		if !shouldLoad(name) {
			t.Fatalf("expected to load %s", name)
		}
	}
	for _, name := range no {
		if shouldLoad(name) {
			t.Fatalf("expected to skip sidecar %s", name)
		}
	}
}

func TestLoadPlansUsesGroundTruthClientAndSkipsSidecars(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "inv-001.txt"), []byte("TAX INVOICE\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "inv-001.extract.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("notes"), 0o644); err != nil {
		t.Fatal(err)
	}
	truth := `[{"fixture_id":"inv-001","client_id":"01JBKFAC000000000000000102"}]`
	if err := os.WriteFile(filepath.Join(dir, "ground-truth.json"), []byte(truth), 0o644); err != nil {
		t.Fatal(err)
	}
	plans, skipped, err := loadPlans(dir, defaultClientID)
	if err != nil {
		t.Fatal(err)
	}
	if skipped != 3 {
		t.Fatalf("skipped %d, want 3 (extract, readme, ground-truth)", skipped)
	}
	if len(plans) != 1 {
		t.Fatalf("plans %+v", plans)
	}
	if plans[0].ClientID != "01JBKFAC000000000000000102" {
		t.Fatalf("client %s", plans[0].ClientID)
	}
}
