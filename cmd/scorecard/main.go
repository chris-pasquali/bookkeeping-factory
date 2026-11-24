package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/chris-pasquali/bookkeeping-factory/internal/scorecard"
)

func main() {
	dir := flag.String("fixtures", "fixtures/invoices", "synthetic invoice directory")
	out := flag.String("out", "fixtures/invoices/scorecard.json", "JSON report path")
	flag.Parse()

	rep, err := scorecard.Run(*dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "scorecard: %v\n", err)
		os.Exit(1)
	}
	fmt.Print(scorecard.FormatHuman(rep))
	b, _ := json.MarshalIndent(rep, "", "  ")
	if err := os.WriteFile(*out, b, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "write report: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("wrote %s\n", *out)
	if !rep.Pass {
		os.Exit(2)
	}
}
