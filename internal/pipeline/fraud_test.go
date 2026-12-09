package pipeline

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/chris-pasquali/bookkeeping-factory/internal/checks"
	"github.com/chris-pasquali/bookkeeping-factory/internal/connectors/xero"
	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/chris-pasquali/bookkeeping-factory/internal/store"
	"github.com/chris-pasquali/bookkeeping-factory/internal/tfn"
	"github.com/shopspring/decimal"
)

type northsideABN struct{}

func (northsideABN) Lookup(abn string, asAt time.Time) (checks.ABNStatus, error) {
	return checks.ABNStatus{
		ABN: domain.NormaliseABN(abn), EntityName: "Northside Plumbing & Gas Pty Ltd",
		Active: true, GSTRegistered: true,
	}, nil
}

func TestFraudBlockCannotBeBatchApproved(t *testing.T) {
	mem := store.NewMemory()
	harbour := "01JBKFAC000000000000000101"
	if err := mem.UpsertSupplier(domain.SupplierMaster{
		ClientID: harbour, Name: "Northside Plumbing & Gas Pty Ltd", ABN: "84001234609",
		BSBToken: "bsb:master", AccountToken: "acct:master",
		TypicalAmount: decimal.RequireFromString("528.00"),
	}); err != nil {
		t.Fatal(err)
	}
	ap := &AP{
		Store: mem, Checks: checks.NewEngine(), ABN: northsideABN{},
		Xero: xero.NewFake(), Vault: tfn.NewVault("fraud-test"),
	}
	item := domain.Item{
		ID: "item-fraud", ClientID: harbour, Kind: "ap_invoice", Status: "pending_review",
		SourceText: "Please note our new bank details.\nBSB: bsb:changed\nBank account: acct:changed\n",
		Extraction: domain.ExtractedInvoice{
			SupplierName: "Northside Plumbing & Gas Pty Ltd", SupplierABN: "84 001 234 609",
			InvoiceNumber: "NS-2201", IssueDate: "2026-11-24", Description: "Emergency make-safe",
			LineAmountExGST: decimal.RequireFromString("480.00"),
			GSTAmount:       decimal.RequireFromString("48.00"),
			TotalIncGST:     decimal.RequireFromString("528.00"),
			BuyerName:       "Harbour & Co Consulting Pty Ltd", AccountCode: "473", TaxCode: "GST",
			IsTaxInvoice: true, Currency: "AUD",
		},
		CreatedAt: time.Now().UTC(),
	}
	item.CheckResults = ap.runChecks(item)
	if !checks.AnyBlocking(item.CheckResults) {
		t.Fatalf("expected a blocking fraud check, got %+v", item.CheckResults)
	}
	item.Status = "blocked"
	if err := mem.UpsertItem(item); err != nil {
		t.Fatal(err)
	}
	_, err := ap.BatchApprove(context.Background(), harbour, "alex", []string{item.ID}, "batch")
	if err == nil || !strings.Contains(err.Error(), "blocked") {
		t.Fatalf("batch approve err %v", err)
	}
	if _, err := ap.OverrideFraud(context.Background(), item.ID, "alex", "", "", false); err == nil {
		t.Fatal("override without attestation was accepted")
	}
	if _, err := ap.OverrideFraud(context.Background(), item.ID, "alex", "", "", true); err == nil {
		t.Fatal("override without a reason was accepted")
	}
	approval, err := ap.OverrideFraud(context.Background(), item.ID, "alex", "supplier-confirmed", "called the supplier", true)
	if err != nil {
		t.Fatal(err)
	}
	if !approval.Attested || approval.Decision != "fraud_override" || approval.Reason != "supplier-confirmed" {
		t.Fatalf("approval %+v", approval)
	}
	saved, ok := mem.GetItem(item.ID)
	if !ok || saved.Status != "staged" || saved.StagedBill == nil || saved.StagedBill.Status != "DRAFT" {
		t.Fatalf("staged item %+v", saved)
	}
	var saw bool
	for _, row := range mem.ProvenanceFor(item.ID) {
		if row.Record["event"] == "fraud_override" && row.Record["reason"] == "supplier-confirmed" && row.Record["attested"] == true {
			saw = true
		}
		blob := strings.ToLower(mustJSON(row.Record))
		if strings.Contains(blob, "032-099") || strings.Contains(blob, "99887766") {
			t.Fatalf("audit trail has a raw bank number: %s", blob)
		}
	}
	if !saw {
		t.Fatal("audit trail missing the fraud override")
	}
	if len(mem.ListSuppliers("01JBKFAC000000000000000102")) != 0 {
		t.Fatal("other client can see this supplier")
	}
}

func mustJSON(v map[string]any) string {
	var b strings.Builder
	for k, val := range v {
		b.WriteString(k)
		b.WriteString("=")
		b.WriteString(strings.TrimSpace(strings.ReplaceAll(stringify(val), "\n", " ")))
		b.WriteByte(' ')
	}
	return b.String()
}

func stringify(v any) string {
	switch t := v.(type) {
	case string:
		return t
	default:
		return ""
	}
}
