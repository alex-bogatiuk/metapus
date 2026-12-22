-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));

-- Meta-database schema for multi-tenant management
-- This database stores the registry of all tenants and their database connections

CREATE EXTENSION pgcrypto;
CREATE FUNCTION gen_random_uuid_v7()
RETURNS uuid AS $func$
DECLARE
    v_time bigint;
    v_rand bytea;
    v_uuid uuid;
BEGIN
    v_time := (EXTRACT(EPOCH FROM clock_timestamp()) * 1000)::bigint;
    v_rand := gen_random_bytes(10);
    v_uuid := (
        lpad(to_hex(v_time >> 16), 8, '0') ||
        lpad(to_hex(v_time & 65535), 4, '0') ||
        '7' || substr(encode(v_rand, 'hex'), 1, 3) ||
        to_hex((get_byte(v_rand, 2) & 63) | 128) ||
        substr(encode(v_rand, 'hex'), 5, 2) ||
        substr(encode(v_rand, 'hex'), 7, 12)
    )::uuid;
    RETURN v_uuid;
END;
$func$ LANGUAGE plpgsql VOLATILE;

-- Tenants table - registry of all tenant databases
CREATE TABLE tenants (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid_v7(),
    slug            VARCHAR(63) NOT NULL,             -- URL-safe identifier (acme, globex)
    display_name    VARCHAR(255) NOT NULL,            -- Human-readable name
    db_name         VARCHAR(63) NOT NULL UNIQUE,      -- Database name (mt_acme, mt_globex)
    db_host         VARCHAR(255) NOT NULL DEFAULT 'localhost',
    db_port         INT NOT NULL DEFAULT 5432,
    status          VARCHAR(20) NOT NULL DEFAULT 'provisioning',
    plan            VARCHAR(50) NOT NULL DEFAULT 'standard', -- standard, premium, enterprise
    schema_version  INT NOT NULL DEFAULT 0,           -- Highest applied goose migration number
    configuration   VARCHAR(63) NOT NULL CONSTRAINT chk_tenants_configuration
                    CHECK (configuration ~ '^[a-z][a-z0-9_]{0,39}$'),
    configuration_schema_version INT NOT NULL DEFAULT 0,
    addon           VARCHAR(63) NOT NULL DEFAULT '',
    addon_schema_version INT NOT NULL DEFAULT 0,
    provisioning_stage VARCHAR(32) NOT NULL DEFAULT '',
    provisioning_error TEXT NOT NULL DEFAULT '',
    provisioned_at  TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    settings        JSONB NOT NULL DEFAULT '{}',      -- Additional tenant settings
    CONSTRAINT chk_tenants_addon CHECK (
        addon = '' OR (addon ~ '^[a-z][a-z0-9_]{0,39}$' AND addon <> configuration)
    ),
    CONSTRAINT chk_tenants_status CHECK (status IN (
        'provisioning', 'provision_failed', 'active', 'suspended', 'deleted'
    ))
);

COMMENT ON COLUMN tenants.schema_version IS 'Highest applied platform migration';
COMMENT ON COLUMN tenants.configuration IS 'Configuration whose migrations the tenant database holds';
COMMENT ON COLUMN tenants.configuration_schema_version IS 'Highest applied migration of the configuration';
COMMENT ON COLUMN tenants.addon IS 'Add-on built on the configuration whose migrations the tenant database holds; empty without one';
COMMENT ON COLUMN tenants.addon_schema_version IS 'Highest applied migration of the add-on';

-- Indexes for common queries
CREATE INDEX idx_tenants_slug ON tenants(slug);
-- Enforce case-insensitive uniqueness: prevent duplicates like "Acme" vs "acme"
CREATE UNIQUE INDEX uq_tenants_slug_lower ON tenants (lower(slug));
CREATE INDEX idx_tenants_status ON tenants(status);
CREATE INDEX idx_tenants_status_slug ON tenants(status, slug) WHERE status = 'active';

-- Audit log for tenant operations
CREATE TABLE tenant_audit (
    id          SERIAL PRIMARY KEY,
    tenant_id   UUID REFERENCES tenants(id) ON DELETE SET NULL,
    action      VARCHAR(50) NOT NULL,  -- created, suspended, activated, deleted, migrated
    details     JSONB DEFAULT '{}',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_tenant_audit_tenant ON tenant_audit(tenant_id);
CREATE INDEX idx_tenant_audit_created ON tenant_audit(created_at DESC);

-- Trigger to update updated_at on tenants
CREATE FUNCTION update_tenant_timestamp()
RETURNS TRIGGER AS $$
BEGIN
    NEW.updated_at = NOW();
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trigger_tenants_updated_at
    BEFORE UPDATE ON tenants
    FOR EACH ROW
    EXECUTE FUNCTION update_tenant_timestamp();

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));

DROP TRIGGER trigger_tenants_updated_at ON tenants;
DROP FUNCTION update_tenant_timestamp();
DROP TABLE tenant_audit;
DROP TABLE tenants;

DROP FUNCTION gen_random_uuid_v7();
DROP EXTENSION pgcrypto;
-- +goose StatementEnd
