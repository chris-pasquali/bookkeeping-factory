package bas

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"html"
	"strings"

	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
)

const exportBanner = "Lodgement-ready BAS workpaper. Not lodged with the ATO. The factory does not lodge, pay, or finalise."

// Pack is the exportable workpaper.
type Pack struct {
	Banner     string                    `json:"banner"`
	Assembly   Assembly                  `json:"assembly"`
	Readiness  Readiness                 `json:"readiness"`
	Workflow   domain.BASWorkflow        `json:"workflow"`
	Provenance []domain.ProvenanceRecord `json:"provenance"`
}

// ExportJSON returns the workpaper as JSON.
func ExportJSON(pack Pack) ([]byte, error) {
	pack.Banner = exportBanner
	return json.MarshalIndent(pack, "", "  ")
}

// ExportCSV returns an accountant-friendly CSV of labels and contributions.
func ExportCSV(pack Pack) (string, error) {
	var b strings.Builder
	w := csv.NewWriter(&b)
	_ = w.Write([]string{"banner", exportBanner})
	_ = w.Write([]string{"client_id", pack.Assembly.ClientID, "period_id", pack.Assembly.PeriodID, "gst_basis", pack.Assembly.GSTBasis, "state", pack.Workflow.State})
	_ = w.Write([]string{"label", "name", "exact", "exact_cents", "whole_dollars", "variance_cents"})
	for _, label := range pack.Assembly.Labels {
		_ = w.Write([]string{label.ID, label.Name, label.Exact, fmt.Sprintf("%d", label.ExactCents), fmt.Sprintf("%d", label.WholeDollars), fmt.Sprintf("%d", label.VarianceCents)})
	}
	_ = w.Write([]string{})
	_ = w.Write([]string{"label", "doc_id", "kind", "number", "party", "tax_code", "date", "total", "gst", "included", "reason"})
	for _, label := range pack.Assembly.Labels {
		der, ok := pack.Assembly.Derivations[label.ID]
		if !ok {
			continue
		}
		for _, c := range der.Contributions {
			included := "no"
			if c.Included {
				included = "yes"
			}
			_ = w.Write([]string{label.ID, c.DocID, c.Kind, c.Number, c.Party, c.TaxCode, c.Date, c.Total, c.GST, included, c.Reason})
		}
	}
	w.Flush()
	return b.String(), w.Error()
}

// ExportHTML returns a printable workpaper summary.
func ExportHTML(pack Pack) string {
	var b strings.Builder
	b.WriteString("<!DOCTYPE html><html lang=\"en-AU\"><head><meta charset=\"utf-8\"><title>BAS workpaper</title></head><body>")
	fmt.Fprintf(&b, "<h1>BAS workpaper</h1><p><strong>%s</strong></p>", html.EscapeString(exportBanner))
	fmt.Fprintf(&b, "<p>%s · %s · %s basis · state %s</p>", html.EscapeString(pack.Assembly.ClientName), html.EscapeString(pack.Assembly.PeriodLabel), html.EscapeString(pack.Assembly.GSTBasis), html.EscapeString(pack.Workflow.State))
	b.WriteString("<table border=\"1\" cellpadding=\"4\"><tr><th>Label</th><th>Name</th><th>Exact</th><th>Whole dollars</th><th>Variance cents</th></tr>")
	for _, label := range pack.Assembly.Labels {
		fmt.Fprintf(&b, "<tr><td>%s</td><td>%s</td><td>%s</td><td>%d</td><td>%d</td></tr>",
			html.EscapeString(label.ID), html.EscapeString(label.Name), html.EscapeString(label.Exact), label.WholeDollars, label.VarianceCents)
	}
	b.WriteString("</table><h2>Readiness</h2><ul>")
	for _, f := range pack.Readiness.Findings {
		fmt.Fprintf(&b, "<li>%s · %s · %s</li>", html.EscapeString(f.Severity), html.EscapeString(f.Kind), html.EscapeString(f.Detail))
	}
	b.WriteString("</ul><p>Lodgement was not performed.</p></body></html>")
	return b.String()
}
