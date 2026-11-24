package pipeline

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/chris-pasquali/bookkeeping-factory/internal/checks"
	"github.com/chris-pasquali/bookkeeping-factory/internal/connectors/xero"
	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/chris-pasquali/bookkeeping-factory/internal/extract"
	"github.com/chris-pasquali/bookkeeping-factory/internal/orchestrator"
	"github.com/chris-pasquali/bookkeeping-factory/internal/store"
	"github.com/chris-pasquali/bookkeeping-factory/internal/tfn"
	"github.com/oklog/ulid/v2"
)

// AP processes documents → tokenise → extract → checks → review queue.
type AP struct {
	Store     *store.Memory
	Extractor extract.Extractor
	Checks    *checks.Engine
	ABN       checks.ABNLookup
	Xero      xero.Connector
	Vault     *tfn.Vault
}

func (p *AP) IngestDocument(ctx context.Context, clientID, caseID string, doc extract.Document) (domain.Item, error) {
	tok, err := tfn.Tokenise(doc.Text, p.Vault)
	if err != nil {
		return domain.Item{}, err
	}
	doc.Text = tok.Text
	doc.ClientID = clientID

	inv, err := p.Extractor.Extract(ctx, doc)
	if err != nil {
		return domain.Item{}, err
	}

	priors := p.priorBills(clientID)
	results := p.Checks.RunAll(checks.Context{
		Invoice:    inv,
		ClientID:   clientID,
		ABN:        p.ABN,
		Chart:      chartAdapter{p.Store},
		PriorBills: priors,
		Now:        time.Now().UTC(),
	})

	status := "pending_review"
	if checks.AnyBlocking(results) {
		status = "blocked"
	}

	item := domain.Item{
		ID:           ulid.Make().String(),
		CaseID:       caseID,
		ClientID:     clientID,
		Kind:         "ap_invoice",
		SourceRef:    doc.Path,
		SourceText:   doc.Text,
		Extraction:   inv,
		CheckResults: results,
		Status:       status,
		Confidence:   inv.Confidence,
		CreatedAt:    time.Now().UTC(),
	}
	p.Store.UpsertItem(item)

	_, _ = p.Store.AppendProvenance(item.ID, clientID, map[string]any{
		"event":          "ingest_extract_checks",
		"extractor":      p.Extractor.Name(),
		"tfn_tokens":     tok.Tokens,
		"check_results":  results,
		"extraction":     inv,
		"source_ref":     doc.Path,
		"status":         status,
	})
	return item, nil
}

func (p *AP) ProcessItems(ctx context.Context, clientID string, itemIDs []string) (orchestrator.RunResult, error) {
	res := orchestrator.RunResult{Status: "awaiting_review"}
	for _, id := range itemIDs {
		it, ok := p.Store.GetItem(id)
		if !ok {
			continue
		}
		if it.BlocksStaging() {
			res.Blocked = append(res.Blocked, id)
		} else {
			res.PendingReview = append(res.PendingReview, id)
		}
	}
	return res, nil
}

// BatchApprove records attestation and optionally stages DRAFT bills for non-blocked items.
func (p *AP) BatchApprove(ctx context.Context, clientID, approverID string, itemIDs []string, note string) (domain.ApprovalRecord, error) {
	payload, _ := json.Marshal(itemIDs)
	sum := sha256.Sum256(payload)
	approval := domain.ApprovalRecord{
		ID:                    ulid.Make().String(),
		ClientID:              clientID,
		ItemIDs:               itemIDs,
		ApproverID:            approverID,
		ApproverRole:          "bookkeeper",
		Decision:              "approve",
		Note:                  note,
		RenderedPayloadSHA256: hex.EncodeToString(sum[:]),
		Attested:              true,
		ApprovedAt:            time.Now().UTC(),
	}
	p.Store.SaveApproval(approval)

	for _, id := range itemIDs {
		it, ok := p.Store.GetItem(id)
		if !ok {
			continue
		}
		if it.BlocksStaging() {
			continue
		}
		draft := domain.BillDraft{
			ContactName:   it.Extraction.SupplierName,
			ContactABN:    it.Extraction.SupplierABN,
			InvoiceNumber: it.Extraction.InvoiceNumber,
			Date:          it.Extraction.IssueDate,
			LineAmount:    it.Extraction.LineAmountExGST,
			GSTAmount:     it.Extraction.GSTAmount,
			Total:         it.Extraction.TotalIncGST,
			AccountCode:   it.Extraction.AccountCode,
			TaxType:       it.Extraction.TaxCode,
			Description:   it.Extraction.Description,
			Status:        "DRAFT",
			PDFPath:       it.SourceRef,
		}
		ref, err := p.Xero.StageDraftBill(ctx, draft, approval)
		if err != nil {
			return approval, err
		}
		if it.SourceRef != "" {
			_ = p.Xero.AttachPDF(ctx, ref, it.SourceRef)
		}
		it.Status = "staged"
		it.CheckResults = it.CheckResults // keep
		dec, _ := json.Marshal(ref)
		_ = dec
		p.Store.UpsertItem(it)
		_, _ = p.Store.AppendProvenance(it.ID, clientID, map[string]any{
			"event":      "stage_draft_bill",
			"staged_ref": ref,
			"approval":   approval.ID,
		})
	}
	return approval, nil
}

func (p *AP) priorBills(clientID string) []checks.PriorBill {
	var out []checks.PriorBill
	for _, it := range p.Store.ListItems(clientID, "") {
		if it.Status != "staged" && it.Status != "approved" {
			continue
		}
		d, err := time.Parse("2006-01-02", it.Extraction.IssueDate)
		if err != nil {
			continue
		}
		out = append(out, checks.PriorBill{
			SupplierABN:   it.Extraction.SupplierABN,
			InvoiceNumber: it.Extraction.InvoiceNumber,
			Amount:        it.Extraction.TotalIncGST,
			IssueDate:     d,
		})
	}
	return out
}

type chartAdapter struct{ s *store.Memory }

func (c chartAdapter) Get(clientID, code string) (domain.Account, bool) {
	return c.s.GetAccount(clientID, code)
}

// Ensure AP implements orchestrator.Pipeline.
var _ orchestrator.Pipeline = (*AP)(nil)

// SimulateReviewTiming records a synthetic review duration for scorecard baselines.
func (p *AP) SimulateReviewTiming(itemID, reviewerID string, seconds float64) error {
	it, ok := p.Store.GetItem(itemID)
	if !ok {
		return fmt.Errorf("item not found")
	}
	p.Store.RecordTiming(itemID, it.ClientID, reviewerID, seconds)
	return nil
}
