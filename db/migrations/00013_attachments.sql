-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));

-- Files kept with a catalog item or a document. The owner is named by its
-- entity key: it lives in a table of the platform, a configuration or an
-- add-on, so no foreign key can point at it. Whoever deletes the owner deletes
-- its files in the same transaction. A removed file keeps its content until
-- the retention ends, so it can be restored.
CREATE TABLE sys_attachments (
    id UUID PRIMARY KEY,
    owner_type TEXT NOT NULL CHECK (owner_type <> ''),
    owner_id UUID NOT NULL,
    file_name TEXT NOT NULL CHECK (file_name <> ''),
    media_type TEXT NOT NULL CHECK (media_type <> ''),
    file_size BIGINT NOT NULL CHECK (file_size > 0),
    sha256 BYTEA NOT NULL CHECK (octet_length(sha256) = 32),
    chunks INTEGER NOT NULL CHECK (chunks > 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    created_by UUID NOT NULL,
    removed_at TIMESTAMPTZ,
    removed_by UUID,
    CHECK ((removed_at IS NULL) = (removed_by IS NULL))
);
CREATE INDEX idx_attachments_owner ON sys_attachments (owner_type, owner_id, created_at);
CREATE INDEX idx_attachments_removed ON sys_attachments (removed_at) WHERE removed_at IS NOT NULL;

CREATE TABLE sys_attachment_chunks (
    attachment_id UUID NOT NULL REFERENCES sys_attachments(id) ON DELETE CASCADE,
    n INTEGER NOT NULL CHECK (n >= 0),
    -- Photographs and PDF files are compressed already.
    data BYTEA STORAGE EXTERNAL NOT NULL CHECK (octet_length(data) > 0),
    PRIMARY KEY (attachment_id, n)
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE sys_attachment_chunks;
DROP TABLE sys_attachments;
-- +goose StatementEnd
