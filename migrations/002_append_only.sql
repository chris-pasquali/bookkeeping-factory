-- Columns the review queue reads back, and database-enforced append-only
-- provenance and approval records. Safe to re-run.

ALTER TABLE item ADD COLUMN IF NOT EXISTS source_text TEXT NOT NULL DEFAULT '';
ALTER TABLE item ADD COLUMN IF NOT EXISTS staged_ledger_id TEXT;
ALTER TABLE item ADD COLUMN IF NOT EXISTS staged_bill JSONB;
ALTER TABLE item ADD COLUMN IF NOT EXISTS decision_reason TEXT;
ALTER TABLE item ADD COLUMN IF NOT EXISTS decision_note TEXT;

CREATE OR REPLACE FUNCTION forbid_mutation() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION '% on % is forbidden', TG_OP, TG_TABLE_NAME;
END;
$$;

DROP TRIGGER IF EXISTS provenance_append_only ON provenance;
CREATE TRIGGER provenance_append_only
    BEFORE UPDATE OR DELETE ON provenance
    FOR EACH ROW EXECUTE FUNCTION forbid_mutation();

DROP TRIGGER IF EXISTS approval_append_only ON approval;
CREATE TRIGGER approval_append_only
    BEFORE UPDATE OR DELETE ON approval
    FOR EACH ROW EXECUTE FUNCTION forbid_mutation();
