package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/chris-pasquali/bookkeeping-factory/internal/extract"
	"github.com/chris-pasquali/bookkeeping-factory/internal/intake"
	"github.com/chris-pasquali/bookkeeping-factory/internal/synth"
)

// shouldLoad reports invoice inputs. Sidecars (.extract.json, .truth.json),
// manifests, and README files are not invoices.
func shouldLoad(name string) bool {
	base := filepath.Base(name)
	if base == "" || strings.HasPrefix(base, ".") {
		return false
	}
	switch strings.ToLower(filepath.Ext(base)) {
	case ".txt", ".pdf":
		return true
	default:
		return false
	}
}

type ingestPlan struct {
	Path     string
	ClientID string
}

func loadPlans(dir, defaultClient string) ([]ingestPlan, int, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, 0, err
	}
	clients, err := readGroundTruthClients(filepath.Join(dir, "ground-truth.json"))
	if err != nil {
		return nil, 0, err
	}
	var plans []ingestPlan
	skipped := 0
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if !shouldLoad(e.Name()) {
			skipped++
			continue
		}
		id := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
		cid := defaultClient
		if c, ok := clients[id]; ok && c != "" {
			cid = c
		}
		plans = append(plans, ingestPlan{
			Path:     filepath.Join(dir, e.Name()),
			ClientID: cid,
		})
	}
	sort.Slice(plans, func(i, j int) bool { return plans[i].Path < plans[j].Path })
	return plans, skipped, nil
}

func readGroundTruthClients(path string) (map[string]string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]string{}, nil
		}
		return nil, err
	}
	var rows []struct {
		FixtureID string `json:"fixture_id"`
		ClientID  string `json:"client_id"`
	}
	if err := json.Unmarshal(b, &rows); err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, row := range rows {
		if row.FixtureID != "" && row.ClientID != "" {
			out[row.FixtureID] = row.ClientID
		}
	}
	return out, nil
}

func (s *server) seedFixtures(dir string) (int, int, error) {
	plans, skipped, err := loadPlans(dir, defaultClientID)
	if err != nil {
		return 0, skipped, err
	}
	loaded := 0
	for _, plan := range plans {
		if plan.ClientID == "" {
			return loaded, skipped, fmt.Errorf("no client_id for %s", plan.Path)
		}
		b, err := os.ReadFile(plan.Path)
		if err != nil {
			return loaded, skipped, err
		}
		text, err := intake.Recognize(context.Background(), s.ocr, plan.Path, b)
		if err != nil {
			return loaded, skipped, err
		}
		if _, err := s.ap.IngestDocument(context.Background(), plan.ClientID, "", extract.Document{
			ClientID: plan.ClientID,
			Path:     plan.Path,
			Text:     text,
			Mime:     mimeFor(plan.Path),
		}); err != nil {
			return loaded, skipped, err
		}
		loaded++
	}
	if err := synth.InstallBASSources(s.store); err != nil {
		return loaded, skipped, err
	}
	return loaded, skipped, nil
}

func mimeFor(path string) string {
	if strings.EqualFold(filepath.Ext(path), ".pdf") {
		return "application/pdf"
	}
	return "text/plain"
}

// readIngestPath reads a file under inbox. Paths that escape the directory are rejected.
func readIngestPath(inbox, path string) ([]byte, error) {
	if strings.TrimSpace(inbox) == "" {
		inbox = "data/inbox"
	}
	if strings.Contains(path, "\x00") {
		return nil, fmt.Errorf("path is outside the inbox")
	}
	root, err := filepath.Abs(inbox)
	if err != nil {
		return nil, err
	}
	cleaned := filepath.Clean(path)
	full := cleaned
	if !filepath.IsAbs(cleaned) {
		full = filepath.Join(root, cleaned)
	}
	full, err = filepath.Abs(full)
	if err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(root, full)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, fmt.Errorf("path is outside the inbox")
	}
	return os.ReadFile(full)
}
