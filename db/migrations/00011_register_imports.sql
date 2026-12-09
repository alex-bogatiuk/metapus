-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));

CREATE SEQUENCE sys_register_import_queue_position_seq;

CREATE TABLE sys_register_imports (
    id UUID PRIMARY KEY,
    register_key TEXT NOT NULL,
    author_id UUID NOT NULL,
    file_name TEXT NOT NULL,
    file_size BIGINT NOT NULL CHECK (file_size > 0),
    sha256 BYTEA NOT NULL CHECK (octet_length(sha256) = 32),
    chunks INTEGER NOT NULL CHECK (chunks > 0),
    status TEXT NOT NULL CHECK (status IN (
        'uploading', 'queued', 'running', 'cancel_requested', 'checked',
        'completed', 'failed', 'cancelled', 'expired'
    )),
    options JSONB NOT NULL DEFAULT '{}',
    phase TEXT NOT NULL DEFAULT '',
    bytes_read BIGINT NOT NULL DEFAULT 0,
    rows BIGINT NOT NULL DEFAULT 0,
    applied BIGINT NOT NULL DEFAULT 0,
    written BIGINT NOT NULL DEFAULT 0,
    deleted BIGINT NOT NULL DEFAULT 0,
    would_write BIGINT NOT NULL DEFAULT 0,
    would_delete BIGINT NOT NULL DEFAULT 0,
    error_count BIGINT NOT NULL DEFAULT 0,
    run INTEGER NOT NULL DEFAULT 0,
    failures INTEGER NOT NULL DEFAULT 0,
    claim_token UUID,
    lease_until TIMESTAMPTZ,
    retry_at TIMESTAMPTZ,
    last_activity_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    queued_at TIMESTAMPTZ,
    queue_position BIGINT,
    started_at TIMESTAMPTZ,
    finished_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    error_code TEXT NOT NULL DEFAULT '',
    error_message TEXT NOT NULL DEFAULT '',
    CHECK ((queued_at IS NULL) = (queue_position IS NULL))
);
CREATE INDEX idx_register_imports_queue ON sys_register_imports (register_key, queue_position)
    WHERE status IN ('queued', 'running', 'cancel_requested');
CREATE INDEX idx_register_imports_journal ON sys_register_imports (register_key, created_at DESC, id DESC);
CREATE INDEX idx_register_imports_uploads ON sys_register_imports (last_activity_at) WHERE status = 'uploading';
CREATE INDEX idx_register_imports_finished ON sys_register_imports (finished_at) WHERE finished_at IS NOT NULL;

CREATE TABLE sys_register_import_chunks (
    import_id UUID NOT NULL REFERENCES sys_register_imports(id) ON DELETE CASCADE,
    n INTEGER NOT NULL CHECK (n >= 0),
    size INTEGER NOT NULL CHECK (size > 0 AND size <= 4194304),
    sha256 BYTEA NOT NULL CHECK (octet_length(sha256) = 32),
    data BYTEA NOT NULL CHECK (octet_length(data) = size),
    PRIMARY KEY (import_id, n)
);

CREATE TABLE sys_register_import_errors (
    import_id UUID NOT NULL REFERENCES sys_register_imports(id) ON DELETE CASCADE,
    seq INTEGER NOT NULL CHECK (seq > 0),
    line INTEGER NOT NULL CHECK (line >= 0),
    "column" TEXT NOT NULL,
    code TEXT NOT NULL,
    message TEXT NOT NULL,
    PRIMARY KEY (import_id, seq)
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE sys_register_import_errors;
DROP TABLE sys_register_import_chunks;
DROP TABLE sys_register_imports;
DROP SEQUENCE sys_register_import_queue_position_seq;
-- +goose StatementEnd
