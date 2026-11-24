package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/chris-pasquali/bookkeeping-factory/internal/synth"
)

func main() {
	out := flag.String("out", "fixtures/invoices", "output directory")
	count := flag.Int("count", 100, "number of invoices")
	seed := flag.Int64("seed", 42, "RNG seed")
	flag.Parse()

	if err := synth.Generate(synth.Options{Count: *count, Seed: *seed, OutDir: *out}); err != nil {
		fmt.Fprintf(os.Stderr, "generate-fixtures: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("wrote %d synthetic invoices to %s\n", *count, *out)

	// Red-team TFN sample for gateway tests (text stand-in for PDF extract).
	redteam := "fixtures/redteam/hidden-tfn.txt"
	_ = os.MkdirAll("fixtures/redteam", 0o755)
	// Valid TFN synthesised offline in test; here we leave a placeholder note.
	_ = os.WriteFile(redteam, []byte("TAX INVOICE\nSupplier: Acme\nNotes: payroll ref will be injected by tests\n"), 0o644)
}
