-- BAS sales, capital purchases, optional payroll, cash-basis payment dates,
-- client GST cycle/basis, and persisted BAS workflows. Safe to re-run.

ALTER TABLE client ADD COLUMN IF NOT EXISTS gst_basis TEXT NOT NULL DEFAULT 'accrual';

CREATE TABLE IF NOT EXISTS sale (
    id              TEXT PRIMARY KEY,
    client_id       TEXT NOT NULL REFERENCES client(id),
    invoice_number  TEXT NOT NULL,
    customer_name   TEXT NOT NULL,
    customer_abn    TEXT,
    issue_date      TEXT NOT NULL,
    payment_date    TEXT,
    description     TEXT,
    amount_ex_gst   NUMERIC(14,2) NOT NULL,
    gst_amount      NUMERIC(14,2) NOT NULL,
    total_inc_gst   NUMERIC(14,2) NOT NULL,
    tax_code        TEXT NOT NULL,
    status          TEXT NOT NULL DEFAULT 'recorded'
);
CREATE INDEX IF NOT EXISTS sale_client_idx ON sale(client_id);

CREATE TABLE IF NOT EXISTS capital_purchase (
    id              TEXT PRIMARY KEY,
    client_id       TEXT NOT NULL REFERENCES client(id),
    invoice_number  TEXT NOT NULL,
    supplier_name   TEXT NOT NULL,
    supplier_abn    TEXT,
    issue_date      TEXT NOT NULL,
    payment_date    TEXT,
    description     TEXT,
    amount_ex_gst   NUMERIC(14,2) NOT NULL,
    gst_amount      NUMERIC(14,2) NOT NULL,
    total_inc_gst   NUMERIC(14,2) NOT NULL,
    tax_code        TEXT NOT NULL,
    status          TEXT NOT NULL DEFAULT 'recorded'
);
CREATE INDEX IF NOT EXISTS capital_purchase_client_idx ON capital_purchase(client_id);

CREATE TABLE IF NOT EXISTS payroll_line (
    id                  TEXT PRIMARY KEY,
    client_id           TEXT NOT NULL REFERENCES client(id),
    pay_date            TEXT NOT NULL,
    gross_wages         NUMERIC(14,2) NOT NULL,
    amounts_withheld    NUMERIC(14,2) NOT NULL,
    description         TEXT
);
CREATE INDEX IF NOT EXISTS payroll_line_client_idx ON payroll_line(client_id);

CREATE TABLE IF NOT EXISTS item_payment (
    item_id         TEXT PRIMARY KEY,
    client_id       TEXT NOT NULL REFERENCES client(id),
    payment_date    TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS item_payment_client_idx ON item_payment(client_id);

CREATE TABLE IF NOT EXISTS bas_workflow (
    client_id       TEXT NOT NULL REFERENCES client(id),
    period_id       TEXT NOT NULL,
    state           TEXT NOT NULL,
    payload         JSONB NOT NULL DEFAULT '{}',
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (client_id, period_id)
);
