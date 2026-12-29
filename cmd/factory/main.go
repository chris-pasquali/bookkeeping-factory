package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/chris-pasquali/bookkeeping-factory/internal/checks"
	abnconn "github.com/chris-pasquali/bookkeeping-factory/internal/connectors/abn"
	"github.com/chris-pasquali/bookkeeping-factory/internal/connectors/xero"
	"github.com/chris-pasquali/bookkeeping-factory/internal/disclosure"
	"github.com/chris-pasquali/bookkeeping-factory/internal/extract"
	"github.com/chris-pasquali/bookkeeping-factory/internal/gateway"
	"github.com/chris-pasquali/bookkeeping-factory/internal/intake"
	"github.com/chris-pasquali/bookkeeping-factory/internal/pipeline"
	"github.com/chris-pasquali/bookkeeping-factory/internal/playbook"
	"github.com/chris-pasquali/bookkeeping-factory/internal/store"
	"github.com/chris-pasquali/bookkeeping-factory/internal/synth"
	"github.com/chris-pasquali/bookkeeping-factory/internal/tfn"
	"github.com/shopspring/decimal"
)

const defaultClientID = "01JBKFAC000000000000000101"

func main() {
	loadDotEnv(".env")
	if len(os.Args) < 2 {
		fmt.Fprintf(os.Stderr, "usage: factory <serve|load|disclose>\n")
		os.Exit(2)
	}
	switch os.Args[1] {
	case "serve":
		serve(os.Args[2:])
	case "load":
		load(os.Args[2:])
	case "disclose":
		disclose(os.Args[2:])
	default:
		fmt.Fprintf(os.Stderr, "unknown command %s\n", os.Args[1])
		os.Exit(2)
	}
}

type server struct {
	store      store.Store
	ap         *pipeline.AP
	vault      *tfn.Vault
	playbooks  *playbook.Catalog
	apiToken   string
	reviewerID string
	inboxDir   string
	ocr        intake.OCR
}

type storeConsent struct{ s store.Store }

func (c storeConsent) ConsentedProviders(clientID string) ([]string, bool) {
	rev, ok := c.s.ActiveConsent(clientID, time.Now().UTC())
	if !ok {
		return nil, false
	}
	return append([]string{}, rev.Providers...), true
}

func newServer() (*server, error) {
	var st store.Store
	vault := tfn.NewVault(envOr("TFN_VAULT_KEY", "dev-only-change-me-32bytes!!!!!!"))
	if os.Getenv("FACTORY_STORE") == "postgres" {
		url := os.Getenv("DATABASE_URL")
		if url == "" {
			return nil, fmt.Errorf("FACTORY_STORE=postgres requires DATABASE_URL")
		}
		pg, err := store.OpenPostgres(context.Background(), url, envOr("MIGRATIONS_DIR", "migrations"))
		if err != nil {
			return nil, err
		}
		cts, err := pg.LoadCiphertexts(context.Background())
		if err != nil {
			pg.Close()
			return nil, err
		}
		for token, ct := range cts {
			vault.Import(token, ct)
		}
		vault.SetAccessSink(pg)
		st = pg
	} else {
		st = store.NewMemory()
	}
	mirrorPath := envOr("ABN_MIRROR_PATH", "fixtures/abn-mirror/mirror.json")
	mirror, err := abnconn.LoadMirror(mirrorPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: ABN mirror load failed (%v); using empty mirror\n", err)
		mirror = abnconn.NewMirror(nil)
	}
	xeroConn, err := xero.FromEnv()
	if err != nil {
		return nil, err
	}
	gw := gateway.New(localCompleter(), cloudCompleter())
	gw.Consents = storeConsent{st}
	var ocr intake.OCR = intake.Disabled{}
	if u := strings.TrimSpace(os.Getenv("OCR_HTTP_URL")); u != "" {
		ocr = intake.HTTP{URL: u, Client: http.DefaultClient}
	}
	if err := synth.InstallSupplierMaster(st, vault); err != nil {
		return nil, err
	}
	if err := synth.InstallBASSources(st); err != nil {
		return nil, err
	}
	var threshold decimal.Decimal
	if raw := strings.TrimSpace(os.Getenv("FRAUD_APPROVAL_THRESHOLD")); raw != "" {
		threshold, err = decimal.NewFromString(raw)
		if err != nil {
			return nil, fmt.Errorf("FRAUD_APPROVAL_THRESHOLD: %w", err)
		}
	}
	ap := &pipeline.AP{
		Store:             st,
		Extractor:         extract.FromEnv(gw),
		Checks:            checks.NewEngine(),
		ABN:               &abnconn.LiveClient{GUID: os.Getenv("ABN_LOOKUP_GUID"), BaseURL: os.Getenv("ABN_LOOKUP_BASE_URL"), Fallback: mirror, HTTP: http.DefaultClient},
		Xero:              xeroConn,
		Vault:             vault,
		ReviewerTPB:       os.Getenv("FACTORY_REVIEWER_TPB"),
		ApprovalThreshold: threshold,
	}
	if live, ok := xeroConn.(*xero.Live); ok && live.Authorised() {
		accounts, err := live.SyncAccounts(context.Background())
		if err != nil {
			fmt.Fprintf(os.Stderr, "warning: account sync failed (%v)\n", err)
		} else {
			for _, c := range st.ListClients() {
				if err := st.ReplaceAccounts(c.ID, accounts); err != nil {
					fmt.Fprintf(os.Stderr, "warning: chart for %s: %v\n", c.ID, err)
				}
			}
		}
	}
	books, err := playbook.Load()
	if err != nil {
		return nil, err
	}
	return &server{
		store:      st,
		ap:         ap,
		vault:      vault,
		playbooks:  books,
		apiToken:   os.Getenv("FACTORY_API_TOKEN"),
		reviewerID: envOr("FACTORY_REVIEWER_ID", "operator"),
		inboxDir:   envOr("FACTORY_INBOX_DIR", "data/inbox"),
		ocr:        ocr,
	}, nil
}

func (s *server) playNow() time.Time {
	return time.Now().UTC()
}

func localCompleter() gateway.Completer {
	if c := completerFromEnv("LOCAL_LLM_BASE_URL", "LOCAL_LLM_API_KEY"); c != nil {
		return c
	}
	return gateway.StaticCompleter{Text: `{"supplier_name":"stub"}`}
}

func cloudCompleter() gateway.Completer {
	return completerFromEnv("AU_CLOUD_LLM_BASE_URL", "AU_CLOUD_LLM_API_KEY")
}

func completerFromEnv(baseKey, keyKey string) gateway.Completer {
	base := strings.TrimSpace(os.Getenv(baseKey))
	key := strings.TrimSpace(os.Getenv(keyKey))
	if base == "" || key == "" {
		return nil
	}
	return gateway.HTTPCompleter{BaseURL: base, APIKey: key, HTTP: http.DefaultClient}
}

func serve(args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", envOr("FACTORY_HTTP_ADDR", ":8080"), "listen address")
	seed := fs.String("seed-fixtures", "", "directory of .txt/.pdf invoices to ingest at startup")
	_ = fs.Parse(args)

	s, err := newServer()
	if err != nil {
		fmt.Fprintf(os.Stderr, "serve: %v\n", err)
		os.Exit(1)
	}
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
	mux.HandleFunc("/api/playbooks", s.handlePlaybooks)
	mux.HandleFunc("/api/playbooks/", s.handlePlaybook)
	mux.HandleFunc("/api/bas", s.handleBAS)
	mux.HandleFunc("/api/bas/", s.handleBAS)
	return withCORS(withAuth(s.apiToken, mux))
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
		fields := map[string]any{"client_id": plan.ClientID, "path": plan.Path}
		if intake.NeedsOCR(b) {
			fields["content_base64"] = base64.StdEncoding.EncodeToString(b)
		} else {
			fields["text"] = string(b)
		}
		payload, _ := json.Marshal(fields)
		req, err := http.NewRequest(http.MethodPost, *api+"/api/ingest", strings.NewReader(string(payload)))
		if err != nil {
			fmt.Fprintf(os.Stderr, "ingest %s: %v\n", plan.Path, err)
			failed++
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		if token := os.Getenv("FACTORY_API_TOKEN"); token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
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
	allowed := map[string]bool{
		"http://127.0.0.1:3000": true,
		"http://localhost:3000": true,
	}
	if extra := os.Getenv("CONSOLE_ORIGIN"); extra != "" {
		for _, origin := range strings.Fields(extra) {
			if origin != "*" {
				allowed[origin] = true
			}
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if allowed[origin] {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
		}
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func withAuth(token string, next http.Handler) http.Handler {
	if token == "" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" || r.Method == http.MethodOptions {
			next.ServeHTTP(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, "unauthorised", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *server) reviewer(given string) string {
	if s.apiToken != "" {
		return s.reviewerID
	}
	if strings.TrimSpace(given) != "" {
		return given
	}
	return "operator"
}

func disclose(args []string) {
	fs := flag.NewFlagSet("disclose", flag.ExitOnError)
	out := fs.String("o", "docs/app-1.7-disclosure.md", "where to write the disclosure")
	_ = fs.Parse(args)
	body := disclosure.Markdown(disclosure.Config{
		AgentName: os.Getenv("REGISTERED_AGENT_NAME"),
		AgentTPB:  os.Getenv("REGISTERED_AGENT_TPB"),
	})
	if err := os.WriteFile(*out, []byte(body), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "disclose: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("wrote %s\n", *out)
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
