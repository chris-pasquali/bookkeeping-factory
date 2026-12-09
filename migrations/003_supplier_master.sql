-- Supplier master and payment history, one row-set per client.
-- Bank details are vault tokens (bsb:… / acct:…). Raw BSB and account
-- numbers are not columns in this schema.

CREATE TABLE IF NOT EXISTS supplier_master (
    client_id       TEXT NOT NULL REFERENCES client(id),
    supplier_abn    TEXT NOT NULL,
    name            TEXT NOT NULL,
    bsb_token       TEXT NOT NULL DEFAULT '',
    account_token   TEXT NOT NULL DEFAULT '',
    typical_amount  NUMERIC(14,2) NOT NULL DEFAULT 0,
    payment_count   INT NOT NULL DEFAULT 0,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (client_id, supplier_abn)
);

CREATE TABLE IF NOT EXISTS supplier_payment (
    id              BIGSERIAL PRIMARY KEY,
    client_id       TEXT NOT NULL REFERENCES client(id),
    supplier_abn    TEXT NOT NULL,
    supplier_name   TEXT NOT NULL,
    invoice_number  TEXT NOT NULL,
    amount          NUMERIC(14,2) NOT NULL,
    issue_date      DATE NOT NULL,
    bsb_token       TEXT NOT NULL DEFAULT '',
    account_token   TEXT NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS supplier_payment_client_idx ON supplier_payment (client_id, supplier_abn);
