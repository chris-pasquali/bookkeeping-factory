package checks

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
	"time"

	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/shopspring/decimal"
)

func docklands() domain.ExtractedInvoice {
	return domain.ExtractedInvoice{
		SupplierName:    "Docklands Linen Service Pty Ltd",
		SupplierABN:     "27 007 890 151",
		InvoiceNumber:   "DL-778",
		IssueDate:       "2026-11-07",
		Description:     "Table linen hire",
		LineAmountExGST: decimal.RequireFromString("200.00"),
		GSTAmount:       decimal.RequireFromString("25.00"),
		TotalIncGST:     decimal.RequireFromString("225.00"),
		BuyerName:       "Redgum Hospitality Pty Ltd",
		BuyerABN:        "45 678 912 371",
		AccountCode:     "429",
		TaxCode:         "GST",
		IsTaxInvoice:    true,
		Currency:        "AUD",
	}
}

func findLine(t *testing.T, view DerivationView, id string) DerivationLine {
	t.Helper()
	for _, line := range view.Lines {
		if line.ID == id {
			return line
		}
	}
	t.Fatalf("missing line %s", id)
	return DerivationLine{}
}

func TestDeriveDocklandsGST(t *testing.T) {
	ctx := Context{
		Invoice: docklands(),
		Suppliers: []SupplierRef{{
			ABN:           "27007890151",
			TypicalAmount: decimal.RequireFromString("225.00"),
		}},
	}
	view := Derive("item-dl", ctx)
	if len(view.Lines) != 7 {
		t.Fatalf("lines %d", len(view.Lines))
	}
	gst := findLine(t, view, "gst")
	if gst.Stated != "25.00" || gst.Computed != "20.00" || gst.Difference != "5.00" || gst.Match || gst.Formula != "round(ex_gst / 10, 2)" {
		t.Fatalf("gst %+v", gst)
	}
	if gst.Inputs[0].Value != "200.00" {
		t.Fatalf("gst inputs %+v", gst.Inputs)
	}
	ex := findLine(t, view, "ex_gst")
	if ex.Stated != "200.00" || ex.Computed != "205.00" || ex.Difference != "5.00" || ex.Match || ex.Formula != "total - computed_gst" {
		t.Fatalf("ex %+v", ex)
	}
	total := findLine(t, view, "total")
	if total.Stated != "225.00" || total.Computed != "220.00" || total.Difference != "5.00" || total.Match || total.Formula != "ex_gst + computed_gst" {
		t.Fatalf("total %+v", total)
	}
	buyer := findLine(t, view, "buyer_threshold")
	if buyer.Stated != "225.00" || buyer.Computed != "1000.00" || buyer.Difference != "775.00" || !buyer.Match {
		t.Fatalf("buyer %+v", buyer)
	}
	ratio := findLine(t, view, "amount_ratio")
	if ratio.Stated != "1.00" || ratio.Computed != "1.00" || ratio.Difference != "0.00" || !ratio.Match || ratio.Formula != "amount / typical_amount" {
		t.Fatalf("ratio %+v", ratio)
	}
	approval := findLine(t, view, "approval_threshold")
	if approval.Computed != "1000.00" || !approval.Match || approval.Formula != "0.80 * threshold <= amount < threshold" {
		t.Fatalf("approval %+v", approval)
	}
	var band string
	for _, in := range approval.Inputs {
		if in.Name == "band_low" {
			band = in.Value
		}
	}
	if band != "800.00" {
		t.Fatalf("band %s", band)
	}
	round := findLine(t, view, "round_threshold")
	if round.Computed != "1000.00" || !round.Match {
		t.Fatalf("round %+v", round)
	}

	sum := sha256.Sum256([]byte(view.Rendered))
	if view.SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatal("sha256 is not the rendered view")
	}
	again := Derive("item-dl", ctx)
	if again.SHA256 != view.SHA256 || again.Rendered != view.Rendered {
		t.Fatal("derivation was not deterministic")
	}
	if Derive("other", ctx).SHA256 == view.SHA256 {
		t.Fatal("item id was left out of the rendered view")
	}
	check := CheckGSTArith(ctx.Invoice)
	if check.Computed["computed_gst"] != gst.Computed || check.Computed["stated_gst"] != gst.Stated {
		t.Fatalf("derivation drifted from CHK-GST-ARITH: %+v", check.Computed)
	}
}

func TestDeriveAmountRatioFlagsUnusualTotal(t *testing.T) {
	inv := docklands()
	inv.LineAmountExGST = decimal.RequireFromString("2000.00")
	inv.GSTAmount = decimal.RequireFromString("200.00")
	inv.TotalIncGST = decimal.RequireFromString("2200.00")
	ctx := Context{
		Invoice: inv,
		Suppliers: []SupplierRef{{
			ABN:           "27007890151",
			TypicalAmount: decimal.RequireFromString("528.00"),
		}},
		BankBSBToken:     "bsb:secret",
		BankAccountToken: "acct:secret",
	}
	view := Derive("item-ns", ctx)
	ratio := findLine(t, view, "amount_ratio")
	if ratio.Computed != "4.17" || ratio.Stated != "1.00" || ratio.Match {
		t.Fatalf("ratio %+v", ratio)
	}
	var typical string
	for _, in := range ratio.Inputs {
		if in.Name == "typical_amount" {
			typical = in.Value
		}
	}
	if typical != "528.00" {
		t.Fatalf("typical %s", typical)
	}
	round := findLine(t, view, "round_threshold")
	if round.Match || round.Stated != "2200.00" {
		t.Fatalf("round %+v", round)
	}
	if strings.Contains(view.Rendered, "bsb:") || strings.Contains(view.Rendered, "acct:") || strings.Contains(view.Rendered, "secret") {
		t.Fatalf("bank token leaked into derivation:\n%s", view.Rendered)
	}
	fraud := CheckFraudAmount(ctx)
	if fraud.Verdict != domain.VerdictWarn {
		t.Fatalf("check %s", fraud.Verdict)
	}
	if fraud.Computed["ratio"] != ratio.Computed {
		t.Fatalf("ratio drifted: check %v line %s", fraud.Computed["ratio"], ratio.Computed)
	}
}

func TestDeriveSplitThresholdIncludesPeers(t *testing.T) {
	inv := docklands()
	inv.SupplierABN = "51 000 002 688"
	inv.LineAmountExGST = decimal.RequireFromString("800.00")
	inv.GSTAmount = decimal.RequireFromString("80.00")
	inv.TotalIncGST = decimal.RequireFromString("880.00")
	inv.InvoiceNumber = "ES-88"
	inv.IssueDate = "2026-11-21"
	issued := time.Date(2026, 11, 9, 0, 0, 0, 0, time.UTC)
	later := time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC)
	ctx := Context{
		Invoice:           inv,
		ApprovalThreshold: decimal.NewFromInt(1000),
		History: []PriorBill{
			{SupplierABN: "51000002688", InvoiceNumber: "ES-70", Amount: decimal.RequireFromString("905.00"), IssueDate: issued},
			{SupplierABN: "51000002688", InvoiceNumber: "ES-71", Amount: decimal.RequireFromString("910.00"), IssueDate: later},
		},
	}
	view := Derive("item-es", ctx)
	line := findLine(t, view, "approval_threshold")
	if line.Match || line.Stated != "880.00" || line.Computed != "1000.00" || line.Difference != "120.00" {
		t.Fatalf("split %+v", line)
	}
	got := map[string]string{}
	for _, in := range line.Inputs {
		got[in.Name] = in.Value
	}
	if got["band_low"] != "800.00" || got["combined_amount"] != "2695.00" || got["other_invoices"] != "ES-70, ES-71" {
		t.Fatalf("inputs %+v", got)
	}
}

func TestDeriveZeroRatedAndBuyerThreshold(t *testing.T) {
	fre := docklands()
	fre.TaxCode = "FRE"
	fre.LineAmountExGST = decimal.RequireFromString("86.40")
	fre.GSTAmount = decimal.Zero
	fre.TotalIncGST = decimal.RequireFromString("86.40")
	view := Derive("item-fre", Context{Invoice: fre})
	gst := findLine(t, view, "gst")
	if gst.Formula != "0" || gst.Computed != "0.00" || gst.Stated != "0.00" || !gst.Match {
		t.Fatalf("fre gst %+v", gst)
	}
	total := findLine(t, view, "total")
	if total.Computed != "86.40" || !total.Match {
		t.Fatalf("fre total %+v", total)
	}

	bas := fre
	bas.TaxCode = "BAS Excluded"
	basView := Derive("item-bas", Context{Invoice: bas})
	if findLine(t, basView, "gst").Formula != "0" || !findLine(t, basView, "gst").Match {
		t.Fatal("BAS Excluded was not zero GST")
	}

	over := docklands()
	over.LineAmountExGST = decimal.RequireFromString("2400.00")
	over.GSTAmount = decimal.RequireFromString("240.00")
	over.TotalIncGST = decimal.RequireFromString("2640.00")
	over.BuyerName = ""
	over.BuyerABN = ""
	buyer := findLine(t, Derive("item-ck", Context{Invoice: over}), "buyer_threshold")
	if buyer.Match || buyer.Stated != "2640.00" || buyer.Computed != "1000.00" {
		t.Fatalf("buyer %+v", buyer)
	}
	for _, in := range buyer.Inputs {
		if in.Name == "buyer_identity" && in.Value != "missing" {
			t.Fatalf("identity %s", in.Value)
		}
	}
}

func TestDeriveCustomApprovalThreshold(t *testing.T) {
	ctx := Context{
		Invoice:           docklands(),
		ApprovalThreshold: decimal.RequireFromString("500.00"),
	}
	line := findLine(t, Derive("item", ctx), "approval_threshold")
	if line.Computed != "500.00" {
		t.Fatalf("threshold %+v", line)
	}
	for _, in := range line.Inputs {
		if in.Name == "band_low" && in.Value != "400.00" {
			t.Fatalf("band %s", in.Value)
		}
	}
}

func TestDeriveAgreesWithPassingGST(t *testing.T) {
	inv := docklands()
	inv.GSTAmount = decimal.RequireFromString("20.00")
	inv.TotalIncGST = decimal.RequireFromString("220.00")
	view := Derive("item-clean", Context{Invoice: inv})
	for _, id := range []string{"gst", "ex_gst", "total"} {
		line := findLine(t, view, id)
		if !line.Match {
			t.Fatalf("%s did not match: %+v", id, line)
		}
	}
	if CheckGSTArith(inv).Verdict != domain.VerdictPass {
		t.Fatal("expected the check to pass")
	}
}
