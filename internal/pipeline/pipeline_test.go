package pipeline

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/chris-pasquali/bookkeeping-factory/internal/checks"
	abnconn "github.com/chris-pasquali/bookkeeping-factory/internal/connectors/abn"
	"github.com/chris-pasquali/bookkeeping-factory/internal/connectors/xero"
	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/chris-pasquali/bookkeeping-factory/internal/extract"
	"github.com/chris-pasquali/bookkeeping-factory/internal/store"
	"github.com/chris-pasquali/bookkeeping-factory/internal/tfn"
	"github.com/shopspring/decimal"
)

const (
	clientA = "01JBKFAC000000000000000101"
	clientB = "01JBKFAC000000000000000102"
)

func testAP(t *testing.T) (*AP, *xero.Fake, *store.Memory) {
	t.Helper()
	from := "2020-01-01"
	mirror := abnconn.NewMirror([]abnconn.Entry{
		{ABN: "51824753556", EntityName: "Acme", Active: true, GSTRegistered: true, GSTEffectiveFrom: &from},
	})
	mem := store.NewMemory()
	fake := xero.NewFake()
	ap := &AP{
		Store:     mem,
		Extractor: extract.MockExtractor{},
		Checks:    checks.NewEngine(),
		ABN:       mirror,
		Xero:      fake,
		Vault:     tfn.NewVault("test"),
	}
	return ap, fake, mem
}

func invoiceText(number, gst, total string) string {
	return fmt.Sprintf(`TAX INVOICE
Supplier: Acme Pty Ltd
ABN: 51 824 753 556
Invoice: %s
Date: 2026-10-01
Description: Widgets
ex_gst: 100.00
gst: %s
total: %s
buyer: Pilot Co
account: 400
tax_code: GST
`, number, gst, total)
}

func TestIngestAndStageDraft(t *testing.T) {
	ap, fake, mem := testAP(t)
	item, err := ap.IngestDocument(context.Background(), clientA, "case-1", extract.Document{
		ClientID: clientA,
		Path:     "inline.txt",
		Text:     invoiceText("INV-PIPE-1", "10.00", "110.00"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if item.BlocksStaging() {
		t.Fatalf("unexpected block: %+v", item.CheckResults)
	}
	_, err = ap.BatchApprove(context.Background(), clientA, "op", []string{item.ID}, "test")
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

func TestBatchApproveRejectsBlockedWithoutApproval(t *testing.T) {
	ap, fake, mem := testAP(t)
	item, err := ap.IngestDocument(context.Background(), clientA, "case-1", extract.Document{
		Path: "bad.txt",
		Text: invoiceText("INV-BAD", "9.09", "109.09"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if item.Status != "blocked" {
		t.Fatalf("status %s, checks %+v", item.Status, item.CheckResults)
	}
	_, err = ap.BatchApprove(context.Background(), clientA, "op", []string{item.ID}, "nope")
	if err == nil || !strings.Contains(err.Error(), "blocked") {
		t.Fatalf("expected blocked error, got %v", err)
	}
	var se *HTTPStatusError
	if !asStatus(err, &se) || se.Status != 400 {
		t.Fatalf("expected HTTP 400, got %v", err)
	}
	if len(mem.ListApprovals("")) != 0 {
		t.Fatalf("bogus approval recorded: %+v", mem.ListApprovals(""))
	}
	if len(fake.Bills()) != 0 {
		t.Fatal("draft bill staged for a blocked item")
	}
}

func TestBatchApproveIsIdempotent(t *testing.T) {
	ap, fake, _ := testAP(t)
	item, err := ap.IngestDocument(context.Background(), clientA, "case-1", extract.Document{
		Path: "ok.txt",
		Text: invoiceText("INV-ONCE", "10.00", "110.00"),
	})
	if err != nil {
		t.Fatal(err)
	}
	first, err := ap.BatchApprove(context.Background(), clientA, "op", []string{item.ID}, "test")
	if err != nil {
		t.Fatal(err)
	}
	second, err := ap.BatchApprove(context.Background(), clientA, "op", []string{item.ID}, "test")
	if err != nil {
		t.Fatal(err)
	}
	if first.ID != second.ID {
		t.Fatalf("repeat approve created a new record %s vs %s", first.ID, second.ID)
	}
	if len(fake.Bills()) != 1 {
		t.Fatalf("duplicate draft bills: %d", len(fake.Bills()))
	}
}

func TestBatchApproveRejectsCrossClient(t *testing.T) {
	ap, fake, mem := testAP(t)
	a, err := ap.IngestDocument(context.Background(), clientA, "case-a", extract.Document{
		Path: "a.txt", Text: invoiceText("INV-A", "10.00", "110.00"),
	})
	if err != nil {
		t.Fatal(err)
	}
	b, err := ap.IngestDocument(context.Background(), clientB, "case-b", extract.Document{
		Path: "b.txt", Text: invoiceText("INV-B", "10.00", "110.00"),
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = ap.BatchApprove(context.Background(), clientA, "op", []string{a.ID, b.ID}, "mix")
	if err == nil || !strings.Contains(err.Error(), "belongs to client") {
		t.Fatalf("expected client isolation error, got %v", err)
	}
	if len(mem.ListApprovals("")) != 0 {
		t.Fatal("approval recorded for a cross-client batch")
	}
	if len(fake.Bills()) != 0 {
		t.Fatal("bill staged for a cross-client batch")
	}
}

func TestSameBatchDuplicateBlocksSecond(t *testing.T) {
	ap, fake, mem := testAP(t)
	text := invoiceText("INV-DUP", "10.00", "110.00")
	first, err := ap.IngestDocument(context.Background(), clientA, "case", extract.Document{Path: "1.txt", Text: text})
	if err != nil {
		t.Fatal(err)
	}
	second, err := ap.IngestDocument(context.Background(), clientA, "case", extract.Document{Path: "2.txt", Text: text})
	if err != nil {
		t.Fatal(err)
	}
	if first.Status != "pending_review" {
		t.Fatalf("first status %s", first.Status)
	}
	if second.Status != "blocked" {
		t.Fatalf("second status %s, checks %+v", second.Status, second.CheckResults)
	}
	_, err = ap.BatchApprove(context.Background(), clientA, "op", []string{first.ID, second.ID}, "both")
	if err == nil {
		t.Fatal("expected the blocked duplicate to reject the batch")
	}
	if len(fake.Bills()) != 0 || len(mem.ListApprovals(clientA)) != 0 {
		t.Fatal("duplicate batch staged or recorded an approval")
	}
	if _, err := ap.BatchApprove(context.Background(), clientA, "op", []string{first.ID}, "keep"); err != nil {
		t.Fatal(err)
	}
	if len(fake.Bills()) != 1 {
		t.Fatalf("bills %d", len(fake.Bills()))
	}
}

func TestRecodeRerunsChecks(t *testing.T) {
	ap, _, _ := testAP(t)
	item, err := ap.IngestDocument(context.Background(), clientA, "case", extract.Document{
		Path: "gated.txt",
		Text: strings.Replace(invoiceText("INV-G", "10.00", "110.00"), "account: 400", "account: 999", 1),
	})
	if err != nil {
		t.Fatal(err)
	}
	if item.Status != "blocked" {
		t.Fatalf("expected gated account to block, got %s %+v", item.Status, item.CheckResults)
	}
	code := "420"
	reason := "wrong-account"
	updated, err := ap.Recode(context.Background(), item.ID, FieldEdit{AccountCode: &code, Reason: reason, ReviewerID: "op"})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != "pending_review" {
		t.Fatalf("after recode status %s checks %+v", updated.Status, updated.CheckResults)
	}
	if updated.Extraction.AccountCode != "420" {
		t.Fatalf("account %s", updated.Extraction.AccountCode)
	}
}

func TestDecideRejectsWithoutStaging(t *testing.T) {
	ap, fake, mem := testAP(t)
	item, err := ap.IngestDocument(context.Background(), clientA, "case", extract.Document{
		Path: "ok.txt", Text: invoiceText("INV-R", "10.00", "110.00"),
	})
	if err != nil {
		t.Fatal(err)
	}
	updated, err := ap.Decide(context.Background(), item.ID, ReviewDecision{
		Kind: "reject", Reason: "duplicate", Note: "already paid", ReviewerID: "op",
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != "rejected" {
		t.Fatalf("status %s", updated.Status)
	}
	if len(fake.Bills()) != 0 {
		t.Fatal("reject staged a bill")
	}
	approvals := mem.ListApprovals(clientA)
	if len(approvals) != 1 || approvals[0].Decision != "reject" {
		t.Fatalf("approvals %+v", approvals)
	}
	_, err = ap.BatchApprove(context.Background(), clientA, "op", []string{item.ID}, "later")
	if err == nil {
		t.Fatal("rejected item was approved")
	}
}

func TestUnknownClientDoesNotPanic(t *testing.T) {
	ap, _, mem := testAP(t)
	_, err := ap.IngestDocument(context.Background(), "not-a-client", "case", extract.Document{
		Path: "x.txt", Text: invoiceText("INV-X", "10.00", "110.00"),
	})
	if err == nil || !strings.Contains(err.Error(), "unknown client_id") {
		t.Fatalf("got %v", err)
	}
	if _, ok := mem.Client("not-a-client"); ok {
		t.Fatal("unknown client appeared in the store")
	}
}

func TestRenderedHashCoversThePayload(t *testing.T) {
	base := domain.Item{
		ID: "item-1", ClientID: clientA, Status: "pending_review", SourceRef: "inv.txt",
		Extraction: domain.ExtractedInvoice{GSTAmount: decimal.RequireFromString("10.00"), TotalIncGST: decimal.RequireFromString("110.00")},
	}
	changed := base
	changed.Extraction.GSTAmount = decimal.RequireFromString("9.09")
	a, err := renderedPayloadHash([]domain.Item{base}, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := renderedPayloadHash([]domain.Item{changed}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatal("rendered hash did not change when GST changed")
	}
	withDerivation, err := renderedPayloadHash([]domain.Item{base}, map[string]string{base.ID: "gst\tstated=10.00\tcomputed=10.00\n"})
	if err != nil {
		t.Fatal(err)
	}
	if withDerivation == a {
		t.Fatal("rendered hash ignored the derivation view")
	}
	raw, err := json.Marshal([]string{base.ID})
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	if a == hex.EncodeToString(sum[:]) {
		t.Fatal("rendered hash collapsed to the item id")
	}
}

func TestApprovalRecordsDerivationHash(t *testing.T) {
	ap, _, mem := testAP(t)
	item, err := ap.IngestDocument(context.Background(), clientA, "case-deriv", extract.Document{
		ClientID: clientA,
		Path:     "inline.txt",
		Text:     invoiceText("INV-DERIV", "10.00", "110.00"),
	})
	if err != nil {
		t.Fatal(err)
	}
	view, err := ap.Derivations(item.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	gst, ok := derivationLine(view, "gst")
	if !ok || gst.Stated != "10.00" || gst.Computed != "10.00" || !gst.Match {
		t.Fatalf("gst %+v", gst)
	}
	approval, err := ap.BatchApprove(context.Background(), clientA, "op", []string{item.ID}, "attest the figures")
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, rec := range mem.ProvenanceFor(item.ID) {
		if rec.Record["event"] != "derivation_attested" {
			continue
		}
		found = true
		if rec.Record["derivation_sha256"] != view.SHA256 {
			t.Fatalf("provenance hash %v want %s", rec.Record["derivation_sha256"], view.SHA256)
		}
		if rec.Record["rendered"] != view.Rendered {
			t.Fatal("provenance did not store the rendered derivation")
		}
		if rec.Record["approval"] != approval.ID {
			t.Fatalf("approval id %v", rec.Record["approval"])
		}
	}
	if !found {
		t.Fatal("approval did not record the derivation")
	}
	if approval.RenderedPayloadSHA256 == "" {
		t.Fatal("approval hash empty")
	}
	previewGST := "12.00"
	preview, err := ap.Derivations(item.ID, &FieldEdit{GSTAmount: &previewGST})
	if err != nil {
		t.Fatal(err)
	}
	gst, ok = derivationLine(preview, "gst")
	if !ok || gst.Stated != "12.00" || gst.Computed != "10.00" || gst.Match {
		t.Fatalf("preview %+v", gst)
	}
	stored, _ := mem.GetItem(item.ID)
	if stored.Extraction.GSTAmount.String() == "12" || stored.Extraction.GSTAmount.StringFixed(2) == "12.00" {
		t.Fatal("preview wrote the item")
	}
}

func derivationLine(view checks.DerivationView, id string) (checks.DerivationLine, bool) {
	for _, line := range view.Lines {
		if line.ID == id {
			return line, true
		}
	}
	return checks.DerivationLine{}, false
}

func asStatus(err error, target **HTTPStatusError) bool {
	se, ok := err.(*HTTPStatusError)
	if ok {
		*target = se
	}
	return ok
}
