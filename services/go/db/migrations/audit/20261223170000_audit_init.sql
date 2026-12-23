-- migrate:up
-- Audit trail: every event of every service, in a hash chain. Each record stores the SHA-256 of the
-- previous record plus its own content in canonical JSON (RFC 8785); GET /verify recomputes the chain.
-- The service role (audit_app) can only insert and read (infra/postgres/010_torre_init.sh), and the
-- triggers below refuse changes even from the owner. Tampering is detectable, not impossible: whoever
-- controls the whole database could rewrite the whole chain (docs/decisoes/0017).
CREATE TABLE audit_entries (
    seq             bigint PRIMARY KEY CHECK (seq > 0),
    event_id        uuid NOT NULL UNIQUE,
    topic           text NOT NULL,
    kafka_partition integer NOT NULL,
    kafka_offset    bigint NOT NULL,
    event_type      text NOT NULL,
    source          text NOT NULL,
    subject         text NOT NULL,
    correlation_id  uuid NOT NULL,
    actor_kind      text NOT NULL CHECK (actor_kind IN ('user', 'system')),
    actor_id        text NOT NULL,
    actor_name      text NOT NULL,
    action          text NOT NULL,
    outcome         text CHECK (outcome IN ('ALLOWED', 'DENIED', 'FAILED')),
    occurred_at     timestamptz NOT NULL,
    recorded_at     timestamptz NOT NULL,
    content         text NOT NULL,
    prev_hash       text NOT NULL CHECK (prev_hash ~ '^[0-9a-f]{64}$'),
    hash            text NOT NULL CHECK (hash ~ '^[0-9a-f]{64}$')
);
CREATE INDEX audit_entries_correlation ON audit_entries (correlation_id, occurred_at);
CREATE INDEX audit_entries_type ON audit_entries (event_type, seq);

CREATE FUNCTION forbid_audit_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'a trilha de auditoria só recebe inserção' USING ERRCODE = 'insufficient_privilege';
END $$;

CREATE TRIGGER audit_entries_append_only BEFORE UPDATE OR DELETE ON audit_entries
    FOR EACH ROW EXECUTE FUNCTION forbid_audit_change();
CREATE TRIGGER audit_entries_no_truncate BEFORE TRUNCATE ON audit_entries
    FOR EACH STATEMENT EXECUTE FUNCTION forbid_audit_change();

REVOKE UPDATE, DELETE, TRUNCATE ON audit_entries FROM audit_app;

-- migrate:down
DROP TABLE audit_entries;
DROP FUNCTION forbid_audit_change();
