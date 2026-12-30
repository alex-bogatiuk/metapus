-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
CREATE TABLE cat_cash_desks (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid_v7(),
 code TEXT NOT NULL DEFAULT '',
 name TEXT NOT NULL,
 parent_id UUID,
 is_folder BOOLEAN NOT NULL DEFAULT FALSE,
 owner_id UUID NOT NULL REFERENCES cat_organizations(id),
 currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE cat_cash_desks IS 'Кассы';
CREATE INDEX idx_cat_cash_desks_owner ON cat_cash_desks (owner_id);
CREATE UNIQUE INDEX idx_cat_cash_desks_code ON cat_cash_desks (owner_id, code) WHERE deletion_mark = FALSE;
CREATE INDEX idx_cat_cash_desks_keyset ON cat_cash_desks (name,id);
CREATE TRIGGER trg_cat_cash_desks_updated_at BEFORE UPDATE ON cat_cash_desks FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TABLE doc_cash_receipts (
 id UUID PRIMARY KEY,
 number TEXT NOT NULL DEFAULT '',
 date TIMESTAMPTZ NOT NULL,
 posted BOOLEAN NOT NULL DEFAULT FALSE,
 posted_version INT NOT NULL DEFAULT 0,
 basis_type TEXT,
 basis_id UUID,
 CHECK ((basis_type IS NULL) = (basis_id IS NULL)),
 description TEXT NOT NULL DEFAULT '',
 currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 cash_desk_id UUID NOT NULL REFERENCES cat_cash_desks(id),
 counterparty_id UUID REFERENCES cat_counterparties(id),
 contract_id UUID REFERENCES cat_contracts(id),
 operation TEXT NOT NULL CHECK (operation IN ('customer_payment', 'supplier_refund', 'other')),
 amount BIGINT NOT NULL CHECK (amount > 0),
 allocation_mode TEXT NOT NULL DEFAULT 'auto' CHECK (allocation_mode IN ('auto', 'manual')),
 created_by UUID,
 updated_by UUID,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE doc_cash_receipts IS 'Приходный кассовый ордер';
CREATE UNIQUE INDEX idx_doc_cash_receipts_number ON doc_cash_receipts (number)
 WHERE NOT deletion_mark AND number != '';
CREATE INDEX idx_doc_cash_receipts_keyset ON doc_cash_receipts (date,id);
CREATE INDEX idx_doc_cash_receipts_basis ON doc_cash_receipts (basis_type, basis_id) WHERE basis_id IS NOT NULL;
CREATE TRIGGER trg_doc_cash_receipts_updated_at BEFORE UPDATE ON doc_cash_receipts FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

-- Table part allocation: what the payment settles. An empty document is the
-- debt or the advance without one.
CREATE TABLE doc_cash_receipts__allocation (
 line_id UUID PRIMARY KEY,
 document_id UUID NOT NULL REFERENCES doc_cash_receipts(id) ON DELETE CASCADE,
 line_no INT NOT NULL,
 kind TEXT NOT NULL CHECK (kind IN ('debt', 'advance')),
 settlement_document_type TEXT,
 settlement_document_id UUID,
 CHECK ((settlement_document_type IS NULL) = (settlement_document_id IS NULL)),
 amount BIGINT NOT NULL CHECK (amount > 0)
);
CREATE INDEX idx_doc_cash_receipts__allocation_document ON doc_cash_receipts__allocation (document_id, line_no);
CREATE INDEX idx_doc_cash_receipts__allocation_settlement ON doc_cash_receipts__allocation (settlement_document_type, settlement_document_id) WHERE settlement_document_id IS NOT NULL;

CREATE TABLE doc_cash_payments (
 id UUID PRIMARY KEY,
 number TEXT NOT NULL DEFAULT '',
 date TIMESTAMPTZ NOT NULL,
 posted BOOLEAN NOT NULL DEFAULT FALSE,
 posted_version INT NOT NULL DEFAULT 0,
 basis_type TEXT,
 basis_id UUID,
 CHECK ((basis_type IS NULL) = (basis_id IS NULL)),
 description TEXT NOT NULL DEFAULT '',
 currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 cash_desk_id UUID NOT NULL REFERENCES cat_cash_desks(id),
 counterparty_id UUID REFERENCES cat_counterparties(id),
 contract_id UUID REFERENCES cat_contracts(id),
 operation TEXT NOT NULL CHECK (operation IN ('supplier_payment', 'customer_refund', 'other')),
 amount BIGINT NOT NULL CHECK (amount > 0),
 allocation_mode TEXT NOT NULL DEFAULT 'auto' CHECK (allocation_mode IN ('auto', 'manual')),
 created_by UUID,
 updated_by UUID,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE doc_cash_payments IS 'Расходный кассовый ордер';
CREATE UNIQUE INDEX idx_doc_cash_payments_number ON doc_cash_payments (number)
 WHERE NOT deletion_mark AND number != '';
CREATE INDEX idx_doc_cash_payments_keyset ON doc_cash_payments (date,id);
CREATE INDEX idx_doc_cash_payments_basis ON doc_cash_payments (basis_type, basis_id) WHERE basis_id IS NOT NULL;
CREATE TRIGGER trg_doc_cash_payments_updated_at BEFORE UPDATE ON doc_cash_payments FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

-- Table part allocation: what the payment settles. An empty document is the
-- debt or the advance without one.
CREATE TABLE doc_cash_payments__allocation (
 line_id UUID PRIMARY KEY,
 document_id UUID NOT NULL REFERENCES doc_cash_payments(id) ON DELETE CASCADE,
 line_no INT NOT NULL,
 kind TEXT NOT NULL CHECK (kind IN ('debt', 'advance')),
 settlement_document_type TEXT,
 settlement_document_id UUID,
 CHECK ((settlement_document_type IS NULL) = (settlement_document_id IS NULL)),
 amount BIGINT NOT NULL CHECK (amount > 0)
);
CREATE INDEX idx_doc_cash_payments__allocation_document ON doc_cash_payments__allocation (document_id, line_no);
CREATE INDEX idx_doc_cash_payments__allocation_settlement ON doc_cash_payments__allocation (settlement_document_type, settlement_document_id) WHERE settlement_document_id IS NOT NULL;

CREATE TABLE cat_bank_accounts (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid_v7(),
 code TEXT NOT NULL DEFAULT '',
 name TEXT NOT NULL,
 parent_id UUID,
 is_folder BOOLEAN NOT NULL DEFAULT FALSE,
 owner_id UUID NOT NULL REFERENCES cat_organizations(id),
 currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 sbp_account_id UUID UNIQUE REFERENCES cat_integration_accounts(id),
 account_number TEXT NOT NULL,
 bic TEXT,
 bank_name TEXT,
 correspondent_account TEXT,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE cat_bank_accounts IS 'Банковские счета';
CREATE INDEX idx_cat_bank_accounts_owner ON cat_bank_accounts (owner_id);
CREATE UNIQUE INDEX idx_cat_bank_accounts_code ON cat_bank_accounts (owner_id, code) WHERE deletion_mark = FALSE;
CREATE UNIQUE INDEX ux_cat_bank_accounts_owner_bic_number ON cat_bank_accounts (owner_id, COALESCE(bic, ''), account_number) WHERE deletion_mark = FALSE;
CREATE INDEX idx_cat_bank_accounts_keyset ON cat_bank_accounts (name,id);
CREATE TRIGGER trg_cat_bank_accounts_updated_at BEFORE UPDATE ON cat_bank_accounts FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

-- Money (Деньги): where it is is a cash desk or a bank account, so the place
-- is a typed reference without a foreign key; the platform checks it at
-- posting and keeps a referenced one from being deleted.
CREATE TABLE reg_funds_movements (
 line_id          UUID        PRIMARY KEY,
 recorder_id      UUID        NOT NULL,
 recorder_type    TEXT        NOT NULL,
 recorder_version INT         NOT NULL,
 period           TIMESTAMPTZ NOT NULL,
 record_type      TEXT        NOT NULL CHECK (record_type IN ('receipt', 'expense')),
 created_at       TIMESTAMPTZ NOT NULL,
 organization_id  UUID        NOT NULL REFERENCES cat_organizations(id),
 account_type     TEXT        NOT NULL,
 account_id       UUID        NOT NULL,
 currency_id      UUID        NOT NULL REFERENCES cat_currencies(id),
 amount           BIGINT      NOT NULL CHECK (amount > 0)
);
COMMENT ON TABLE reg_funds_movements IS 'Деньги в кассах и на счетах — движения';
CREATE INDEX idx_reg_funds_movements_recorder ON reg_funds_movements (recorder_id, recorder_version);
CREATE INDEX idx_reg_funds_movements_dimensions ON reg_funds_movements (organization_id, account_type, account_id, currency_id, period);
CREATE INDEX idx_reg_funds_movements_period ON reg_funds_movements (period, line_id);
CREATE TRIGGER trg_reg_funds_immutable BEFORE UPDATE ON reg_funds_movements
    FOR EACH ROW EXECUTE FUNCTION sys_accumulation_movements_immutable();

CREATE TABLE reg_funds_balances (
 organization_id UUID        NOT NULL REFERENCES cat_organizations(id),
 account_type    TEXT        NOT NULL,
 account_id      UUID        NOT NULL,
 currency_id     UUID        NOT NULL REFERENCES cat_currencies(id),
 amount          BIGINT      NOT NULL DEFAULT 0,
 updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
 PRIMARY KEY (organization_id, account_type, account_id, currency_id)
);
COMMENT ON TABLE reg_funds_balances IS 'Деньги в кассах и на счетах — остатки, ведутся триггерами движений';
CREATE TRIGGER trg_reg_funds_balances_insert
    AFTER INSERT ON reg_funds_movements
    REFERENCING NEW TABLE AS new_rows
    FOR EACH STATEMENT EXECUTE FUNCTION sys_accumulation_balances('reg_funds_balances', 'organization_id,account_type,account_id,currency_id', 'amount', 'drop_zero');
CREATE TRIGGER trg_reg_funds_balances_delete
    AFTER DELETE ON reg_funds_movements
    REFERENCING OLD TABLE AS old_rows
    FOR EACH STATEMENT EXECUTE FUNCTION sys_accumulation_balances('reg_funds_balances', 'organization_id,account_type,account_id,currency_id', 'amount', 'drop_zero');

CREATE TABLE doc_bank_receipts (
 id UUID PRIMARY KEY,
 number TEXT NOT NULL DEFAULT '',
 date TIMESTAMPTZ NOT NULL,
 posted BOOLEAN NOT NULL DEFAULT FALSE,
 posted_version INT NOT NULL DEFAULT 0,
 basis_type TEXT,
 basis_id UUID,
 CHECK ((basis_type IS NULL) = (basis_id IS NULL)),
 description TEXT NOT NULL DEFAULT '',
 currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 bank_account_id UUID NOT NULL REFERENCES cat_bank_accounts(id),
 counterparty_id UUID REFERENCES cat_counterparties(id),
 contract_id UUID REFERENCES cat_contracts(id),
 operation TEXT NOT NULL CHECK (operation IN ('customer_payment', 'supplier_refund', 'other')),
 amount BIGINT NOT NULL CHECK (amount > 0),
 allocation_mode TEXT NOT NULL DEFAULT 'auto' CHECK (allocation_mode IN ('auto', 'manual')),
 created_by UUID,
 updated_by UUID,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE doc_bank_receipts IS 'Поступление на счёт';
CREATE UNIQUE INDEX idx_doc_bank_receipts_number ON doc_bank_receipts (number)
 WHERE NOT deletion_mark AND number != '';
CREATE INDEX idx_doc_bank_receipts_keyset ON doc_bank_receipts (date,id);
CREATE INDEX idx_doc_bank_receipts_basis ON doc_bank_receipts (basis_type, basis_id) WHERE basis_id IS NOT NULL;
CREATE TRIGGER trg_doc_bank_receipts_updated_at BEFORE UPDATE ON doc_bank_receipts FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

-- Table part allocation: what the payment settles. An empty document is the
-- debt or the advance without one.
CREATE TABLE doc_bank_receipts__allocation (
 line_id UUID PRIMARY KEY,
 document_id UUID NOT NULL REFERENCES doc_bank_receipts(id) ON DELETE CASCADE,
 line_no INT NOT NULL,
 kind TEXT NOT NULL CHECK (kind IN ('debt', 'advance')),
 settlement_document_type TEXT,
 settlement_document_id UUID,
 CHECK ((settlement_document_type IS NULL) = (settlement_document_id IS NULL)),
 amount BIGINT NOT NULL CHECK (amount > 0)
);
CREATE INDEX idx_doc_bank_receipts__allocation_document ON doc_bank_receipts__allocation (document_id, line_no);
CREATE INDEX idx_doc_bank_receipts__allocation_settlement ON doc_bank_receipts__allocation (settlement_document_type, settlement_document_id) WHERE settlement_document_id IS NOT NULL;

CREATE TABLE doc_bank_payments (
 id UUID PRIMARY KEY,
 number TEXT NOT NULL DEFAULT '',
 date TIMESTAMPTZ NOT NULL,
 posted BOOLEAN NOT NULL DEFAULT FALSE,
 posted_version INT NOT NULL DEFAULT 0,
 basis_type TEXT,
 basis_id UUID,
 CHECK ((basis_type IS NULL) = (basis_id IS NULL)),
 description TEXT NOT NULL DEFAULT '',
 currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 bank_account_id UUID NOT NULL REFERENCES cat_bank_accounts(id),
 counterparty_id UUID REFERENCES cat_counterparties(id),
 contract_id UUID REFERENCES cat_contracts(id),
 operation TEXT NOT NULL CHECK (operation IN ('supplier_payment', 'customer_refund', 'other')),
 amount BIGINT NOT NULL CHECK (amount > 0),
 allocation_mode TEXT NOT NULL DEFAULT 'auto' CHECK (allocation_mode IN ('auto', 'manual')),
 created_by UUID,
 updated_by UUID,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE doc_bank_payments IS 'Списание со счёта';
CREATE UNIQUE INDEX idx_doc_bank_payments_number ON doc_bank_payments (number)
 WHERE NOT deletion_mark AND number != '';
CREATE INDEX idx_doc_bank_payments_keyset ON doc_bank_payments (date,id);
CREATE INDEX idx_doc_bank_payments_basis ON doc_bank_payments (basis_type, basis_id) WHERE basis_id IS NOT NULL;
CREATE TRIGGER trg_doc_bank_payments_updated_at BEFORE UPDATE ON doc_bank_payments FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

-- Table part allocation: what the payment settles. An empty document is the
-- debt or the advance without one.
CREATE TABLE doc_bank_payments__allocation (
 line_id UUID PRIMARY KEY,
 document_id UUID NOT NULL REFERENCES doc_bank_payments(id) ON DELETE CASCADE,
 line_no INT NOT NULL,
 kind TEXT NOT NULL CHECK (kind IN ('debt', 'advance')),
 settlement_document_type TEXT,
 settlement_document_id UUID,
 CHECK ((settlement_document_type IS NULL) = (settlement_document_id IS NULL)),
 amount BIGINT NOT NULL CHECK (amount > 0)
);
CREATE INDEX idx_doc_bank_payments__allocation_document ON doc_bank_payments__allocation (document_id, line_no);
CREATE INDEX idx_doc_bank_payments__allocation_settlement ON doc_bank_payments__allocation (settlement_document_type, settlement_document_id) WHERE settlement_document_id IS NOT NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE doc_bank_payments__allocation;
DROP TABLE doc_bank_payments;
DROP TABLE doc_bank_receipts__allocation;
DROP TABLE doc_bank_receipts;
DROP TABLE reg_funds_balances;
DROP TABLE reg_funds_movements;
DROP TABLE cat_bank_accounts;
DROP TABLE doc_cash_payments__allocation;
DROP TABLE doc_cash_payments;
DROP TABLE doc_cash_receipts__allocation;
DROP TABLE doc_cash_receipts;
DROP TABLE cat_cash_desks;
-- +goose StatementEnd
