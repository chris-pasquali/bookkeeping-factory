-- Bookkeeping Factory schema — multi-client from day one.
-- Append-only provenance; TFNs never stored outside tfn_vault.

CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE IF NOT EXISTS tenant (
    id              TEXT PRIMARY KEY,
    name            TEXT NOT NULL,
    practice_abn    TEXT,
    tpb_registration TEXT,
    settings        JSONB NOT NULL DEFAULT '{}',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS client (
    id              TEXT PRIMARY KEY,
    tenant_id       TEXT NOT NULL REFERENCES tenant(id),
    name            TEXT NOT NULL,
    abn             TEXT,
    acn             TEXT,
    entity_type     TEXT NOT NULL DEFAULT 'company',
    gst_registered  BOOLEAN NOT NULL DEFAULT true,
    gst_cycle       TEXT NOT NULL DEFAULT 'quarterly',
    classification  TEXT NOT NULL DEFAULT 'business',
    consent_rev_id  TEXT,
    status          TEXT NOT NULL DEFAULT 'active',
    onboarded_at    TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS client_tenant_idx ON client(tenant_id);

CREATE TABLE IF NOT EXISTS consent_rev (
    id              TEXT PRIMARY KEY,
    client_id       TEXT NOT NULL REFERENCES client(id),
    providers       JSONB NOT NULL DEFAULT '[]',
    jurisdictions   JSONB NOT NULL DEFAULT '[]',
    cross_client_opt_in BOOLEAN NOT NULL DEFAULT false,
    signed_by       TEXT,
    signed_at       TIMESTAMPTZ,
    document_ref    TEXT,
    expires_at      TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS consent_rev_client_idx ON consent_rev(client_id);

CREATE TABLE IF NOT EXISTS entity_file (
    id              TEXT PRIMARY KEY,
    client_id       TEXT NOT NULL REFERENCES client(id),
    ledger          TEXT NOT NULL DEFAULT 'xero',
    tenant_ref      TEXT,
    connector_auth_ref TEXT,
    capabilities_snapshot JSONB NOT NULL DEFAULT '{}',
    last_sync_at    TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS document (
    id              TEXT PRIMARY KEY,
    client_id       TEXT NOT NULL REFERENCES client(id),
    object_ref      TEXT NOT NULL,
    sha256          TEXT NOT NULL,
    perceptual_hash TEXT,
    mime            TEXT,
    received_via    TEXT,
    received_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    retention_until TIMESTAMPTZ,
    plaintext_scrubbed BOOLEAN NOT NULL DEFAULT true
);
CREATE INDEX IF NOT EXISTS document_client_idx ON document(client_id);

CREATE TABLE IF NOT EXISTS "case" (
    id              TEXT PRIMARY KEY,
    client_id       TEXT NOT NULL REFERENCES client(id),
    case_type       TEXT NOT NULL,
    status          TEXT NOT NULL DEFAULT 'received',
    classification_snapshot TEXT,
    budget_usd      NUMERIC(12,4) DEFAULT 0,
    spent_usd       NUMERIC(12,4) DEFAULT 0,
    item_count      INT NOT NULL DEFAULT 0,
    deadline_at     TIMESTAMPTZ,
    priority        INT NOT NULL DEFAULT 0,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS case_client_idx ON "case"(client_id);

CREATE TABLE IF NOT EXISTS item (
    id              TEXT PRIMARY KEY,
    case_id         TEXT NOT NULL REFERENCES "case"(id),
    client_id       TEXT NOT NULL REFERENCES client(id),
    kind            TEXT NOT NULL DEFAULT 'ap_invoice',
    source_ref      TEXT,
    extraction      JSONB NOT NULL DEFAULT '{}',
    decision        JSONB NOT NULL DEFAULT '{}',
    confidence      NUMERIC(6,4),
    check_results   JSONB NOT NULL DEFAULT '[]',
    status          TEXT NOT NULL DEFAULT 'pending_review',
    amount_aud      NUMERIC(14,2),
    account         TEXT,
    tax_code        TEXT,
    staged_ref      TEXT,
    classification  TEXT,
    review_seconds  NUMERIC(10,3),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS item_case_idx ON item(case_id);
CREATE INDEX IF NOT EXISTS item_client_idx ON item(client_id);
CREATE INDEX IF NOT EXISTS item_status_idx ON item(status);

CREATE TABLE IF NOT EXISTS check_result (
    id              TEXT PRIMARY KEY,
    item_id         TEXT REFERENCES item(id),
    check_id        TEXT NOT NULL,
    verdict         TEXT NOT NULL,
    computed        JSONB NOT NULL DEFAULT '{}',
    expected        JSONB NOT NULL DEFAULT '{}',
    detail          TEXT,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS check_result_item_idx ON check_result(item_id);

CREATE TABLE IF NOT EXISTS approval (
    id              TEXT PRIMARY KEY,
    case_id         TEXT REFERENCES "case"(id),
    client_id       TEXT NOT NULL REFERENCES client(id),
    item_ids        JSONB NOT NULL DEFAULT '[]',
    batch_group     TEXT,
    approver_id     TEXT NOT NULL,
    approver_role   TEXT NOT NULL DEFAULT 'bookkeeper',
    tpb_registration TEXT,
    decision        TEXT NOT NULL,
    reason_codes    JSONB NOT NULL DEFAULT '[]',
    note            TEXT,
    rendered_payload_sha256 TEXT NOT NULL,
    attested        BOOLEAN NOT NULL DEFAULT false,
    approved_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Append-only evidence / provenance store (no UPDATE/DELETE grants for app role).
CREATE TABLE IF NOT EXISTS provenance (
    id              BIGSERIAL PRIMARY KEY,
    item_id         TEXT NOT NULL,
    client_id       TEXT NOT NULL,
    record          JSONB NOT NULL,
    prev_hash       TEXT,
    hash            TEXT NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS provenance_item_idx ON provenance(item_id);
CREATE INDEX IF NOT EXISTS provenance_client_idx ON provenance(client_id);

CREATE TABLE IF NOT EXISTS tfn_vault (
    token           TEXT PRIMARY KEY,
    subject_ref     TEXT,
    client_id       TEXT,
    ciphertext      BYTEA NOT NULL,
    key_id          TEXT NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS tfn_access_log (
    id              BIGSERIAL PRIMARY KEY,
    token           TEXT NOT NULL,
    accessor        TEXT NOT NULL,
    purpose         TEXT NOT NULL,
    at              TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS account_chart (
    client_id       TEXT NOT NULL REFERENCES client(id),
    code            TEXT NOT NULL,
    name            TEXT NOT NULL,
    active          BOOLEAN NOT NULL DEFAULT true,
    gated           BOOLEAN NOT NULL DEFAULT false,
    system_account  BOOLEAN NOT NULL DEFAULT false,
    allowed_tax_codes TEXT[] NOT NULL DEFAULT ARRAY['GST','FRE','BAS Excluded'],
    PRIMARY KEY (client_id, code)
);

CREATE TABLE IF NOT EXISTS review_timing (
    id              BIGSERIAL PRIMARY KEY,
    item_id         TEXT NOT NULL,
    client_id       TEXT NOT NULL,
    reviewer_id     TEXT NOT NULL,
    seconds         NUMERIC(10,3) NOT NULL,
    recorded_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
