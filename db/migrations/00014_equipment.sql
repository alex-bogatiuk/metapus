-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));

CREATE TABLE sys_equipment_workplaces (
    id UUID PRIMARY KEY,
    organization_id UUID NOT NULL REFERENCES cat_organizations(id),
    code TEXT NOT NULL CHECK (btrim(code) <> ''),
    name TEXT NOT NULL CHECK (btrim(name) <> ''),
    enabled BOOLEAN NOT NULL DEFAULT true,
    binding_version BIGINT NOT NULL DEFAULT 1 CHECK (binding_version > 0),
    UNIQUE (organization_id, code)
);

CREATE TABLE sys_equipment_assignments (
    equipment_workplace_id UUID NOT NULL REFERENCES sys_equipment_workplaces(id),
    user_id UUID NOT NULL REFERENCES auth_users(id),
    PRIMARY KEY (equipment_workplace_id, user_id)
);
CREATE INDEX idx_equipment_assignments_user ON sys_equipment_assignments (user_id);

CREATE TABLE sys_equipment_agents (
    id UUID PRIMARY KEY,
    equipment_workplace_id UUID NOT NULL REFERENCES sys_equipment_workplaces(id),
    secret_digest BYTEA NOT NULL CHECK (octet_length(secret_digest) = 32),
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','active','revoked')),
    generation BIGINT NOT NULL DEFAULT 1 CHECK (generation > 0),
    UNIQUE (equipment_workplace_id, id)
);
CREATE UNIQUE INDEX idx_equipment_active_agent ON sys_equipment_agents (equipment_workplace_id)
    WHERE status = 'active';

CREATE TABLE sys_equipment_pairings (
    id UUID PRIMARY KEY,
    equipment_workplace_id UUID NOT NULL REFERENCES sys_equipment_workplaces(id),
    initiator_user_id UUID NOT NULL REFERENCES auth_users(id),
    code_digest BYTEA NOT NULL UNIQUE CHECK (octet_length(code_digest) = 32),
    expires_at TIMESTAMPTZ NOT NULL,
    tries INTEGER NOT NULL DEFAULT 0 CHECK (tries >= 0),
    status TEXT NOT NULL DEFAULT 'issued' CHECK (status IN ('issued','pending','approved','expired','revoked')),
    equipment_agent_id UUID UNIQUE,
    FOREIGN KEY (equipment_workplace_id, equipment_agent_id)
        REFERENCES sys_equipment_agents(equipment_workplace_id, id),
    CHECK (status NOT IN ('pending','approved') OR equipment_agent_id IS NOT NULL),
    CHECK (status <> 'issued' OR equipment_agent_id IS NULL)
);
CREATE INDEX idx_equipment_pairings_due ON sys_equipment_pairings (expires_at)
    WHERE status IN ('issued','pending');

CREATE TABLE sys_equipment_devices (
    id UUID PRIMARY KEY,
    equipment_workplace_id UUID NOT NULL REFERENCES sys_equipment_workplaces(id),
    physical_key TEXT NOT NULL CHECK (btrim(physical_key) <> '' AND physical_key = btrim(physical_key)),
    adapter TEXT NOT NULL CHECK (btrim(adapter) <> ''),
    capabilities TEXT[] NOT NULL CHECK (cardinality(capabilities) > 0 AND array_position(capabilities,NULL) IS NULL),
    settings_version BIGINT NOT NULL DEFAULT 1 CHECK (settings_version > 0),
    status TEXT NOT NULL DEFAULT 'candidate' CHECK (status IN ('candidate','active','disabled')),
    UNIQUE (equipment_workplace_id, id)
);
CREATE UNIQUE INDEX idx_equipment_active_device ON sys_equipment_devices (physical_key)
    WHERE status = 'active';

CREATE TABLE sys_equipment_jobs (
    id UUID PRIMARY KEY,
    owner TEXT NOT NULL CHECK (btrim(owner) <> ''),
    business_key TEXT NOT NULL CHECK (btrim(business_key) <> ''),
    initiator_user_id UUID NOT NULL REFERENCES auth_users(id),
    equipment_workplace_id UUID NOT NULL REFERENCES sys_equipment_workplaces(id),
    equipment_device_id UUID NOT NULL,
    binding_version BIGINT NOT NULL CHECK (binding_version > 0),
    settings_version BIGINT NOT NULL CHECK (settings_version > 0),
    operation TEXT NOT NULL CHECK (btrim(operation) <> ''),
    schema_version INTEGER NOT NULL CHECK (schema_version > 0),
    fingerprint TEXT NOT NULL CHECK (fingerprint ~ '^[0-9a-f]{64}$'),
    effect_class TEXT NOT NULL CHECK (effect_class IN ('read','repeatable','irreversible')),
    payload_sealed BYTEA NOT NULL CHECK (octet_length(payload_sealed) > 0),
    result_sealed BYTEA,
    status TEXT NOT NULL DEFAULT 'queued' CHECK (status IN
        ('queued','claimed','running','uncertain','succeeded','failed','expired','cancelled')),
    created_at TIMESTAMPTZ NOT NULL,
    start_before TIMESTAMPTZ NOT NULL CHECK (start_before > created_at),
    cancel_requested_at TIMESTAMPTZ,
    version BIGINT NOT NULL DEFAULT 1 CHECK (version > 0),
    UNIQUE (owner, business_key),
    UNIQUE (equipment_workplace_id, id),
    FOREIGN KEY (equipment_workplace_id, equipment_device_id)
        REFERENCES sys_equipment_devices(equipment_workplace_id, id),
    CHECK (status <> 'uncertain' OR effect_class <> 'read')
);
CREATE INDEX idx_equipment_queue ON sys_equipment_jobs
    (equipment_workplace_id, equipment_device_id, created_at, id) WHERE status = 'queued';
CREATE INDEX idx_equipment_review ON sys_equipment_jobs (created_at, id) WHERE status = 'uncertain';
CREATE UNIQUE INDEX idx_equipment_busy_device ON sys_equipment_jobs (equipment_device_id)
    WHERE status IN ('claimed','running') OR (status = 'uncertain' AND effect_class = 'irreversible');

CREATE TABLE sys_equipment_attempts (
    id UUID PRIMARY KEY,
    equipment_workplace_id UUID NOT NULL,
    equipment_job_id UUID NOT NULL,
    attempt_no INTEGER NOT NULL CHECK (attempt_no > 0),
    equipment_agent_id UUID NOT NULL,
    generation BIGINT NOT NULL CHECK (generation > 0),
    lease_digest BYTEA NOT NULL CHECK (octet_length(lease_digest) = 32),
    lease_until TIMESTAMPTZ NOT NULL,
    started_at TIMESTAMPTZ,
    snapshot_sealed BYTEA,
    closed_at TIMESTAMPTZ,
    result_at TIMESTAMPTZ,
    result_fingerprint TEXT CHECK (result_fingerprint ~ '^[0-9a-f]{64}$'),
    CHECK ((result_at IS NULL) = (result_fingerprint IS NULL)),
    CHECK (result_at IS NULL OR closed_at IS NOT NULL),
    UNIQUE (equipment_job_id, attempt_no),
    UNIQUE (equipment_job_id, id),
    UNIQUE (id, equipment_agent_id),
    FOREIGN KEY (equipment_workplace_id, equipment_job_id)
        REFERENCES sys_equipment_jobs(equipment_workplace_id, id),
    FOREIGN KEY (equipment_workplace_id, equipment_agent_id)
        REFERENCES sys_equipment_agents(equipment_workplace_id, id)
);
CREATE UNIQUE INDEX idx_equipment_open_attempt ON sys_equipment_attempts (equipment_job_id)
    WHERE closed_at IS NULL;
CREATE INDEX idx_equipment_leases ON sys_equipment_attempts (lease_until) WHERE closed_at IS NULL;

CREATE TABLE sys_equipment_events (
    id UUID PRIMARY KEY,
    equipment_job_id UUID NOT NULL REFERENCES sys_equipment_jobs(id),
    equipment_attempt_id UUID,
    version BIGINT NOT NULL CHECK (version > 0),
    actor_user_id UUID REFERENCES auth_users(id),
    actor_agent_id UUID,
    happened_at TIMESTAMPTZ NOT NULL,
    reason TEXT NOT NULL CHECK (btrim(reason) <> ''),
    status TEXT NOT NULL,
    correlation_id UUID NOT NULL,
    evidence_id UUID,
    UNIQUE (equipment_job_id, version),
    FOREIGN KEY (equipment_job_id, equipment_attempt_id)
        REFERENCES sys_equipment_attempts(equipment_job_id, id),
    FOREIGN KEY (equipment_attempt_id, actor_agent_id) REFERENCES sys_equipment_attempts(id, equipment_agent_id),
    CHECK (num_nonnulls(actor_user_id, actor_agent_id) <= 1),
    CHECK (actor_agent_id IS NULL OR equipment_attempt_id IS NOT NULL)
);

CREATE FUNCTION fn_equipment_event_guard() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'equipment events are append-only';
END;
$$ LANGUAGE plpgsql;
CREATE TRIGGER trg_equipment_event_guard BEFORE UPDATE OR DELETE ON sys_equipment_events
    FOR EACH ROW EXECUTE FUNCTION fn_equipment_event_guard();
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE sys_equipment_events;
DROP FUNCTION fn_equipment_event_guard();
DROP TABLE sys_equipment_attempts;
DROP TABLE sys_equipment_jobs;
DROP TABLE sys_equipment_devices;
DROP TABLE sys_equipment_pairings;
DROP TABLE sys_equipment_agents;
DROP TABLE sys_equipment_assignments;
DROP TABLE sys_equipment_workplaces;
-- +goose StatementEnd
