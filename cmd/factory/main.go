package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/chris-pasquali/bookkeeping-factory/internal/checks"
	abnconn "github.com/chris-pasquali/bookkeeping-factory/internal/connectors/abn"
	"github.com/chris-pasquali/bookkeeping-factory/internal/connectors/xero"
	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/chris-pasquali/bookkeeping-factory/internal/extract"
	"github.com/chris-pasquali/bookkeeping-factory/internal/gateway"
	"github.com/chris-pasquali/bookkeeping-factory/internal/pipeline"
	"github.com/chris-pasquali/bookkeeping-factory/internal/store"
	"github.com/chris-pasquali/bookkeeping-factory/internal/tfn"
	"github.com/oklog/ulid/v2"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintf(os.Stderr, "usage: factory <serve|load>\n")
		os.Exit(2)
	}
	switch os.Args[1] {
	case "serve":
		serve(os.Args[2:])
	case "load":
		load(os.Args[2:])
	default:
		fmt.Fprintf(os.Stderr, "unknown command %s\n", os.Args[1])
		os.Exit(2)
	}
}

type server struct {
	store *store.Memory
	ap    *pipeline.AP
	vault *tfn.Vault
}

func serve(args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", envOr("FACTORY_HTTP_ADDR", ":8080"), "listen address")
	_ = fs.Parse(args)

	mem := store.NewMemory()
	vault := tfn.NewVault(envOr("TFN_VAULT_KEY", "dev-only-change-me-32bytes!!!!!!"))
	mirrorPath := envOr("ABN_MIRROR_PATH", "fixtures/abn-mirror/mirror.json")
	mirror, err := abnconn.LoadMirror(mirrorPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: ABN mirror load failed (%v); using empty mirror\n", err)
		mirror = abnconn.NewMirror(nil)
	}
	gw := gateway.New(gateway.StaticCompleter{Text: `{"supplier_name":"stub"}`}, nil)
	ap := &pipeline.AP{
		Store:     mem,
		Extractor: extract.FromEnv(gw),
		Checks:    checks.NewEngine(),
		ABN:       &abnconn.LiveClient{GUID: os.Getenv("ABN_LOOKUP_GUID"), Fallback: mirror},
		Xero:      xero.FromEnv(),
		Vault:     vault,
	}
	s := &server{store: mem, ap: ap, vault: vault}

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("/api/items", s.handleItems)
	mux.HandleFunc("/api/items/", s.handleItem)
	mux.HandleFunc("/api/approve", s.handleApprove)
	mux.HandleFunc("/api/ingest", s.handleIngest)
	mux.HandleFunc("/api/clients", s.handleClients)

	fmt.Printf("factory API listening on %s\n", *addr)
	if err := http.ListenAndServe(*addr, withCORS(mux)); err != nil {
		fmt.Fprintf(os.Stderr, "serve: %v\n", err)
		os.Exit(1)
	}
}

func (s *server) handleClients(w http.ResponseWriter, r *http.Request) {
	items := s.store.ListAllItems()
	seen := map[string]bool{}
	var clients []domain.Client
	for _, it := range items {
		if seen[it.ClientID] {
			continue
		}
		seen[it.ClientID] = true
		clients = append(clients, s.store.MustClient(it.ClientID))
	}
	// Always include seeded clients.
	for _, id := range []string{"01JBKFAC000000000000000101", "01JBKFAC000000000000000102"} {
		if !seen[id] {
			clients = append(clients, s.store.MustClient(id))
		}
	}
	writeJSON(w, clients)
}

func (s *server) handleItems(w http.ResponseWriter, r *http.Request) {
	clientID := r.URL.Query().Get("client_id")
	status := r.URL.Query().Get("status")
	writeJSON(w, s.store.ListItems(clientID, status))
}

func (s *server) handleItem(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/items/")
	if id == "" {
		http.NotFound(w, r)
		return
	}
	if r.Method == http.MethodPost && strings.HasSuffix(id, "/timing") {
		itemID := strings.TrimSuffix(id, "/timing")
		itemID = strings.TrimSuffix(itemID, "/")
		var body struct {
			Seconds    float64 `json:"seconds"`
			ReviewerID string  `json:"reviewer_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		if body.ReviewerID == "" {
			body.ReviewerID = "operator"
		}
		if err := s.ap.SimulateReviewTiming(itemID, body.ReviewerID, body.Seconds); err != nil {
			http.Error(w, err.Error(), 404)
			return
		}
		writeJSON(w, map[string]any{"ok": true})
		return
	}
	it, ok := s.store.GetItem(id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, it)
}

func (s *server) handleApprove(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", 405)
		return
	}
	var body struct {
		ClientID   string   `json:"client_id"`
		ItemIDs    []string `json:"item_ids"`
		ApproverID string   `json:"approver_id"`
		Note       string   `json:"note"`
		Attest     bool     `json:"attest"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	if !body.Attest {
		http.Error(w, "attest=true required", 400)
		return
	}
	if body.ApproverID == "" {
		body.ApproverID = "operator"
	}
	approval, err := s.ap.BatchApprove(r.Context(), body.ClientID, body.ApproverID, body.ItemIDs, body.Note)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	writeJSON(w, approval)
}

func (s *server) handleIngest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", 405)
		return
	}
	var body struct {
		ClientID string `json:"client_id"`
		CaseID   string `json:"case_id"`
		Path     string `json:"path"`
		Text     string `json:"text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	if body.CaseID == "" {
		body.CaseID = ulid.Make().String()
	}
	if body.Text == "" && body.Path != "" {
		b, err := os.ReadFile(body.Path)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		body.Text = string(b)
	}
	item, err := s.ap.IngestDocument(r.Context(), body.ClientID, body.CaseID, extract.Document{
		ClientID: body.ClientID,
		Path:     body.Path,
		Text:     body.Text,
	})
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	writeJSON(w, item)
}

func load(args []string) {
	fs := flag.NewFlagSet("load", flag.ExitOnError)
	dir := fs.String("dir", "data/real-invoices", "directory of invoice files to load")
	clientID := fs.String("client", "01JBKFAC000000000000000101", "client_id")
	api := fs.String("api", envOr("FACTORY_API_URL", "http://127.0.0.1:8080"), "API base")
	_ = fs.Parse(args)

	entries, err := os.ReadDir(*dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "load: %v\nPut redacted/real invoices in %s (see README)\n", err, *dir)
		os.Exit(1)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		path := filepath.Join(*dir, name)
		b, err := os.ReadFile(path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "skip %s: %v\n", path, err)
			continue
		}
		payload, _ := json.Marshal(map[string]any{
			"client_id": *clientID,
			"path":      path,
			"text":      string(b),
		})
		resp, err := http.Post(*api+"/api/ingest", "application/json", strings.NewReader(string(payload)))
		if err != nil {
			fmt.Fprintf(os.Stderr, "ingest %s: %v\n", path, err)
			continue
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		fmt.Printf("%s -> %s %s\n", path, resp.Status, truncate(string(body), 120))
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		w.Header().Set("Access-Control-Allow-Methods", "GET,POST,OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(204)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
