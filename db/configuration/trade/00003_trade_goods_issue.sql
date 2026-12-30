-- Goods issues (Расходная накладная): parts sold to a customer from a
-- warehouse, under a customer order or not. Posting takes them from the
-- stock (reserve is the part from the order's reserve) and the order; none of the registers goes below zero.

-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));

CREATE TABLE doc_goods_issues (
 id UUID PRIMARY KEY,
 number TEXT NOT NULL DEFAULT '',
 date TIMESTAMPTZ NOT NULL,
 posted BOOLEAN NOT NULL DEFAULT FALSE,
 posted_version INT NOT NULL DEFAULT 0,
 basis_type TEXT,
 basis_id UUID,
 CHECK ((basis_type IS NULL) = (basis_id IS NULL)),
 description TEXT NOT NULL DEFAULT '',
 customer_id UUID NOT NULL REFERENCES cat_counterparties(id),
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 payer_id      UUID REFERENCES cat_counterparties(id),
 contract_id   UUID REFERENCES cat_contracts(id),
 warehouse_id UUID REFERENCES cat_warehouses(id),
 currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 vat_mode TEXT NOT NULL DEFAULT 'none' CHECK (vat_mode IN ('included', 'on_top', 'none')),
 customer_order_id UUID REFERENCES doc_customer_orders(id),
 total_amount BIGINT NOT NULL DEFAULT 0 CHECK (total_amount >= 0),
 due_date DATE NOT NULL,
 allocation_mode TEXT NOT NULL DEFAULT 'auto' CHECK (allocation_mode IN ('auto', 'manual')),
 created_by UUID,
 updated_by UUID,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE doc_goods_issues IS 'Расходная накладная: продажа запчастей покупателю со склада';
CREATE UNIQUE INDEX idx_doc_goods_issues_number ON doc_goods_issues (number)
 WHERE NOT deletion_mark AND number != '';
CREATE INDEX idx_doc_goods_issues_keyset ON doc_goods_issues (date,id);
CREATE INDEX idx_doc_goods_issues_organization ON doc_goods_issues (organization_id);
CREATE INDEX idx_doc_goods_issues_payer ON doc_goods_issues (payer_id) WHERE payer_id IS NOT NULL;
CREATE INDEX idx_doc_goods_issues_contract ON doc_goods_issues (contract_id) WHERE contract_id IS NOT NULL;
CREATE INDEX idx_doc_goods_issues_basis ON doc_goods_issues (basis_type, basis_id) WHERE basis_id IS NOT NULL;
CREATE INDEX idx_doc_goods_issues_order ON doc_goods_issues (customer_order_id) WHERE customer_order_id IS NOT NULL;
CREATE TRIGGER trg_doc_goods_issues_updated_at BEFORE UPDATE ON doc_goods_issues FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

-- Table part goods: one row per line, replaced with the document.
CREATE TABLE doc_goods_issues__goods (
 line_id UUID PRIMARY KEY,
 document_id UUID NOT NULL REFERENCES doc_goods_issues(id) ON DELETE CASCADE,
 line_no INT NOT NULL,
 item_id UUID NOT NULL REFERENCES cat_items(id),
 characteristic_id UUID REFERENCES cat_item_characteristics(id),
 series_id UUID REFERENCES cat_item_series(id),
 marking_codes TEXT NOT NULL DEFAULT '',
 item_kind TEXT NOT NULL DEFAULT 'goods' CHECK (item_kind IN ('goods', 'service', 'work')),
 unit TEXT NOT NULL DEFAULT '',
 time_norm BIGINT NOT NULL DEFAULT 0 CHECK (time_norm >= 0),
 tariff BIGINT NOT NULL DEFAULT 0 CHECK (tariff >= 0),
 quantity BIGINT NOT NULL CHECK (quantity > 0),
 reserve BIGINT NOT NULL DEFAULT 0 CHECK (reserve >= 0 AND reserve <= quantity),
 price BIGINT NOT NULL DEFAULT 0 CHECK (price >= 0),
 amount BIGINT NOT NULL DEFAULT 0 CHECK (amount >= 0),
 vat_rate_id UUID REFERENCES cat_vat_rates(id),
 vat_amount BIGINT NOT NULL DEFAULT 0 CHECK (vat_amount >= 0),
 total BIGINT NOT NULL DEFAULT 0 CHECK (total >= vat_amount),
 order_line INT CHECK (order_line > 0),
 bin_id UUID REFERENCES cat_storage_bins(id)
);
CREATE INDEX idx_doc_goods_issues__goods_document ON doc_goods_issues__goods (document_id, line_no);

-- Table part prepayment: the advances that pay the issue, an empty order
-- being the advance without an order.
CREATE TABLE doc_goods_issues__prepayment (
 line_id UUID PRIMARY KEY,
 document_id UUID NOT NULL REFERENCES doc_goods_issues(id) ON DELETE CASCADE,
 line_no INT NOT NULL,
 customer_order_id UUID REFERENCES doc_customer_orders(id),
 amount BIGINT NOT NULL CHECK (amount > 0)
);
CREATE INDEX idx_doc_goods_issues__prepayment_document ON doc_goods_issues__prepayment (document_id, line_no);
CREATE INDEX idx_doc_goods_issues__prepayment_order ON doc_goods_issues__prepayment (customer_order_id) WHERE customer_order_id IS NOT NULL;

CREATE TABLE reg_customer_settlements_movements (
 line_id           UUID        PRIMARY KEY,
 recorder_id       UUID        NOT NULL,
 recorder_type     TEXT        NOT NULL,
 recorder_version  INT         NOT NULL,
 period            TIMESTAMPTZ NOT NULL,
 record_type       TEXT        NOT NULL CHECK (record_type IN ('receipt', 'expense')),
 created_at        TIMESTAMPTZ NOT NULL,
 organization_id   UUID        NOT NULL REFERENCES cat_organizations(id),
 counterparty_id   UUID        NOT NULL REFERENCES cat_counterparties(id),
 contract_id       UUID        NOT NULL,
 currency_id       UUID        NOT NULL REFERENCES cat_currencies(id),
 kind              TEXT        NOT NULL CHECK (kind IN ('debt', 'advance')),
 settlement_document_type TEXT NOT NULL,
 settlement_document_id   UUID NOT NULL,
 amount            BIGINT      NOT NULL CHECK (amount > 0)
);
COMMENT ON TABLE reg_customer_settlements_movements IS 'Расчёты с покупателями — движения по накладным и заказам; нулевой договор и пустой документ означают расчёты без них';
CREATE INDEX idx_reg_customer_settlements_movements_recorder ON reg_customer_settlements_movements (recorder_id, recorder_version);
CREATE INDEX idx_reg_customer_settlements_movements_dimensions ON reg_customer_settlements_movements (organization_id, counterparty_id, contract_id, currency_id, kind, settlement_document_type, settlement_document_id, period);
CREATE INDEX idx_reg_customer_settlements_movements_period ON reg_customer_settlements_movements (period, line_id);
CREATE TRIGGER trg_reg_customer_settlements_immutable BEFORE UPDATE ON reg_customer_settlements_movements
    FOR EACH ROW EXECUTE FUNCTION sys_accumulation_movements_immutable();

CREATE TABLE reg_customer_settlements_balances (
 organization_id   UUID        NOT NULL REFERENCES cat_organizations(id),
 counterparty_id   UUID        NOT NULL REFERENCES cat_counterparties(id),
 contract_id       UUID        NOT NULL,
 currency_id       UUID        NOT NULL REFERENCES cat_currencies(id),
 kind              TEXT        NOT NULL CHECK (kind IN ('debt', 'advance')),
 settlement_document_type TEXT NOT NULL,
 settlement_document_id   UUID NOT NULL,
 amount            BIGINT      NOT NULL DEFAULT 0,
 updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
 PRIMARY KEY (organization_id, counterparty_id, contract_id, currency_id, kind, settlement_document_type, settlement_document_id)
);
-- A payment on the basis of a document and the order's guard look for its position alone.
CREATE INDEX idx_reg_customer_settlements_balances_document ON reg_customer_settlements_balances (settlement_document_id, kind);
COMMENT ON TABLE reg_customer_settlements_balances IS 'Расчёты с покупателями — остатки в валюте документа, ведутся триггерами движений';
CREATE TRIGGER trg_reg_customer_settlements_balances_insert
    AFTER INSERT ON reg_customer_settlements_movements
    REFERENCING NEW TABLE AS new_rows
    FOR EACH STATEMENT EXECUTE FUNCTION sys_accumulation_balances('reg_customer_settlements_balances', 'organization_id,counterparty_id,contract_id,currency_id,kind,settlement_document_type,settlement_document_id', 'amount', 'drop_zero');
CREATE TRIGGER trg_reg_customer_settlements_balances_delete
    AFTER DELETE ON reg_customer_settlements_movements
    REFERENCING OLD TABLE AS old_rows
    FOR EACH STATEMENT EXECUTE FUNCTION sys_accumulation_balances('reg_customer_settlements_balances', 'organization_id,counterparty_id,contract_id,currency_id,kind,settlement_document_type,settlement_document_id', 'amount', 'drop_zero');

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE reg_customer_settlements_balances;
DROP TABLE reg_customer_settlements_movements;
DROP TABLE doc_goods_issues__prepayment;
DROP TABLE doc_goods_issues__goods;
DROP TABLE doc_goods_issues;
-- +goose StatementEnd
