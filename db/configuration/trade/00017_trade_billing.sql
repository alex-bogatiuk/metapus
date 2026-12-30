-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));

CREATE TABLE doc_payment_invoices (
    id UUID PRIMARY KEY,
    number TEXT NOT NULL DEFAULT '',
    date TIMESTAMPTZ NOT NULL,
    posted BOOLEAN NOT NULL DEFAULT FALSE,
    posted_version INT NOT NULL DEFAULT 0,
    description TEXT NOT NULL DEFAULT '',
    basis_type TEXT CHECK (basis_type IN ('CustomerOrder','GoodsIssue','WorkOrder')),
    basis_id UUID,
    CHECK ((basis_type IS NULL) = (basis_id IS NULL)),
    organization_id UUID NOT NULL REFERENCES cat_organizations(id),
    bank_account_id UUID NOT NULL REFERENCES cat_bank_accounts(id),
    counterparty_id UUID NOT NULL REFERENCES cat_counterparties(id),
    contract_id UUID REFERENCES cat_contracts(id),
    currency_id UUID NOT NULL REFERENCES cat_currencies(id),
    amount BIGINT NOT NULL CHECK (amount > 0),
    purpose TEXT NOT NULL,
    created_by UUID, updated_by UUID,
    deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
    version INT NOT NULL DEFAULT 1,
    attributes JSONB NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX idx_payment_invoice_number ON doc_payment_invoices (number) WHERE number != '';
CREATE INDEX idx_payment_invoice_keyset ON doc_payment_invoices (date,id);
CREATE INDEX idx_payment_invoice_source ON doc_payment_invoices (basis_type,basis_id);
CREATE TRIGGER trg_payment_invoice_updated BEFORE UPDATE ON doc_payment_invoices
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

-- One immutable request per invoice. The provider order is opaque and
-- survives a timeout between Init and persisting the provider PaymentId.
CREATE TABLE sys_trade_sbp (
    invoice_id UUID PRIMARY KEY REFERENCES doc_payment_invoices(id),
    request_id UUID NOT NULL UNIQUE,
    account_id UUID NOT NULL REFERENCES cat_integration_accounts(id),
    merchant TEXT NOT NULL,
    amount BIGINT NOT NULL CHECK (amount > 0),
    payment_id TEXT,
    payload TEXT NOT NULL DEFAULT '',
    state TEXT NOT NULL CHECK (state IN ('unknown','pending','confirmed','canceled','expired')),
    notified BOOLEAN NOT NULL DEFAULT FALSE,
    expires_at TIMESTAMPTZ NOT NULL,
    confirmed_at TIMESTAMPTZ,
    UNIQUE (merchant,payment_id),
    UNIQUE (invoice_id, request_id),
    CHECK ((state = 'confirmed') = (confirmed_at IS NOT NULL)),
    CHECK (state = 'unknown' OR payment_id IS NOT NULL),
    CHECK (state <> 'confirmed' OR payload <> '')
);
-- Bank and provider are two witnesses of a single bank receipt.
CREATE TABLE sys_trade_invoice_matches (
    receipt_id UUID PRIMARY KEY REFERENCES doc_bank_receipts(id),
    invoice_id UUID NOT NULL REFERENCES doc_payment_invoices(id),
    request_id UUID UNIQUE,
    FOREIGN KEY (invoice_id, request_id) REFERENCES sys_trade_sbp(invoice_id, request_id),
    bank_key TEXT UNIQUE,
    bank_digest TEXT,
    manual BOOLEAN NOT NULL DEFAULT FALSE,
    matched_by UUID NOT NULL,
    matched_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (request_id IS NOT NULL OR bank_key IS NOT NULL),
    CHECK ((bank_key IS NULL) = (bank_digest IS NULL))
);
CREATE INDEX idx_trade_matches_invoice ON sys_trade_invoice_matches(invoice_id);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE sys_trade_invoice_matches, sys_trade_sbp, doc_payment_invoices;
-- +goose StatementEnd
