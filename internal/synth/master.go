package synth

import (
	"fmt"
	"time"

	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/chris-pasquali/bookkeeping-factory/internal/store"
	"github.com/chris-pasquali/bookkeeping-factory/internal/tfn"
	"github.com/shopspring/decimal"
)

type demoPayment struct {
	Client   string
	Supplier string
	Number   string
	Date     string
	Amount   string
}

// demoPaymentHistory is paid history that is not in the review queue.
// The split case (ES-88) sits just under $1,000 beside these two.
func demoPaymentHistory() []demoPayment {
	return []demoPayment{
		{Client: clientBanksia, Supplier: "Eagle Street Catering Pty Ltd", Number: "ES-70", Date: "2026-11-09", Amount: "905.00"},
		{Client: clientBanksia, Supplier: "Eagle Street Catering Pty Ltd", Number: "ES-71", Date: "2026-11-18", Amount: "910.00"},
	}
}

// InstallSupplierMaster writes this firm's supplier master and payment history.
// Bank details are tokenised with vault and only the tokens are stored.
// A client that is not in the store is skipped, so a smaller Postgres seed
// does not fail. Rows are always stored under that supplier's own client.
func InstallSupplierMaster(st store.Store, vault *tfn.Vault) error {
	if vault == nil {
		return fmt.Errorf("supplier master: vault is required")
	}
	byName := map[string]demoSupplier{}
	for _, s := range demoSuppliers() {
		byName[s.Name] = s
	}
	clientOf := map[string]string{}
	for _, inv := range demoInvoices() {
		s, ok := byName[inv.Supplier]
		if !ok || s.NewSupplier {
			continue
		}
		if _, seen := clientOf[inv.Supplier]; !seen {
			clientOf[inv.Supplier] = inv.Client
		}
	}
	for name, clientID := range clientOf {
		if _, ok := st.Client(clientID); !ok {
			continue
		}
		s := byName[name]
		if err := putMaster(st, vault, clientID, s); err != nil {
			return err
		}
	}
	for _, h := range demoPaymentHistory() {
		if _, ok := st.Client(h.Client); !ok {
			continue
		}
		s, ok := byName[h.Supplier]
		if !ok {
			return fmt.Errorf("supplier master: unknown history supplier %s", h.Supplier)
		}
		bsbTok, acctTok, err := bankTokens(vault, s.BSB, s.Account)
		if err != nil {
			return err
		}
		amount, err := decimal.NewFromString(h.Amount)
		if err != nil {
			return err
		}
		issued, err := time.Parse("2006-01-02", h.Date)
		if err != nil {
			return err
		}
		if err := st.AddSupplierPayment(domain.SupplierPayment{
			ClientID:      h.Client,
			SupplierName:  s.Name,
			SupplierABN:   s.ABN,
			InvoiceNumber: h.Number,
			Amount:        amount,
			IssueDate:     issued,
			BSBToken:      bsbTok,
			AccountToken:  acctTok,
		}); err != nil {
			return err
		}
	}
	return nil
}

func putMaster(st store.Store, vault *tfn.Vault, clientID string, s demoSupplier) error {
	bsbTok, acctTok, err := bankTokens(vault, s.BSB, s.Account)
	if err != nil {
		return err
	}
	typical := decimal.Zero
	if s.Typical != "" {
		typical, err = decimal.NewFromString(s.Typical)
		if err != nil {
			return err
		}
	}
	return st.UpsertSupplier(domain.SupplierMaster{
		ClientID:      clientID,
		Name:          s.Name,
		ABN:           s.ABN,
		BSBToken:      bsbTok,
		AccountToken:  acctTok,
		TypicalAmount: typical,
	})
}

func bankTokens(vault *tfn.Vault, bsb, account string) (string, string, error) {
	var bsbTok, acctTok string
	if d := digits(bsb); d != "" {
		tok, err := vault.Put("bsb", d)
		if err != nil {
			return "", "", err
		}
		bsbTok = tok
	}
	if d := digits(account); d != "" {
		tok, err := vault.Put("acct", d)
		if err != nil {
			return "", "", err
		}
		acctTok = tok
	}
	return bsbTok, acctTok, nil
}
