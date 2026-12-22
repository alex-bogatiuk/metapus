-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));

CREATE SEQUENCE sys_operation_queue_position_seq;

CREATE TABLE sys_operations (
    id UUID PRIMARY KEY,
    kind TEXT NOT NULL CHECK (kind <> ''),
    queue_key TEXT NOT NULL CHECK (queue_key <> ''),
    author_id UUID NOT NULL,
    file_info JSONB NOT NULL DEFAULT '{}',
    status TEXT NOT NULL CHECK (status IN (
        'uploading', 'queued', 'running', 'cancel_requested', 'checked',
        'completed', 'failed', 'cancelled', 'expired'
    )),
    options JSONB NOT NULL DEFAULT '{}',
    phase TEXT NOT NULL DEFAULT '',
    bytes_read BIGINT NOT NULL DEFAULT 0,
    rows BIGINT NOT NULL DEFAULT 0,
    applied BIGINT NOT NULL DEFAULT 0,
    result JSONB NOT NULL DEFAULT 'null',
    checkpoint BIGINT NOT NULL DEFAULT 0 CHECK (checkpoint >= 0),
    error_count BIGINT NOT NULL DEFAULT 0,
    -- The counters as of the last committed batch: a resumed attempt continues
    -- from them, while rows, applied and error_count follow the running attempt.
    saved_rows BIGINT NOT NULL DEFAULT 0,
    saved_applied BIGINT NOT NULL DEFAULT 0,
    saved_error_count BIGINT NOT NULL DEFAULT 0,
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
    cancelled_by UUID,
    CHECK ((queued_at IS NULL) = (queue_position IS NULL))
);
CREATE INDEX idx_operations_queue ON sys_operations (kind, queue_key, queue_position)
    WHERE status IN ('queued', 'running', 'cancel_requested');
CREATE INDEX idx_operations_journal ON sys_operations (kind, queue_key, created_at DESC, id DESC);
CREATE INDEX idx_operations_recent ON sys_operations (kind, created_at DESC, id DESC);
CREATE INDEX idx_operations_uploads ON sys_operations (last_activity_at) WHERE status = 'uploading';
CREATE INDEX idx_operations_finished ON sys_operations (finished_at) WHERE finished_at IS NOT NULL;

CREATE TABLE sys_temporary_files (
    id UUID PRIMARY KEY,
    owner_id UUID NOT NULL,
    operation_id UUID UNIQUE REFERENCES sys_operations(id) ON DELETE CASCADE,
    file_name TEXT NOT NULL,
    file_size BIGINT NOT NULL CHECK (file_size > 0),
    sha256 BYTEA NOT NULL CHECK (octet_length(sha256) = 32),
    chunks INTEGER NOT NULL CHECK (chunks > 0),
    last_activity_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX idx_temporary_files_expiry ON sys_temporary_files (last_activity_at) WHERE operation_id IS NULL;

CREATE TABLE sys_temporary_file_chunks (
    file_id UUID NOT NULL REFERENCES sys_temporary_files(id) ON DELETE CASCADE,
    n INTEGER NOT NULL CHECK (n >= 0),
    size INTEGER NOT NULL CHECK (size > 0 AND size <= 4194304),
    sha256 BYTEA NOT NULL CHECK (octet_length(sha256) = 32),
    data BYTEA NOT NULL CHECK (octet_length(data) = size),
    PRIMARY KEY (file_id, n)
);

CREATE TABLE sys_operation_errors (
    operation_id UUID NOT NULL REFERENCES sys_operations(id) ON DELETE CASCADE,
    seq INTEGER NOT NULL CHECK (seq > 0),
    line INTEGER NOT NULL CHECK (line >= 0),
    "column" TEXT NOT NULL,
    code TEXT NOT NULL,
    message TEXT NOT NULL,
    PRIMARY KEY (operation_id, seq)
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE sys_operation_errors;
DROP TABLE sys_temporary_file_chunks;
DROP TABLE sys_temporary_files;
DROP TABLE sys_operations;
DROP SEQUENCE sys_operation_queue_position_seq;
-- +goose StatementEnd
