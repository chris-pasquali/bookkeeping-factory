package pipeline

import (
	"context"
	"testing"

	"github.com/chris-pasquali/bookkeeping-factory/internal/checks"
	abnconn "github.com/chris-pasquali/bookkeeping-factory/internal/connectors/abn"
	"github.com/chris-pasquali/bookkeeping-factory/internal/connectors/xero"
	"github.com/chris-pasquali/bookkeeping-factory/internal/extract"
	"github.com/chris-pasquali/bookkeeping-factory/internal/store"
	"github.com/chris-pasquali/bookkeeping-factory/internal/tfn"
)

func TestIngestAndStageDraft(t *testing.T) {
	from := "2020-01-01"
	mirror := abnconn.NewMirror([]abnconn.Entry{
		{ABN: "51824753556", EntityName: "Acme", Active: true, GSTRegistered: true, GSTEffectiveFrom: &from},
	})
	mem := store.NewMemory()
	clientID := "01JBKFAC000000000000000101"
	fake := xero.NewFake()
	ap := &AP{
		Store:     mem,
		Extractor: extract.MockExtractor{},
		Checks:    checks.NewEngine(),
		ABN:       mirror,
		Xero:      fake,
		Vault:     tfn.NewVault("test"),
	}
	text := `TAX INVOICE
Supplier: Acme Pty Ltd
ABN: 51 824 753 556
Invoice: INV-PIPE-1
Date: 2026-10-01
Description: Widgets
ex_gst: 100.00
gst: 9.09
total: 109.09
buyer: Pilot Co
account: 400
tax_code: GST
`
	item, err := ap.IngestDocument(context.Background(), clientID, "case-1", extract.Document{
		ClientID: clientID,
		Path:     "inline.txt",
		Text:     text,
	})
	if err != nil {
		t.Fatal(err)
	}
	if item.BlocksStaging() {
		t.Fatalf("unexpected block: %+v", item.CheckResults)
	}
	_, err = ap.BatchApprove(context.Background(), clientID, "op", []string{item.ID}, "test")
	if err != nil {
		t.Fatal(err)
	}
	if len(fake.Bills()) != 1 {
		t.Fatalf("expected 1 draft bill, got %d", len(fake.Bills()))
	}
	for _, b := range fake.Bills() {
		if b.Status != "DRAFT" {
			t.Fatalf("expected DRAFT, got %s", b.Status)
		}
	}
	if len(mem.Provenance()) == 0 {
		t.Fatal("expected provenance records")
	}
}
