-- Retail sales (Розница): KKM cash registers (cat_pos_registers),
-- retail shifts (doc_retail_shifts), retail receipts (doc_retail_receipts +
-- __goods + __payments) and KKM cash operations (doc_pos_cash_operations).
-- Cash in KKM drawers is tracked in the shared reg_funds register via
-- account_type = 'PosRegister'.

-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));

CREATE TABLE cat_pos_registers (
 id UUID PRIMARY KEY,
 code TEXT NOT NULL DEFAULT '',
 name TEXT NOT NULL,
 owner_id UUID NOT NULL REFERENCES cat_organizations(id),
 currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 warehouse_id UUID NOT NULL REFERENCES cat_warehouses(id),
 cash_desk_id UUID REFERENCES cat_cash_desks(id),
 price_type_id UUID REFERENCES cat_price_types(id),
 retail_customer_id UUID REFERENCES cat_counterparties(id),
 fiscal_account_id UUID REFERENCES cat_integration_accounts(id),
 acquiring_account_id UUID REFERENCES cat_integration_accounts(id),
 fiscal_drive TEXT NOT NULL DEFAULT '',
 fiscal_inn TEXT NOT NULL DEFAULT '',
 tax_system TEXT NOT NULL DEFAULT '',
 active BOOLEAN NOT NULL DEFAULT TRUE,
 parent_id UUID REFERENCES cat_pos_registers(id),
 is_folder BOOLEAN NOT NULL DEFAULT FALSE,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE cat_pos_registers IS 'Кассы ККМ: розничные кассы организаций, привязанные к валюте, складу, виду цен и основной кассе';
CREATE UNIQUE INDEX idx_cat_pos_registers_code ON cat_pos_registers (owner_id, code)
 WHERE NOT deletion_mark AND code != '';
CREATE INDEX idx_cat_pos_registers_owner ON cat_pos_registers (owner_id);
CREATE INDEX idx_cat_pos_registers_warehouse ON cat_pos_registers (warehouse_id);
CREATE TRIGGER trg_cat_pos_registers_updated_at BEFORE UPDATE ON cat_pos_registers FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE UNIQUE INDEX idx_cat_pos_registers_fn ON cat_pos_registers(fiscal_drive) WHERE fiscal_drive <> '';

CREATE TABLE doc_retail_shifts (
 id UUID PRIMARY KEY,
 number TEXT NOT NULL DEFAULT '',
 date TIMESTAMPTZ NOT NULL,
 posted BOOLEAN NOT NULL DEFAULT FALSE,
 posted_version INT NOT NULL DEFAULT 0,
 description TEXT NOT NULL DEFAULT '',
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 pos_register_id UUID NOT NULL REFERENCES cat_pos_registers(id),
 currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 cashier_id UUID REFERENCES cat_employees(id),
 status TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'closed')),
 opened_at TIMESTAMPTZ NOT NULL,
 closed_at TIMESTAMPTZ,
 opening_cash BIGINT NOT NULL DEFAULT 0 CHECK (opening_cash >= 0),
 closing_cash BIGINT NOT NULL DEFAULT 0 CHECK (closing_cash >= 0),
 sales_cash BIGINT NOT NULL DEFAULT 0 CHECK (sales_cash >= 0),
 sales_card BIGINT NOT NULL DEFAULT 0 CHECK (sales_card >= 0),
 sales_sbp BIGINT NOT NULL DEFAULT 0 CHECK (sales_sbp >= 0),
 returns_cash BIGINT NOT NULL DEFAULT 0 CHECK (returns_cash >= 0),
 returns_card BIGINT NOT NULL DEFAULT 0 CHECK (returns_card >= 0),
 returns_sbp BIGINT NOT NULL DEFAULT 0 CHECK (returns_sbp >= 0),
 work_order_cash BIGINT NOT NULL DEFAULT 0 CHECK (work_order_cash >= 0),
 work_order_card BIGINT NOT NULL DEFAULT 0 CHECK (work_order_card >= 0),
 work_order_sbp BIGINT NOT NULL DEFAULT 0 CHECK (work_order_sbp >= 0),
 work_order_refund_cash BIGINT NOT NULL DEFAULT 0 CHECK (work_order_refund_cash >= 0),
 work_order_refund_card BIGINT NOT NULL DEFAULT 0 CHECK (work_order_refund_card >= 0),
 work_order_refund_sbp BIGINT NOT NULL DEFAULT 0 CHECK (work_order_refund_sbp >= 0),
 cash_in BIGINT NOT NULL DEFAULT 0 CHECK (cash_in >= 0),
 cash_out BIGINT NOT NULL DEFAULT 0 CHECK (cash_out >= 0),
 total_cash BIGINT NOT NULL DEFAULT 0,
 total_card BIGINT NOT NULL DEFAULT 0,
 total_sbp BIGINT NOT NULL DEFAULT 0,
 total_amount BIGINT NOT NULL DEFAULT 0,
 receipt_count INT NOT NULL DEFAULT 0 CHECK (receipt_count >= 0),
 created_by UUID,
 updated_by UUID,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE doc_retail_shifts IS 'Кассовые смены: открытие и закрытие смены ККМ, сверка итогов по способам оплаты и наличных в кассе';
CREATE UNIQUE INDEX idx_doc_retail_shifts_number ON doc_retail_shifts (number)
 WHERE NOT deletion_mark AND number != '';
CREATE UNIQUE INDEX idx_doc_retail_shifts_one_open ON doc_retail_shifts (pos_register_id)
 WHERE status = 'open' AND NOT deletion_mark;
CREATE INDEX idx_doc_retail_shifts_keyset ON doc_retail_shifts (date, id);
CREATE INDEX idx_doc_retail_shifts_org ON doc_retail_shifts (organization_id, date DESC);
CREATE INDEX idx_doc_retail_shifts_pos ON doc_retail_shifts (pos_register_id, date DESC);
CREATE TRIGGER trg_doc_retail_shifts_updated_at BEFORE UPDATE ON doc_retail_shifts FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TABLE doc_retail_receipts (
 id UUID PRIMARY KEY,
 number TEXT NOT NULL DEFAULT '',
 date TIMESTAMPTZ NOT NULL,
 posted BOOLEAN NOT NULL DEFAULT FALSE,
 posted_version INT NOT NULL DEFAULT 0,
 description TEXT NOT NULL DEFAULT '',
 basis_type TEXT,
 basis_id UUID,
 operation TEXT NOT NULL CHECK (operation IN ('sale', 'return', 'work_order_payment', 'work_order_refund')),
 shift_id UUID NOT NULL REFERENCES doc_retail_shifts(id),
 pos_register_id UUID NOT NULL REFERENCES cat_pos_registers(id),
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 warehouse_id UUID REFERENCES cat_warehouses(id),
 currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 customer_id UUID NOT NULL REFERENCES cat_counterparties(id),
 contract_id UUID REFERENCES cat_contracts(id),
 original_receipt_id UUID REFERENCES doc_retail_receipts(id),
 work_order_id UUID REFERENCES doc_work_orders(id),
 settlement_kind TEXT NOT NULL DEFAULT '' CHECK (settlement_kind IN ('', 'debt', 'advance')),
 vat_mode TEXT NOT NULL DEFAULT '' CHECK (vat_mode IN ('', 'included', 'on_top', 'none')),
 total_amount BIGINT NOT NULL DEFAULT 0 CHECK (total_amount >= 0),
 cash_amount BIGINT NOT NULL DEFAULT 0 CHECK (cash_amount >= 0),
 card_amount BIGINT NOT NULL DEFAULT 0 CHECK (card_amount >= 0),
 sbp_amount BIGINT NOT NULL DEFAULT 0 CHECK (sbp_amount >= 0),
 created_by UUID,
 updated_by UUID,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 CHECK ((basis_type IS NULL) = (basis_id IS NULL))
);
COMMENT ON TABLE doc_retail_receipts IS 'Чеки ККМ: розничные продажи, возвраты и оплата/возврат заказ-нарядов с разбивкой по способам оплаты';
CREATE UNIQUE INDEX idx_doc_retail_receipts_number ON doc_retail_receipts (number)
 WHERE NOT deletion_mark AND number != '';
CREATE INDEX idx_doc_retail_receipts_keyset ON doc_retail_receipts (date, id);
CREATE INDEX idx_doc_retail_receipts_shift ON doc_retail_receipts (shift_id, date);
CREATE INDEX idx_doc_retail_receipts_pos ON doc_retail_receipts (pos_register_id, date DESC);
CREATE INDEX idx_doc_retail_receipts_original ON doc_retail_receipts (original_receipt_id)
 WHERE original_receipt_id IS NOT NULL;
CREATE INDEX idx_doc_retail_receipts_work_order ON doc_retail_receipts (work_order_id)
 WHERE work_order_id IS NOT NULL;
CREATE INDEX idx_doc_retail_receipts_basis ON doc_retail_receipts (basis_type, basis_id)
 WHERE basis_id IS NOT NULL;
CREATE TRIGGER trg_doc_retail_receipts_updated_at BEFORE UPDATE ON doc_retail_receipts FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TABLE doc_retail_receipts__goods (
 line_id UUID PRIMARY KEY,
 document_id UUID NOT NULL REFERENCES doc_retail_receipts(id) ON DELETE CASCADE,
 line_no INT NOT NULL,
 item_id UUID NOT NULL REFERENCES cat_items(id),
 characteristic_id UUID REFERENCES cat_item_characteristics(id),
 series_id UUID REFERENCES cat_item_series(id),
 marking_codes TEXT NOT NULL DEFAULT '',
 item_kind TEXT NOT NULL DEFAULT 'goods' CHECK (item_kind IN ('goods', 'service', 'work')),
 unit TEXT NOT NULL DEFAULT '',
 quantity BIGINT NOT NULL CHECK (quantity > 0),
 bin_id UUID REFERENCES cat_storage_bins(id),
 price BIGINT NOT NULL CHECK (price >= 0),
 amount BIGINT NOT NULL CHECK (amount >= 0),
 vat_rate_id UUID REFERENCES cat_vat_rates(id),
 vat_amount BIGINT NOT NULL DEFAULT 0 CHECK (vat_amount >= 0),
 total BIGINT NOT NULL DEFAULT 0 CHECK (total >= 0),
 UNIQUE (document_id, line_no)
);
CREATE INDEX idx_doc_retail_receipts__goods_doc ON doc_retail_receipts__goods (document_id);
CREATE INDEX idx_doc_retail_receipts__goods_item ON doc_retail_receipts__goods (item_id);

CREATE TABLE doc_retail_receipts__payments (
 line_id UUID PRIMARY KEY,
 document_id UUID NOT NULL REFERENCES doc_retail_receipts(id) ON DELETE CASCADE,
 line_no INT NOT NULL,
 method TEXT NOT NULL CHECK (method IN ('cash', 'card', 'sbp')),
 amount BIGINT NOT NULL CHECK (amount > 0),
 UNIQUE (document_id, line_no)
);
CREATE INDEX idx_doc_retail_receipts__payments_doc ON doc_retail_receipts__payments (document_id);

-- One immutable request per receipt. Only the result and revision advance.
CREATE TABLE sys_retail_intents (
 receipt_id UUID PRIMARY KEY REFERENCES doc_retail_receipts(id),
 intent_id UUID NOT NULL UNIQUE,
 pos_register_id UUID NOT NULL REFERENCES cat_pos_registers(id),
 fingerprint TEXT NOT NULL,
 request BYTEA NOT NULL,
 redirect_enc BYTEA,
 result JSONB NOT NULL,
 revision BIGINT NOT NULL DEFAULT 1,
 finished BOOLEAN NOT NULL DEFAULT false,
 fiscal_drive TEXT NOT NULL,
 document_number TEXT,
 bank_ref TEXT,
 UNIQUE (fiscal_drive, document_number),
 UNIQUE (bank_ref)
);
CREATE UNIQUE INDEX idx_retail_pending ON sys_retail_intents(pos_register_id) WHERE NOT finished;
CREATE TABLE sys_retail_evidence (
 receipt_id UUID NOT NULL REFERENCES sys_retail_intents(receipt_id),
 revision BIGINT NOT NULL,
 actor TEXT NOT NULL,
 action TEXT NOT NULL,
 recorded_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 result JSONB NOT NULL,
 PRIMARY KEY (receipt_id,revision)
);
CREATE TABLE doc_pos_cash_operations (
 id UUID PRIMARY KEY,
 number TEXT NOT NULL DEFAULT '',
 date TIMESTAMPTZ NOT NULL,
 posted BOOLEAN NOT NULL DEFAULT FALSE,
 posted_version INT NOT NULL DEFAULT 0,
 description TEXT NOT NULL DEFAULT '',
 operation TEXT NOT NULL CHECK (operation IN ('deposit', 'withdrawal')),
 shift_id UUID NOT NULL REFERENCES doc_retail_shifts(id),
 pos_register_id UUID NOT NULL REFERENCES cat_pos_registers(id),
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 cash_desk_id UUID REFERENCES cat_cash_desks(id),
 amount BIGINT NOT NULL CHECK (amount > 0),
 created_by UUID,
 updated_by UUID,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE doc_pos_cash_operations IS 'Операции по кассе ККМ: внесение размена и выемка (инкассация) наличных в смену';
CREATE UNIQUE INDEX idx_doc_pos_cash_operations_number ON doc_pos_cash_operations (number)
 WHERE NOT deletion_mark AND number != '';
CREATE INDEX idx_doc_pos_cash_operations_keyset ON doc_pos_cash_operations (date, id);
CREATE INDEX idx_doc_pos_cash_operations_shift ON doc_pos_cash_operations (shift_id, date);
CREATE INDEX idx_doc_pos_cash_operations_pos ON doc_pos_cash_operations (pos_register_id, date DESC);
CREATE TRIGGER trg_doc_pos_cash_operations_updated_at BEFORE UPDATE ON doc_pos_cash_operations FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE doc_pos_cash_operations;
DROP TABLE sys_retail_evidence;
DROP TABLE sys_retail_intents;
DROP TABLE doc_retail_receipts__payments;
DROP TABLE doc_retail_receipts__goods;
DROP TABLE doc_retail_receipts;
DROP TABLE doc_retail_shifts;
DROP TABLE cat_pos_registers;
-- +goose StatementEnd
