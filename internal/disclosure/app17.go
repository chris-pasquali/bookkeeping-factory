package disclosure

import (
	"fmt"
	"strings"

	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
)

// Config is the practice identity printed on the APP 1.7 statement.
// An empty agent name is reported as not yet appointed.
type Config struct {
	AgentName string
	AgentTPB  string
}

// Markdown generates the automated-decision disclosure from the case types this
// factory actually runs. A person approves every draft bill, so none of these
// decisions are made solely by a program.
func Markdown(cfg Config) string {
	agent := strings.TrimSpace(cfg.AgentName)
	if agent == "" {
		agent = "A registered tax or BAS agent has not yet been appointed."
	} else if tpb := strings.TrimSpace(cfg.AgentTPB); tpb != "" {
		agent = agent + " (TPB " + tpb + ")"
	}
	var b strings.Builder
	b.WriteString("# APP 1.7 automated decision disclosure\n\n")
	b.WriteString("This statement describes personal information the bookkeeping factory uses, and the decisions a program makes or substantially supports. It is generated from the factory's case types.\n\n")
	b.WriteString("## Registered agent\n\n")
	b.WriteString(agent + "\n\n")
	b.WriteString("## Personal information\n\n")
	b.WriteString("The factory handles supplier and buyer names, ABNs, invoice descriptions, and, when they are printed on a bill, BSB and bank-account numbers. A tax file number that appears on a document is tokenised before it is stored and is not sent to a model. The factory does not lodge activity statements, pay suppliers, or finalise a ledger period.\n\n")
	b.WriteString("## Decisions made solely by a program\n\n")
	b.WriteString("None. No decision that changes a client's ledger, tax position, or a person's rights is made solely by a program.\n\n")
	b.WriteString("## Decisions a program substantially supports\n\n")
	for _, row := range rows() {
		fmt.Fprintf(&b, "- **%s.** %s %s\n", row.kind, row.pi, row.support)
	}
	b.WriteString("\nA person reviews the extracted fields and the check results, and only then can the factory write a draft bill. The program's check verdicts and coding suggestions support that review.\n")
	return b.String()
}

type row struct {
	kind    string
	pi      string
	support string
}

func rows() []row {
	return []row{
		{
			kind:    domain.CaseAPExtraction,
			pi:      "Uses the supplier and buyer details, amounts, and any bank details on the invoice.",
			support: "The program extracts those fields and suggests an account code. A person approves the item before a draft bill is written.",
		},
		{
			kind:    domain.CaseGSTReview,
			pi:      "Uses the same invoice details to test GST, ABN registration, and duplicates.",
			support: "The program calculates the GST and flags failures. A person decides the coding and whether the item proceeds.",
		},
		{
			kind:    domain.CaseBASPrep,
			pi:      "Uses invoice and coding details that would feed a BAS worksheet.",
			support: "The program prepares supporting figures. A person reviews them. The factory does not prepare a lodgement.",
		},
	}
}
