package store

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/chris-pasquali/bookkeeping-factory/internal/domain"
	"github.com/shopspring/decimal"
)

func (p *Postgres) UpsertClient(c domain.Client) error {
	if c.ID == "" {
		return errors.New("client id is required")
	}
	if c.GSTCycle == "" {
		c.GSTCycle = domain.GSTCycleQuarter
	}
	if c.GSTBasis == "" {
		c.GSTBasis = domain.GSTBasisAccrual
	}
	_, err := p.pool.Exec(context.Background(), `
		INSERT INTO client (id, tenant_id, name, abn, entity_type, gst_registered, gst_cycle, gst_basis, consent_rev_id, status)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		ON CONFLICT (id) DO UPDATE SET
			name=EXCLUDED.name, abn=EXCLUDED.abn, entity_type=EXCLUDED.entity_type,
			gst_registered=EXCLUDED.gst_registered, gst_cycle=EXCLUDED.gst_cycle, gst_basis=EXCLUDED.gst_basis,
			consent_rev_id=EXCLUDED.consent_rev_id, status=EXCLUDED.status`,
		c.ID, c.TenantID, c.Name, c.ABN, c.EntityType, c.GSTRegistered, c.GSTCycle, c.GSTBasis, nullIfEmpty(c.ConsentRevID), c.Status)
	return err
}

func (p *Postgres) ListSales(clientID string) []domain.Sale {
	rows, err := p.pool.Query(context.Background(), `
		SELECT id, client_id, invoice_number, customer_name, COALESCE(customer_abn,''), issue_date, COALESCE(payment_date,''),
			COALESCE(description,''), amount_ex_gst::text, gst_amount::text, total_inc_gst::text, tax_code, status
		FROM sale WHERE ($1='' OR client_id=$1) ORDER BY id`, clientID)
	if err != nil {
		return []domain.Sale{}
	}
	defer rows.Close()
	out := []domain.Sale{}
	for rows.Next() {
		var s domain.Sale
		var ex, gst, total string
		if err := rows.Scan(&s.ID, &s.ClientID, &s.InvoiceNumber, &s.CustomerName, &s.CustomerABN, &s.IssueDate, &s.PaymentDate, &s.Description, &ex, &gst, &total, &s.TaxCode, &s.Status); err != nil {
			return out
		}
		s.AmountExGST, _ = decimal.NewFromString(ex)
		s.GSTAmount, _ = decimal.NewFromString(gst)
		s.TotalIncGST, _ = decimal.NewFromString(total)
		out = append(out, s)
	}
	return out
}

func (p *Postgres) UpsertSale(s domain.Sale) error {
	if s.ID == "" || s.ClientID == "" {
		return errors.New("sale id and client_id are required")
	}
	_, err := p.pool.Exec(context.Background(), `
		INSERT INTO sale (id, client_id, invoice_number, customer_name, customer_abn, issue_date, payment_date, description, amount_ex_gst, gst_amount, total_inc_gst, tax_code, status)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
		ON CONFLICT (id) DO UPDATE SET
			invoice_number=EXCLUDED.invoice_number, customer_name=EXCLUDED.customer_name, customer_abn=EXCLUDED.customer_abn,
			issue_date=EXCLUDED.issue_date, payment_date=EXCLUDED.payment_date, description=EXCLUDED.description,
			amount_ex_gst=EXCLUDED.amount_ex_gst, gst_amount=EXCLUDED.gst_amount, total_inc_gst=EXCLUDED.total_inc_gst,
			tax_code=EXCLUDED.tax_code, status=EXCLUDED.status`,
		s.ID, s.ClientID, s.InvoiceNumber, s.CustomerName, nullIfEmpty(s.CustomerABN), s.IssueDate, nullIfEmpty(s.PaymentDate), s.Description,
		s.AmountExGST.StringFixed(2), s.GSTAmount.StringFixed(2), s.TotalIncGST.StringFixed(2), s.TaxCode, s.Status)
	return err
}

func (p *Postgres) ListCapitalPurchases(clientID string) []domain.CapitalPurchase {
	rows, err := p.pool.Query(context.Background(), `
		SELECT id, client_id, invoice_number, supplier_name, COALESCE(supplier_abn,''), issue_date, COALESCE(payment_date,''),
			COALESCE(description,''), amount_ex_gst::text, gst_amount::text, total_inc_gst::text, tax_code, status
		FROM capital_purchase WHERE ($1='' OR client_id=$1) ORDER BY id`, clientID)
	if err != nil {
		return []domain.CapitalPurchase{}
	}
	defer rows.Close()
	out := []domain.CapitalPurchase{}
	for rows.Next() {
		var s domain.CapitalPurchase
		var ex, gst, total string
		if err := rows.Scan(&s.ID, &s.ClientID, &s.InvoiceNumber, &s.SupplierName, &s.SupplierABN, &s.IssueDate, &s.PaymentDate, &s.Description, &ex, &gst, &total, &s.TaxCode, &s.Status); err != nil {
			return out
		}
		s.AmountExGST, _ = decimal.NewFromString(ex)
		s.GSTAmount, _ = decimal.NewFromString(gst)
		s.TotalIncGST, _ = decimal.NewFromString(total)
		out = append(out, s)
	}
	return out
}

func (p *Postgres) UpsertCapitalPurchase(s domain.CapitalPurchase) error {
	if s.ID == "" || s.ClientID == "" {
		return errors.New("capital purchase id and client_id are required")
	}
	_, err := p.pool.Exec(context.Background(), `
		INSERT INTO capital_purchase (id, client_id, invoice_number, supplier_name, supplier_abn, issue_date, payment_date, description, amount_ex_gst, gst_amount, total_inc_gst, tax_code, status)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
		ON CONFLICT (id) DO UPDATE SET
			invoice_number=EXCLUDED.invoice_number, supplier_name=EXCLUDED.supplier_name, supplier_abn=EXCLUDED.supplier_abn,
			issue_date=EXCLUDED.issue_date, payment_date=EXCLUDED.payment_date, description=EXCLUDED.description,
			amount_ex_gst=EXCLUDED.amount_ex_gst, gst_amount=EXCLUDED.gst_amount, total_inc_gst=EXCLUDED.total_inc_gst,
			tax_code=EXCLUDED.tax_code, status=EXCLUDED.status`,
		s.ID, s.ClientID, s.InvoiceNumber, s.SupplierName, nullIfEmpty(s.SupplierABN), s.IssueDate, nullIfEmpty(s.PaymentDate), s.Description,
		s.AmountExGST.StringFixed(2), s.GSTAmount.StringFixed(2), s.TotalIncGST.StringFixed(2), s.TaxCode, s.Status)
	return err
}

func (p *Postgres) ListPayroll(clientID string) []domain.PayrollLine {
	rows, err := p.pool.Query(context.Background(), `
		SELECT id, client_id, pay_date, gross_wages::text, amounts_withheld::text, COALESCE(description,'')
		FROM payroll_line WHERE ($1='' OR client_id=$1) ORDER BY id`, clientID)
	if err != nil {
		return []domain.PayrollLine{}
	}
	defer rows.Close()
	out := []domain.PayrollLine{}
	for rows.Next() {
		var s domain.PayrollLine
		var gross, withheld string
		if err := rows.Scan(&s.ID, &s.ClientID, &s.PayDate, &gross, &withheld, &s.Description); err != nil {
			return out
		}
		s.GrossWages, _ = decimal.NewFromString(gross)
		s.AmountsWithheld, _ = decimal.NewFromString(withheld)
		out = append(out, s)
	}
	return out
}

func (p *Postgres) UpsertPayroll(s domain.PayrollLine) error {
	if s.ID == "" || s.ClientID == "" {
		return errors.New("payroll id and client_id are required")
	}
	_, err := p.pool.Exec(context.Background(), `
		INSERT INTO payroll_line (id, client_id, pay_date, gross_wages, amounts_withheld, description)
		VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (id) DO UPDATE SET
			pay_date=EXCLUDED.pay_date, gross_wages=EXCLUDED.gross_wages, amounts_withheld=EXCLUDED.amounts_withheld, description=EXCLUDED.description`,
		s.ID, s.ClientID, s.PayDate, s.GrossWages.StringFixed(2), s.AmountsWithheld.StringFixed(2), s.Description)
	return err
}

func (p *Postgres) ListItemPayments(clientID string) []domain.ItemPayment {
	rows, err := p.pool.Query(context.Background(), `
		SELECT item_id, client_id, payment_date FROM item_payment WHERE ($1='' OR client_id=$1) ORDER BY item_id`, clientID)
	if err != nil {
		return []domain.ItemPayment{}
	}
	defer rows.Close()
	out := []domain.ItemPayment{}
	for rows.Next() {
		var s domain.ItemPayment
		if err := rows.Scan(&s.ItemID, &s.ClientID, &s.PaymentDate); err != nil {
			return out
		}
		out = append(out, s)
	}
	return out
}

func (p *Postgres) UpsertItemPayment(s domain.ItemPayment) error {
	if s.ItemID == "" || s.ClientID == "" {
		return errors.New("item payment requires item_id and client_id")
	}
	_, err := p.pool.Exec(context.Background(), `
		INSERT INTO item_payment (item_id, client_id, payment_date) VALUES ($1,$2,$3)
		ON CONFLICT (item_id) DO UPDATE SET payment_date=EXCLUDED.payment_date, client_id=EXCLUDED.client_id`,
		s.ItemID, s.ClientID, s.PaymentDate)
	return err
}

func (p *Postgres) GetBASWorkflow(clientID, periodID string) (domain.BASWorkflow, bool) {
	var raw []byte
	err := p.pool.QueryRow(context.Background(), `
		SELECT payload FROM bas_workflow WHERE client_id=$1 AND period_id=$2`, clientID, periodID).Scan(&raw)
	if err != nil {
		return domain.BASWorkflow{}, false
	}
	var w domain.BASWorkflow
	if err := json.Unmarshal(raw, &w); err != nil {
		return domain.BASWorkflow{}, false
	}
	return w, true
}

func (p *Postgres) SaveBASWorkflow(w domain.BASWorkflow) error {
	if w.ClientID == "" || w.PeriodID == "" {
		return errors.New("bas workflow requires client_id and period_id")
	}
	raw, err := json.Marshal(w)
	if err != nil {
		return err
	}
	_, err = p.pool.Exec(context.Background(), `
		INSERT INTO bas_workflow (client_id, period_id, state, payload, updated_at)
		VALUES ($1,$2,$3,$4, now())
		ON CONFLICT (client_id, period_id) DO UPDATE SET state=EXCLUDED.state, payload=EXCLUDED.payload, updated_at=now()`,
		w.ClientID, w.PeriodID, w.State, json.RawMessage(raw))
	return err
}
