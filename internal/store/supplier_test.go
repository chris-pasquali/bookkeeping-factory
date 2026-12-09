package store

import (
	"strings"
	"testing"
	"time"

	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/shopspring/decimal"
)

func TestSupplierMasterStaysInsideTheClient(t *testing.T) {
	m := NewMemory()
	harbour := "01JBKFAC000000000000000101"
	redgum := "01JBKFAC000000000000000102"
	err := m.UpsertSupplier(domain.SupplierMaster{
		ClientID:      harbour,
		Name:          "Northside Plumbing & Gas Pty Ltd",
		ABN:           "84 001 234 609",
		BSBToken:      "bsb:abc123",
		AccountToken:  "acct:def456",
		TypicalAmount: decimal.RequireFromString("528.00"),
	})
	if err != nil {
		t.Fatal(err)
	}
	err = m.AddSupplierPayment(domain.SupplierPayment{
		ClientID:      harbour,
		SupplierName:  "Northside Plumbing & Gas Pty Ltd",
		SupplierABN:   "84001234609",
		InvoiceNumber: "NS-100",
		Amount:        decimal.RequireFromString("528.00"),
		IssueDate:     time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC),
		BSBToken:      "bsb:abc123",
		AccountToken:  "acct:def456",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := m.ListSuppliers(redgum); len(got) != 0 {
		t.Fatalf("Redgum saw %d Harbour suppliers", len(got))
	}
	if got := m.ListSupplierPayments(redgum); len(got) != 0 {
		t.Fatalf("Redgum saw %d Harbour payments", len(got))
	}
	if len(m.ListSuppliers("")) != 0 || len(m.ListSupplierPayments("")) != 0 {
		t.Fatal("blank client id listed suppliers")
	}
	got := m.ListSuppliers(harbour)
	if len(got) != 1 || got[0].ABN != "84001234609" {
		t.Fatalf("harbour master %+v", got)
	}
	if strings.Contains(got[0].BSBToken, "-") || !strings.HasPrefix(got[0].BSBToken, "bsb:") {
		t.Fatalf("master bank field is not a token: %s", got[0].BSBToken)
	}
}
