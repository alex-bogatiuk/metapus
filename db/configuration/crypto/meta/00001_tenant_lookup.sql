-- What crypto processing looks up in the metadata database before it knows the
-- tenant: the owner of a merchant API key, of a public checkout link and of a
-- checkout domain. The platform's meta migrations create tenants and
-- update_tenant_timestamp().

-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));

-- Merchant API key hot-path index.
-- Public merchant API auth resolves tenant from the key hash before opening a tenant DB pool.
CREATE TABLE merchant_api_key_index (
    key_hash      CHAR(64) PRIMARY KEY,
    key_prefix    VARCHAR(16) NOT NULL,
    tenant_id     UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    api_key_id    UUID NOT NULL,
    merchant_id   UUID NOT NULL,
    is_active     BOOLEAN NOT NULL DEFAULT TRUE,
    expires_at    TIMESTAMPTZ,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX idx_merchant_api_key_index_api_key
    ON merchant_api_key_index (tenant_id, api_key_id);
CREATE INDEX idx_merchant_api_key_index_active
    ON merchant_api_key_index (key_hash)
    WHERE is_active = TRUE;

-- Public checkout reference hot-path index.
-- Customer-facing URLs carry only opaque public refs. The meta DB stores only
-- SHA-256(ref), resolves the tenant, and never stores bearer checkout refs raw.
CREATE TABLE public_checkout_refs (
    ref_hash      CHAR(64) PRIMARY KEY,
    ref_prefix    VARCHAR(8) NOT NULL,
    tenant_id     UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    merchant_id   UUID NOT NULL,
    resource_type VARCHAR(32) NOT NULL,
    resource_id   UUID NOT NULL,
    status        VARCHAR(16) NOT NULL DEFAULT 'reserved',
    expires_at    TIMESTAMPTZ,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT uq_public_checkout_refs_resource UNIQUE (tenant_id, resource_type, resource_id),
    CONSTRAINT chk_public_checkout_refs_prefix CHECK (ref_prefix IN ('ci', 'pl')),
    CONSTRAINT chk_public_checkout_refs_type CHECK (resource_type IN ('crypto_invoice', 'payment_link')),
    CONSTRAINT chk_public_checkout_refs_status CHECK (status IN ('reserved', 'active', 'disabled'))
);

CREATE INDEX idx_public_checkout_refs_active
    ON public_checkout_refs (ref_hash)
    WHERE status = 'active';
CREATE INDEX idx_public_checkout_refs_reserved_expiry
    ON public_checkout_refs (expires_at)
    WHERE status = 'reserved' AND expires_at IS NOT NULL;

CREATE TABLE checkout_domains (
    host        VARCHAR(255) PRIMARY KEY,
    tenant_id   UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    merchant_id UUID,
    status      VARCHAR(16) NOT NULL DEFAULT 'active',
    verified_at TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT chk_checkout_domains_host_lower CHECK (host = lower(host)),
    CONSTRAINT chk_checkout_domains_status CHECK (status IN ('active', 'disabled', 'pending_verification'))
);

CREATE INDEX idx_checkout_domains_tenant
    ON checkout_domains (tenant_id)
    WHERE status = 'active';

CREATE TRIGGER trigger_merchant_api_key_index_updated_at
    BEFORE UPDATE ON merchant_api_key_index
    FOR EACH ROW
    EXECUTE FUNCTION update_tenant_timestamp();

CREATE TRIGGER trigger_public_checkout_refs_updated_at
    BEFORE UPDATE ON public_checkout_refs
    FOR EACH ROW
    EXECUTE FUNCTION update_tenant_timestamp();

CREATE TRIGGER trigger_checkout_domains_updated_at
    BEFORE UPDATE ON checkout_domains
    FOR EACH ROW
    EXECUTE FUNCTION update_tenant_timestamp();

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));

DROP TABLE checkout_domains;
DROP TABLE public_checkout_refs;
DROP TABLE merchant_api_key_index;
-- +goose StatementEnd
