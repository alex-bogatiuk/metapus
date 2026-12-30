-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
CREATE TABLE equipment_contacts (
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    agent_id UUID NOT NULL,
    last_seen_at TIMESTAMPTZ NOT NULL,
    agent_version TEXT NOT NULL CHECK (btrim(agent_version) <> ''),
    PRIMARY KEY (tenant_id, agent_id)
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE equipment_contacts;
-- +goose StatementEnd
