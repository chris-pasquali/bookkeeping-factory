package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/chris-pasquali/bookkeeping-factory/internal/checks"
	abnconn "github.com/chris-pasquali/bookkeeping-factory/internal/connectors/abn"
	"github.com/chris-pasquali/bookkeeping-factory/internal/connectors/xero"
	"github.com/chris-pasquali/bookkeeping-factory/internal/extract"
	"github.com/chris-pasquali/bookkeeping-factory/internal/gateway"
	"github.com/chris-pasquali/bookkeeping-factory/internal/pipeline"
	"github.com/chris-pasquali/bookkeeping-factory/internal/store"
	"github.com/chris-pasquali/bookkeeping-factory/internal/tfn"
)

const defaultClientID = "01JBKFAC000000000000000101"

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
	store store.Store
	ap    *pipeline.AP
	vault *tfn.Vault
}

func newServer() *server {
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
	return &server{store: mem, ap: ap, vault: vault}
}

func serve(args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", envOr("FACTORY_HTTP_ADDR", ":8080"), "listen address")
	seed := fs.String("seed-fixtures", "", "directory of .txt/.pdf invoices to ingest at startup")
	_ = fs.Parse(args)

	s := newServer()
	if *seed != "" {
		n, skipped, err := s.seedFixtures(*seed)
		if err != nil {
			fmt.Fprintf(os.Stderr, "seed: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("seeded %d invoice(s) from %s (%d non-invoice files skipped)\n", n, *seed, skipped)
	}

	fmt.Printf("factory API listening on %s\n", *addr)
	if err := http.ListenAndServe(*addr, s.handler()); err != nil {
		fmt.Fprintf(os.Stderr, "serve: %v\n", err)
		os.Exit(1)
	}
}

func (s *server) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("/api/items", s.handleItems)
	mux.HandleFunc("/api/items/", s.handleItem)
	mux.HandleFunc("/api/approve", s.handleApprove)
	mux.HandleFunc("/api/ingest", s.handleIngest)
	mux.HandleFunc("/api/clients", s.handleClients)
	mux.HandleFunc("/api/accounts", s.handleAccounts)
	mux.HandleFunc("/api/approvals", s.handleApprovals)
	mux.HandleFunc("/api/provenance", s.handleProvenance)
	mux.HandleFunc("/api/staged", s.handleStaged)
	return withCORS(mux)
}

func load(args []string) {
	fs := flag.NewFlagSet("load", flag.ExitOnError)
	dir := fs.String("dir", "data/real-invoices", "directory of invoice files to load")
	clientID := fs.String("client", defaultClientID, "client_id used when the file is not in ground-truth.json")
	api := fs.String("api", envOr("FACTORY_API_URL", "http://127.0.0.1:8080"), "API base")
	_ = fs.Parse(args)

	plans, skipped, err := loadPlans(*dir, *clientID)
	if err != nil {
		fmt.Fprintf(os.Stderr, "load: %v\nPut redacted/real invoices in %s (see README)\n", err, *dir)
		os.Exit(1)
	}
	failed := 0
	for _, plan := range plans {
		b, err := os.ReadFile(plan.Path)
		if err != nil {
			fmt.Fprintf(os.Stderr, "skip %s: %v\n", plan.Path, err)
			failed++
			continue
		}
		payload, _ := json.Marshal(map[string]any{
			"client_id": plan.ClientID,
			"path":      plan.Path,
			"text":      string(b),
		})
		resp, err := http.Post(*api+"/api/ingest", "application/json", strings.NewReader(string(payload)))
		if err != nil {
			fmt.Fprintf(os.Stderr, "ingest %s: %v\n", plan.Path, err)
			failed++
			continue
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		fmt.Printf("%s -> %s %s\n", plan.Path, resp.Status, truncate(string(body), 160))
		if resp.StatusCode >= 300 {
			failed++
		}
	}
	fmt.Printf("loaded %d, skipped %d non-invoice files, failed %d\n", len(plans)-failed, skipped, failed)
	if failed > 0 {
		os.Exit(1)
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	var se *pipeline.HTTPStatusError
	if errors.As(err, &se) {
		http.Error(w, se.Error(), se.Status)
		return
	}
	http.Error(w, err.Error(), http.StatusInternalServerError)
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		w.Header().Set("Access-Control-Allow-Methods", "GET,POST,PATCH,OPTIONS")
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
