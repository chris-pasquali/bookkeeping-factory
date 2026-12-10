package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/chris-pasquali/bookkeeping-factory/internal/eval"
)

func main() {
	dir := flag.String("dir", "fixtures/golden/v1", "versioned golden set")
	local := flag.String("local", "fixtures/golden/local", "optional redacted invoices, not gated")
	timings := flag.String("timings", "", "console timing JSON (array of {id, seconds}); omit to leave review time unmeasured")
	out := flag.String("out", "", "JSON report path (default: <dir>/eval-report.json)")
	render := flag.Bool("render", false, "write PDF and PNG renderings of the document text and exit")
	flag.Parse()

	loadDotEnv(".env")

	if *render {
		n, err := eval.RenderDir(*dir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "eval render: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("rendered %d golden invoices in %s\n", n, *dir)
		return
	}

	reportPath := *out
	if reportPath == "" {
		reportPath = strings.TrimRight(*dir, "/") + "/eval-report.json"
	}

	opts := eval.Options{
		Dir:      *dir,
		LocalDir: *local,
		Timings:  *timings,
	}
	if ex, name, ok := eval.LLMFromEnv(); ok {
		opts.LLM = ex
		opts.LLMName = name
		opts.GateLLM = os.Getenv("EVAL_LLM_GATE") == "1"
		opts.LLMFloor = 0.90
	}

	rep, err := eval.Run(opts)
	if err != nil {
		fmt.Fprintf(os.Stderr, "eval: %v\n", err)
		os.Exit(1)
	}
	fmt.Print(eval.FormatHuman(rep))
	b, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "eval: %v\n", err)
		os.Exit(1)
	}
	if err := os.WriteFile(reportPath, append(b, '\n'), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "eval: write report: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("wrote %s\n", reportPath)
	if !rep.Pass {
		os.Exit(2)
	}
}

func loadDotEnv(path string) {
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)
		if len(val) >= 2 {
			if (val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'') {
				val = val[1 : len(val)-1]
			}
		}
		if _, exists := os.LookupEnv(key); exists {
			continue
		}
		_ = os.Setenv(key, val)
	}
}
