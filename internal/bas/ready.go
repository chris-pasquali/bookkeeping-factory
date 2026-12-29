package bas

import (
	"fmt"
	"strings"
	"time"

	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/shopspring/decimal"
)

const (
	SeverityBlock = "block"
	SeverityWarn  = "warn"

	FindingPending    = "pending_unreviewed"
	FindingFraud      = "fraud_blocked"
	FindingABN        = "gst_claim_abn"
	FindingZeroGST    = "gst_on_zero_rated"
	FindingCutoff     = "out_of_period_cutoff"
	FindingPlaybook   = "playbook_incomplete"
	FindingVariance   = "period_variance"
	FindingCashUnpaid = "cash_unpaid"
)

var claimThreshold = decimal.RequireFromString("82.50")

// Finding is one readiness blocker or warning.
type Finding struct {
	ID       string   `json:"id"`
	Kind     string   `json:"kind"`
	Severity string   `json:"severity"`
	Detail   string   `json:"detail"`
	DocIDs   []string `json:"doc_ids,omitempty"`
}

// Readiness is the pre-BAS checklist.
type Readiness struct {
	Findings []Finding `json:"findings"`
	Blockers int       `json:"blockers"`
	Warnings int       `json:"warnings"`
	Ready    bool      `json:"ready"`
}

// PlaybookGate reports whether the period rule-out walk is complete.
type PlaybookGate struct {
	Complete bool
	Detail   string
}

// CheckReadiness flags blockers and warnings for a BAS period.
func CheckReadiness(src Source, current, previous Assembly, gate PlaybookGate) Readiness {
	basis := src.Basis
	if basis == "" {
		basis = src.Client.GSTBasis
	}
	if basis != domain.GSTBasisCash {
		basis = domain.GSTBasisAccrual
	}
	var findings []Finding

	var pending, fraud, cutoff, unpaid []string
	for _, item := range src.Items {
		if item.ClientID != src.Client.ID || item.Status == "rejected" {
			continue
		}
		pay := ""
		if src.Payments != nil {
			pay = src.Payments[item.ID]
		}
		_, inPeriod, _, _ := attribute(basis, item.Extraction.IssueDate, pay, src.Period)
		if inPeriod {
			switch item.Status {
			case "pending_review":
				pending = append(pending, item.ID)
			case "blocked":
				if fraudBlocked(item) {
					fraud = append(fraud, item.ID)
				} else {
					pending = append(pending, item.ID)
				}
			}
			if gstOnZeroRated(item.Extraction.TaxCode, item.Extraction.GSTAmount) {
				findings = append(findings, Finding{
					ID: FindingZeroGST + ":" + item.ID, Kind: FindingZeroGST, Severity: SeverityBlock,
					Detail: fmt.Sprintf("%s is %s and still carries GST %s.", item.Extraction.InvoiceNumber, item.Extraction.TaxCode, money(item.Extraction.GSTAmount)),
					DocIDs: []string{item.ID},
				})
			}
			if gstClaimNeedsABN(item.Extraction.TaxCode, item.Extraction.TotalIncGST, item.Extraction.GSTAmount, item.Extraction.SupplierABN) {
				findings = append(findings, Finding{
					ID: FindingABN + ":" + item.ID, Kind: FindingABN, Severity: SeverityBlock,
					Detail: fmt.Sprintf("%s claims GST of %s or more and the supplier ABN is missing or invalid.", item.Extraction.InvoiceNumber, money(claimThreshold)),
					DocIDs: []string{item.ID},
				})
			}
		}
		if cutoffItem(item.Extraction.IssueDate, src.Period) {
			cutoff = append(cutoff, item.ID)
		}
		if basis == domain.GSTBasisCash && strings.TrimSpace(pay) == "" {
			if day, ok := parseDay(item.Extraction.IssueDate); ok && src.Period.Contains(day) {
				unpaid = append(unpaid, item.ID)
			}
		}
	}

	for _, sale := range src.Sales {
		if sale.ClientID != src.Client.ID {
			continue
		}
		_, inPeriod, _, _ := attribute(basis, sale.IssueDate, sale.PaymentDate, src.Period)
		if inPeriod && gstOnZeroRated(sale.TaxCode, sale.GSTAmount) {
			findings = append(findings, Finding{
				ID: FindingZeroGST + ":" + sale.ID, Kind: FindingZeroGST, Severity: SeverityBlock,
				Detail: fmt.Sprintf("Sale %s is %s and still carries GST %s.", sale.InvoiceNumber, sale.TaxCode, money(sale.GSTAmount)),
				DocIDs: []string{sale.ID},
			})
		}
		if cutoffItem(sale.IssueDate, src.Period) {
			cutoff = append(cutoff, sale.ID)
		}
	}

	for _, cap := range src.Capital {
		if cap.ClientID != src.Client.ID {
			continue
		}
		_, inPeriod, _, _ := attribute(basis, cap.IssueDate, cap.PaymentDate, src.Period)
		if !inPeriod {
			continue
		}
		if gstOnZeroRated(cap.TaxCode, cap.GSTAmount) {
			findings = append(findings, Finding{
				ID: FindingZeroGST + ":" + cap.ID, Kind: FindingZeroGST, Severity: SeverityBlock,
				Detail: fmt.Sprintf("Capital purchase %s is %s and still carries GST %s.", cap.InvoiceNumber, cap.TaxCode, money(cap.GSTAmount)),
				DocIDs: []string{cap.ID},
			})
		}
		if gstClaimNeedsABN(cap.TaxCode, cap.TotalIncGST, cap.GSTAmount, cap.SupplierABN) {
			findings = append(findings, Finding{
				ID: FindingABN + ":" + cap.ID, Kind: FindingABN, Severity: SeverityBlock,
				Detail: fmt.Sprintf("Capital purchase %s claims GST of %s or more and the supplier ABN is missing or invalid.", cap.InvoiceNumber, money(claimThreshold)),
				DocIDs: []string{cap.ID},
			})
		}
	}

	if len(pending) > 0 {
		findings = append(findings, Finding{
			ID: FindingPending, Kind: FindingPending, Severity: SeverityBlock,
			Detail: fmt.Sprintf("%d item(s) in this period are still pending review or blocked.", len(pending)),
			DocIDs: pending,
		})
	}
	if len(fraud) > 0 {
		findings = append(findings, Finding{
			ID: FindingFraud, Kind: FindingFraud, Severity: SeverityBlock,
			Detail: fmt.Sprintf("%d fraud-blocked item(s) sit in this period.", len(fraud)),
			DocIDs: fraud,
		})
	}
	if len(cutoff) > 0 {
		findings = append(findings, Finding{
			ID: FindingCutoff, Kind: FindingCutoff, Severity: SeverityWarn,
			Detail: fmt.Sprintf("%d document(s) are dated in the seven days either side of this period.", len(cutoff)),
			DocIDs: cutoff,
		})
	}
	if len(unpaid) > 0 {
		findings = append(findings, Finding{
			ID: FindingCashUnpaid, Kind: FindingCashUnpaid, Severity: SeverityWarn,
			Detail: fmt.Sprintf("%d bill(s) dated in this period have no payment date on a cash basis.", len(unpaid)),
			DocIDs: unpaid,
		})
	}
	if !gate.Complete {
		detail := gate.Detail
		if detail == "" {
			detail = "The bas-period-ruleout playbook is not complete for this client and period."
		}
		findings = append(findings, Finding{
			ID: FindingPlaybook, Kind: FindingPlaybook, Severity: SeverityBlock, Detail: detail,
		})
	}
	if previous.PeriodID != "" {
		findings = append(findings, varianceFindings(current, previous)...)
	}

	ready := Readiness{Findings: findings}
	if ready.Findings == nil {
		ready.Findings = []Finding{}
	}
	for _, f := range findings {
		if f.Severity == SeverityBlock {
			ready.Blockers++
		} else {
			ready.Warnings++
		}
	}
	ready.Ready = ready.Blockers == 0
	return ready
}

func fraudBlocked(item domain.Item) bool {
	if item.Status != "blocked" {
		return false
	}
	for _, c := range item.CheckResults {
		if strings.HasPrefix(c.CheckID, "CHK-FRAUD-") && c.Blocks() {
			return true
		}
	}
	return item.BlocksStaging()
}

func gstOnZeroRated(tax string, gst decimal.Decimal) bool {
	return zeroRated(tax) && !roundCents(gst).IsZero()
}

func gstClaimNeedsABN(tax string, total, gst decimal.Decimal, abn string) bool {
	if zeroRated(tax) {
		return false
	}
	if roundCents(gst).IsZero() && roundCents(total).LessThan(claimThreshold) {
		return false
	}
	if roundCents(total).LessThan(claimThreshold) && roundCents(gst).IsZero() {
		return false
	}
	if roundCents(total).GreaterThanOrEqual(claimThreshold) && !zeroRated(tax) {
		return !domain.ValidABN(abn)
	}
	return false
}

func cutoffItem(issue string, period Period) bool {
	day, ok := parseDay(issue)
	if !ok {
		return false
	}
	if period.Contains(day) {
		return false
	}
	windowStart := period.Start.AddDate(0, 0, -7)
	windowEnd := period.End.AddDate(0, 0, 7)
	return !day.Before(windowStart) && !day.After(windowEnd)
}

func varianceFindings(current, previous Assembly) []Finding {
	var out []Finding
	for _, id := range []string{LabelG1, Label1A, Label1B, LabelNet} {
		cur, okC := findLabel(current.Labels, id)
		prev, okP := findLabel(previous.Labels, id)
		if !okC || !okP {
			continue
		}
		if prev.ExactCents == 0 {
			if cur.ExactCents != 0 {
				out = append(out, Finding{
					ID: FindingVariance + ":" + id, Kind: FindingVariance, Severity: SeverityWarn,
					Detail: fmt.Sprintf("%s moved from $0.00 last period to %s.", id, cur.Exact),
				})
			}
			continue
		}
		delta := cur.ExactCents - prev.ExactCents
		if delta < 0 {
			delta = -delta
		}
		// Warn when a label moves by more than 25% of the prior period.
		if delta*4 > abs64(prev.ExactCents) {
			out = append(out, Finding{
				ID: FindingVariance + ":" + id, Kind: FindingVariance, Severity: SeverityWarn,
				Detail: fmt.Sprintf("%s moved from %s last period to %s.", id, prev.Exact, cur.Exact),
			})
		}
	}
	return out
}

func findLabel(labels []Label, id string) (Label, bool) {
	for _, l := range labels {
		if l.ID == id {
			return l, true
		}
	}
	return Label{}, false
}

func abs64(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

// CutoffWindow is exported for tests.
func CutoffWindow(period Period) (time.Time, time.Time) {
	return period.Start.AddDate(0, 0, -7), period.End.AddDate(0, 0, 7)
}
