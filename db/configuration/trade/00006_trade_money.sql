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
 _deleted_at TIMESTAMPTZ,
 _txid BIGINT NOT NULL DEFAULT txid_current(),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE cat_cash_desks IS 'Кассы';
CREATE INDEX idx_cat_cash_desks_owner ON cat_cash_desks (owner_id);
CREATE UNIQUE INDEX idx_cat_cash_desks_code ON cat_cash_desks (owner_id, code) WHERE deletion_mark = FALSE;
CREATE INDEX idx_cat_cash_desks_keyset ON cat_cash_desks (name,id) WHERE _deleted_at IS NULL;
CREATE INDEX idx_cat_cash_desks_txid ON cat_cash_desks (_txid) WHERE _deleted_at IS NULL;
CREATE TRIGGER trg_cat_cash_desks_txid BEFORE UPDATE ON cat_cash_desks FOR EACH ROW EXECUTE FUNCTION update_txid_column();
CREATE TRIGGER trg_cat_cash_desks_soft_delete BEFORE UPDATE OF deletion_mark ON cat_cash_desks FOR EACH ROW EXECUTE FUNCTION soft_delete_with_timestamp();
CREATE TRIGGER trg_cat_cash_desks_updated_at BEFORE UPDATE ON cat_cash_desks FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TABLE reg_cash_funds_movements (
 line_id           UUID        PRIMARY KEY,
 recorder_id       UUID        NOT NULL,
 recorder_type     TEXT        NOT NULL,
 recorder_version  INT         NOT NULL,
 period            TIMESTAMPTZ NOT NULL,
 record_type       TEXT        NOT NULL CHECK (record_type IN ('receipt', 'expense')),
 created_at        TIMESTAMPTZ NOT NULL,
 organization_id   UUID        NOT NULL REFERENCES cat_organizations(id),
 cash_desk_id   UUID        NOT NULL REFERENCES cat_cash_desks(id),
 currency_id       UUID        NOT NULL REFERENCES cat_currencies(id),
 amount            BIGINT      NOT NULL CHECK (amount > 0)
);
COMMENT ON TABLE reg_cash_funds_movements IS 'Деньги в кассах — движения';
CREATE INDEX idx_reg_cash_funds_movements_recorder ON reg_cash_funds_movements (recorder_id, recorder_version);
CREATE INDEX idx_reg_cash_funds_movements_dimensions ON reg_cash_funds_movements (organization_id, cash_desk_id, currency_id, period);
CREATE TRIGGER trg_reg_cash_funds_immutable BEFORE UPDATE ON reg_cash_funds_movements
    FOR EACH ROW EXECUTE FUNCTION sys_accumulation_movements_immutable();

CREATE TABLE reg_cash_funds_balances (
 organization_id   UUID        NOT NULL REFERENCES cat_organizations(id),
 cash_desk_id   UUID        NOT NULL REFERENCES cat_cash_desks(id),
 currency_id       UUID        NOT NULL REFERENCES cat_currencies(id),
 amount            BIGINT      NOT NULL DEFAULT 0,
 updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
 PRIMARY KEY (organization_id, cash_desk_id, currency_id)
);
COMMENT ON TABLE reg_cash_funds_balances IS 'Деньги в кассах — остатки в валюте документа, ведутся триггерами движений';
CREATE TRIGGER trg_reg_cash_funds_balances_insert
    AFTER INSERT ON reg_cash_funds_movements
    REFERENCING NEW TABLE AS new_rows
    FOR EACH STATEMENT EXECUTE FUNCTION sys_accumulation_balances('reg_cash_funds_balances', 'organization_id,cash_desk_id,currency_id', 'amount');
CREATE TRIGGER trg_reg_cash_funds_balances_delete
    AFTER DELETE ON reg_cash_funds_movements
    REFERENCING OLD TABLE AS old_rows
    FOR EACH STATEMENT EXECUTE FUNCTION sys_accumulation_balances('reg_cash_funds_balances', 'organization_id,cash_desk_id,currency_id', 'amount');

CREATE TABLE doc_cash_receipts (
 id UUID PRIMARY KEY,
 number TEXT NOT NULL DEFAULT '',
 date TIMESTAMPTZ NOT NULL,
 posted BOOLEAN NOT NULL DEFAULT FALSE,
 posted_version INT NOT NULL DEFAULT 0,
 basis_type TEXT NOT NULL DEFAULT '',
 basis_id UUID,
 description TEXT NOT NULL DEFAULT '',
 currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 cash_desk_id UUID NOT NULL REFERENCES cat_cash_desks(id),
 counterparty_id UUID REFERENCES cat_counterparties(id),
 contract_id UUID REFERENCES cat_contracts(id),
 operation TEXT NOT NULL CHECK (operation IN ('customer_payment', 'supplier_refund', 'other')),
 amount BIGINT NOT NULL CHECK (amount > 0),
 created_by UUID,
 updated_by UUID,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 _deleted_at TIMESTAMPTZ,
 _txid BIGINT NOT NULL DEFAULT txid_current(),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE doc_cash_receipts IS 'Приходный кассовый ордер';
CREATE UNIQUE INDEX idx_doc_cash_receipts_number ON doc_cash_receipts (number)
 WHERE _deleted_at IS NULL AND number != '';
CREATE INDEX idx_doc_cash_receipts_keyset ON doc_cash_receipts (date,id) WHERE _deleted_at IS NULL;
CREATE INDEX idx_doc_cash_receipts_txid ON doc_cash_receipts (_txid) WHERE _deleted_at IS NULL;
CREATE TRIGGER trg_doc_cash_receipts_txid BEFORE UPDATE ON doc_cash_receipts FOR EACH ROW EXECUTE FUNCTION update_txid_column();
CREATE TRIGGER trg_doc_cash_receipts_soft_delete BEFORE UPDATE OF deletion_mark ON doc_cash_receipts FOR EACH ROW EXECUTE FUNCTION soft_delete_with_timestamp();
CREATE TRIGGER trg_doc_cash_receipts_updated_at BEFORE UPDATE ON doc_cash_receipts FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TABLE doc_cash_payments (
 id UUID PRIMARY KEY,
 number TEXT NOT NULL DEFAULT '',
 date TIMESTAMPTZ NOT NULL,
 posted BOOLEAN NOT NULL DEFAULT FALSE,
 posted_version INT NOT NULL DEFAULT 0,
 basis_type TEXT NOT NULL DEFAULT '',
 basis_id UUID,
 description TEXT NOT NULL DEFAULT '',
 currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 cash_desk_id UUID NOT NULL REFERENCES cat_cash_desks(id),
 counterparty_id UUID REFERENCES cat_counterparties(id),
 contract_id UUID REFERENCES cat_contracts(id),
 operation TEXT NOT NULL CHECK (operation IN ('supplier_payment', 'customer_refund', 'other')),
 amount BIGINT NOT NULL CHECK (amount > 0),
 created_by UUID,
 updated_by UUID,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 _deleted_at TIMESTAMPTZ,
 _txid BIGINT NOT NULL DEFAULT txid_current(),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE doc_cash_payments IS 'Расходный кассовый ордер';
CREATE UNIQUE INDEX idx_doc_cash_payments_number ON doc_cash_payments (number)
 WHERE _deleted_at IS NULL AND number != '';
CREATE INDEX idx_doc_cash_payments_keyset ON doc_cash_payments (date,id) WHERE _deleted_at IS NULL;
CREATE INDEX idx_doc_cash_payments_txid ON doc_cash_payments (_txid) WHERE _deleted_at IS NULL;
CREATE TRIGGER trg_doc_cash_payments_txid BEFORE UPDATE ON doc_cash_payments FOR EACH ROW EXECUTE FUNCTION update_txid_column();
CREATE TRIGGER trg_doc_cash_payments_soft_delete BEFORE UPDATE OF deletion_mark ON doc_cash_payments FOR EACH ROW EXECUTE FUNCTION soft_delete_with_timestamp();
CREATE TRIGGER trg_doc_cash_payments_updated_at BEFORE UPDATE ON doc_cash_payments FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TABLE cat_bank_accounts (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid_v7(),
 code TEXT NOT NULL DEFAULT '',
 name TEXT NOT NULL,
 parent_id UUID,
 is_folder BOOLEAN NOT NULL DEFAULT FALSE,
 owner_id UUID NOT NULL REFERENCES cat_organizations(id),
 currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 account_number TEXT NOT NULL,
 bic TEXT,
 bank_name TEXT,
 correspondent_account TEXT,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 _deleted_at TIMESTAMPTZ,
 _txid BIGINT NOT NULL DEFAULT txid_current(),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE cat_bank_accounts IS 'Банковские счета';
CREATE INDEX idx_cat_bank_accounts_owner ON cat_bank_accounts (owner_id);
CREATE UNIQUE INDEX idx_cat_bank_accounts_code ON cat_bank_accounts (owner_id, code) WHERE deletion_mark = FALSE;
CREATE UNIQUE INDEX ux_cat_bank_accounts_owner_bic_number ON cat_bank_accounts (owner_id, COALESCE(bic, ''), account_number) WHERE deletion_mark = FALSE;
CREATE INDEX idx_cat_bank_accounts_keyset ON cat_bank_accounts (name,id) WHERE _deleted_at IS NULL;
CREATE INDEX idx_cat_bank_accounts_txid ON cat_bank_accounts (_txid) WHERE _deleted_at IS NULL;
CREATE TRIGGER trg_cat_bank_accounts_txid BEFORE UPDATE ON cat_bank_accounts FOR EACH ROW EXECUTE FUNCTION update_txid_column();
CREATE TRIGGER trg_cat_bank_accounts_soft_delete BEFORE UPDATE OF deletion_mark ON cat_bank_accounts FOR EACH ROW EXECUTE FUNCTION soft_delete_with_timestamp();
CREATE TRIGGER trg_cat_bank_accounts_updated_at BEFORE UPDATE ON cat_bank_accounts FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TABLE reg_bank_funds_movements (
 line_id           UUID        PRIMARY KEY,
 recorder_id       UUID        NOT NULL,
 recorder_type     TEXT        NOT NULL,
 recorder_version  INT         NOT NULL,
 period            TIMESTAMPTZ NOT NULL,
 record_type       TEXT        NOT NULL CHECK (record_type IN ('receipt', 'expense')),
 created_at        TIMESTAMPTZ NOT NULL,
 organization_id   UUID        NOT NULL REFERENCES cat_organizations(id),
 bank_account_id   UUID        NOT NULL REFERENCES cat_bank_accounts(id),
 currency_id       UUID        NOT NULL REFERENCES cat_currencies(id),
 amount            BIGINT      NOT NULL CHECK (amount > 0)
);
COMMENT ON TABLE reg_bank_funds_movements IS 'Деньги на счетах — движения';
CREATE INDEX idx_reg_bank_funds_movements_recorder ON reg_bank_funds_movements (recorder_id, recorder_version);
CREATE INDEX idx_reg_bank_funds_movements_dimensions ON reg_bank_funds_movements (organization_id, bank_account_id, currency_id, period);
CREATE TRIGGER trg_reg_bank_funds_immutable BEFORE UPDATE ON reg_bank_funds_movements
    FOR EACH ROW EXECUTE FUNCTION sys_accumulation_movements_immutable();

CREATE TABLE reg_bank_funds_balances (
 organization_id   UUID        NOT NULL REFERENCES cat_organizations(id),
 bank_account_id   UUID        NOT NULL REFERENCES cat_bank_accounts(id),
 currency_id       UUID        NOT NULL REFERENCES cat_currencies(id),
 amount            BIGINT      NOT NULL DEFAULT 0,
 updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
 PRIMARY KEY (organization_id, bank_account_id, currency_id)
);
COMMENT ON TABLE reg_bank_funds_balances IS 'Деньги на счетах — остатки в валюте документа, ведутся триггерами движений';
CREATE TRIGGER trg_reg_bank_funds_balances_insert
    AFTER INSERT ON reg_bank_funds_movements
    REFERENCING NEW TABLE AS new_rows
    FOR EACH STATEMENT EXECUTE FUNCTION sys_accumulation_balances('reg_bank_funds_balances', 'organization_id,bank_account_id,currency_id', 'amount');
CREATE TRIGGER trg_reg_bank_funds_balances_delete
    AFTER DELETE ON reg_bank_funds_movements
    REFERENCING OLD TABLE AS old_rows
    FOR EACH STATEMENT EXECUTE FUNCTION sys_accumulation_balances('reg_bank_funds_balances', 'organization_id,bank_account_id,currency_id', 'amount');

CREATE TABLE doc_bank_receipts (
 id UUID PRIMARY KEY,
 number TEXT NOT NULL DEFAULT '',
 date TIMESTAMPTZ NOT NULL,
 posted BOOLEAN NOT NULL DEFAULT FALSE,
 posted_version INT NOT NULL DEFAULT 0,
 basis_type TEXT NOT NULL DEFAULT '',
 basis_id UUID,
 description TEXT NOT NULL DEFAULT '',
 currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 bank_account_id UUID NOT NULL REFERENCES cat_bank_accounts(id),
 counterparty_id UUID REFERENCES cat_counterparties(id),
 contract_id UUID REFERENCES cat_contracts(id),
 operation TEXT NOT NULL CHECK (operation IN ('customer_payment', 'supplier_refund', 'other')),
 amount BIGINT NOT NULL CHECK (amount > 0),
 created_by UUID,
 updated_by UUID,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 _deleted_at TIMESTAMPTZ,
 _txid BIGINT NOT NULL DEFAULT txid_current(),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE doc_bank_receipts IS 'Поступление на счёт';
CREATE UNIQUE INDEX idx_doc_bank_receipts_number ON doc_bank_receipts (number)
 WHERE _deleted_at IS NULL AND number != '';
CREATE INDEX idx_doc_bank_receipts_keyset ON doc_bank_receipts (date,id) WHERE _deleted_at IS NULL;
CREATE INDEX idx_doc_bank_receipts_txid ON doc_bank_receipts (_txid) WHERE _deleted_at IS NULL;
CREATE TRIGGER trg_doc_bank_receipts_txid BEFORE UPDATE ON doc_bank_receipts FOR EACH ROW EXECUTE FUNCTION update_txid_column();
CREATE TRIGGER trg_doc_bank_receipts_soft_delete BEFORE UPDATE OF deletion_mark ON doc_bank_receipts FOR EACH ROW EXECUTE FUNCTION soft_delete_with_timestamp();
CREATE TRIGGER trg_doc_bank_receipts_updated_at BEFORE UPDATE ON doc_bank_receipts FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TABLE doc_bank_payments (
 id UUID PRIMARY KEY,
 number TEXT NOT NULL DEFAULT '',
 date TIMESTAMPTZ NOT NULL,
 posted BOOLEAN NOT NULL DEFAULT FALSE,
 posted_version INT NOT NULL DEFAULT 0,
 basis_type TEXT NOT NULL DEFAULT '',
 basis_id UUID,
 description TEXT NOT NULL DEFAULT '',
 currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 bank_account_id UUID NOT NULL REFERENCES cat_bank_accounts(id),
 counterparty_id UUID REFERENCES cat_counterparties(id),
 contract_id UUID REFERENCES cat_contracts(id),
 operation TEXT NOT NULL CHECK (operation IN ('supplier_payment', 'customer_refund', 'other')),
 amount BIGINT NOT NULL CHECK (amount > 0),
 created_by UUID,
 updated_by UUID,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 _deleted_at TIMESTAMPTZ,
 _txid BIGINT NOT NULL DEFAULT txid_current(),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE doc_bank_payments IS 'Списание со счёта';
CREATE UNIQUE INDEX idx_doc_bank_payments_number ON doc_bank_payments (number)
 WHERE _deleted_at IS NULL AND number != '';
CREATE INDEX idx_doc_bank_payments_keyset ON doc_bank_payments (date,id) WHERE _deleted_at IS NULL;
CREATE INDEX idx_doc_bank_payments_txid ON doc_bank_payments (_txid) WHERE _deleted_at IS NULL;
CREATE TRIGGER trg_doc_bank_payments_txid BEFORE UPDATE ON doc_bank_payments FOR EACH ROW EXECUTE FUNCTION update_txid_column();
CREATE TRIGGER trg_doc_bank_payments_soft_delete BEFORE UPDATE OF deletion_mark ON doc_bank_payments FOR EACH ROW EXECUTE FUNCTION soft_delete_with_timestamp();
CREATE TRIGGER trg_doc_bank_payments_updated_at BEFORE UPDATE ON doc_bank_payments FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE doc_bank_payments;
DROP TABLE doc_bank_receipts;
DROP TABLE reg_bank_funds_balances;
DROP TABLE reg_bank_funds_movements;
DROP TABLE cat_bank_accounts;
DROP TABLE doc_cash_payments;
DROP TABLE doc_cash_receipts;
DROP TABLE reg_cash_funds_balances;
DROP TABLE reg_cash_funds_movements;
DROP TABLE cat_cash_desks;
-- +goose StatementEnd
