-- Customer orders, supplier orders, goods receipts and their registers:
-- - stock (Запасы): by organization, warehouse, item and customer order, the
--   zero order (00000000-…) being the free stock and any other a reserve;
-- - customer orders (ЗаказыПокупателей): what an order still awaits;
-- - supplier orders (ЗаказыПоставщикам): what suppliers still have to bring,
--   and which customer order each line was bought for.
-- The platform's statement triggers keep the balances in step with the
-- movements.

-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));

CREATE TABLE doc_customer_orders (
 id UUID PRIMARY KEY,
 number TEXT NOT NULL DEFAULT '',
 date TIMESTAMPTZ NOT NULL,
 posted BOOLEAN NOT NULL DEFAULT FALSE,
 posted_version INT NOT NULL DEFAULT 0,
 description TEXT NOT NULL DEFAULT '',
 customer_id UUID NOT NULL REFERENCES cat_counterparties(id),
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 payer_id      UUID REFERENCES cat_counterparties(id),
 contract_id   UUID REFERENCES cat_contracts(id),
 warehouse_id UUID REFERENCES cat_warehouses(id),
 currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 price_type_id UUID REFERENCES cat_price_types(id),
 work_order_id UUID, -- the work order the order supplies; its key is added with doc_work_orders
 vat_mode TEXT NOT NULL DEFAULT 'none' CHECK (vat_mode IN ('included', 'on_top', 'none')),
 state_id UUID REFERENCES cat_customer_order_states(id),
 status TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'in_progress', 'completed', 'cancelled')),
 total_amount BIGINT NOT NULL DEFAULT 0 CHECK (total_amount >= 0),
 released_reserves JSONB NOT NULL DEFAULT '[]',
 created_by UUID,
 updated_by UUID,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE doc_customer_orders IS 'Заказ покупателя: заказанные запчасти и их резерв на складе';
CREATE UNIQUE INDEX idx_doc_customer_orders_number ON doc_customer_orders (number)
 WHERE NOT deletion_mark AND number != '';
CREATE INDEX idx_doc_customer_orders_keyset ON doc_customer_orders (date,id);
CREATE INDEX idx_doc_customer_orders_number_trgm ON doc_customer_orders USING gin (number gin_trgm_ops);
CREATE INDEX idx_doc_customer_orders_organization ON doc_customer_orders (organization_id);
CREATE INDEX idx_doc_customer_orders_payer ON doc_customer_orders (payer_id) WHERE payer_id IS NOT NULL;
CREATE INDEX idx_doc_customer_orders_contract ON doc_customer_orders (contract_id) WHERE contract_id IS NOT NULL;
CREATE INDEX idx_doc_customer_orders_price_type ON doc_customer_orders (price_type_id) WHERE price_type_id IS NOT NULL;
CREATE INDEX idx_doc_customer_orders_work_order ON doc_customer_orders (work_order_id) WHERE work_order_id IS NOT NULL;
-- One order at a time holds a reserve for a work order.
CREATE UNIQUE INDEX idx_doc_customer_orders_supply ON doc_customer_orders (work_order_id)
 WHERE work_order_id IS NOT NULL AND posted AND NOT deletion_mark AND status = 'in_progress';
CREATE TRIGGER trg_doc_customer_orders_updated_at BEFORE UPDATE ON doc_customer_orders FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

-- Table part goods: reserve is how much of the quantity is reserved now;
-- cancelled and released are what a closed order no longer ships and the
-- reserve it gave back (the order fills them when it is closed).
-- code names the line for its shipments: line_no changes when lines move.
-- Codes come from one sequence, so a code names a line of one order only.
-- work_order_line is the code of the work order's line this one supplies.
CREATE SEQUENCE customer_order_line_codes;
CREATE TABLE doc_customer_orders__goods (
 line_id UUID PRIMARY KEY,
 document_id UUID NOT NULL REFERENCES doc_customer_orders(id) ON DELETE CASCADE,
 line_no INT NOT NULL,
 code INT NOT NULL CHECK (code > 0),
 item_id UUID NOT NULL REFERENCES cat_items(id),
 characteristic_id UUID REFERENCES cat_item_characteristics(id),
 series_id UUID REFERENCES cat_item_series(id),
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
 cancelled BIGINT NOT NULL DEFAULT 0 CHECK (cancelled >= 0 AND cancelled <= quantity),
 released BIGINT NOT NULL DEFAULT 0 CHECK (released >= 0),
 work_order_line INT CHECK (work_order_line > 0),
 UNIQUE (document_id, code),
 UNIQUE (document_id, work_order_line)
);
CREATE INDEX idx_doc_customer_orders__goods_document ON doc_customer_orders__goods (document_id, line_no);

-- The order state history (ИсторияСостоянийЗаказов): an independent
-- information register the order writes when its state changes, before the
-- order's own row is written, so the order has no foreign key here.
CREATE TABLE reg_order_state_history (
 period            TIMESTAMPTZ NOT NULL,
 customer_order_id UUID        NOT NULL,
 state_id          UUID        NOT NULL REFERENCES cat_customer_order_states(id),
 status            TEXT        NOT NULL,
 author_id         UUID        NOT NULL,
 PRIMARY KEY (period, customer_order_id)
);
COMMENT ON TABLE reg_order_state_history IS 'История состояний заказов: с какого момента заказ в каком состоянии и кто его поставил';
CREATE INDEX idx_reg_order_state_history_order ON reg_order_state_history (customer_order_id, period);

CREATE TABLE doc_supplier_orders (
 id UUID PRIMARY KEY,
 number TEXT NOT NULL DEFAULT '',
 date TIMESTAMPTZ NOT NULL,
 posted BOOLEAN NOT NULL DEFAULT FALSE,
 posted_version INT NOT NULL DEFAULT 0,
 basis_type TEXT,
 basis_id UUID,
 CHECK ((basis_type IS NULL) = (basis_id IS NULL)),
 description TEXT NOT NULL DEFAULT '',
 supplier_id UUID NOT NULL REFERENCES cat_counterparties(id),
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 contract_id   UUID REFERENCES cat_contracts(id),
 warehouse_id UUID NOT NULL REFERENCES cat_warehouses(id),
 expected_date DATE,
 price_currency_id UUID REFERENCES cat_currencies(id),
 currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 vat_mode TEXT NOT NULL DEFAULT 'none' CHECK (vat_mode IN ('included', 'on_top', 'none')),
 status TEXT NOT NULL DEFAULT 'in_progress' CHECK (status IN ('in_progress', 'completed', 'cancelled')),
 total_amount BIGINT NOT NULL DEFAULT 0 CHECK (total_amount >= 0),
 created_by UUID,
 updated_by UUID,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE doc_supplier_orders IS 'Заказ поставщику: что, у кого и к какому дню заказано';
CREATE UNIQUE INDEX idx_doc_supplier_orders_number ON doc_supplier_orders (number)
 WHERE NOT deletion_mark AND number != '';
CREATE INDEX idx_doc_supplier_orders_keyset ON doc_supplier_orders (date,id);
CREATE INDEX idx_doc_supplier_orders_organization ON doc_supplier_orders (organization_id);
CREATE INDEX idx_doc_supplier_orders_supplier ON doc_supplier_orders (supplier_id);
CREATE INDEX idx_doc_supplier_orders_contract ON doc_supplier_orders (contract_id) WHERE contract_id IS NOT NULL;
CREATE INDEX idx_doc_supplier_orders_basis ON doc_supplier_orders (basis_type, basis_id) WHERE basis_id IS NOT NULL;
CREATE TRIGGER trg_doc_supplier_orders_updated_at BEFORE UPDATE ON doc_supplier_orders FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

-- Table part goods: customer_order_id is whom the line is bought for, refused
-- is what the supplier will not bring, cancelled what a closed order no longer
-- awaits (the order fills it when it is closed). code names the line for its
-- receipts, as in the customer order, from a sequence of its own.
CREATE SEQUENCE supplier_order_line_codes;
CREATE TABLE doc_supplier_orders__goods (
 line_id UUID PRIMARY KEY,
 document_id UUID NOT NULL REFERENCES doc_supplier_orders(id) ON DELETE CASCADE,
 line_no INT NOT NULL,
 code INT NOT NULL CHECK (code > 0),
 item_id UUID NOT NULL REFERENCES cat_items(id),
 characteristic_id UUID REFERENCES cat_item_characteristics(id),
 quantity BIGINT NOT NULL CHECK (quantity > 0),
 package_id UUID REFERENCES cat_item_packages(id),
 packages BIGINT NOT NULL DEFAULT 0 CHECK (packages >= 0),
 package_ratio BIGINT NOT NULL DEFAULT 0 CHECK (package_ratio >= 0),
 CHECK ((package_id IS NULL) = (package_ratio = 0) AND (package_id IS NULL) = (packages = 0)),
 price BIGINT CHECK (price > 0),
 price_snapshot JSONB,
 refresh_price BOOLEAN NOT NULL DEFAULT FALSE CHECK (NOT refresh_price),
 price_origin TEXT NOT NULL DEFAULT '',
 amount BIGINT NOT NULL DEFAULT 0 CHECK (amount >= 0),
 vat_rate_id UUID REFERENCES cat_vat_rates(id),
 vat_amount BIGINT NOT NULL DEFAULT 0 CHECK (vat_amount >= 0),
 total BIGINT NOT NULL DEFAULT 0 CHECK (total >= vat_amount),
 customer_order_id UUID REFERENCES doc_customer_orders(id),
 refused BIGINT NOT NULL DEFAULT 0 CHECK (refused >= 0),
 cancelled BIGINT NOT NULL DEFAULT 0 CHECK (cancelled >= 0),
 CHECK (refused + cancelled <= quantity),
 UNIQUE (document_id, code)
);
CREATE INDEX idx_doc_supplier_orders__goods_package ON doc_supplier_orders__goods (package_id) WHERE package_id IS NOT NULL;
CREATE INDEX idx_doc_supplier_orders__goods_document ON doc_supplier_orders__goods (document_id, line_no);
CREATE INDEX idx_doc_supplier_orders__goods_order ON doc_supplier_orders__goods (customer_order_id) WHERE customer_order_id IS NOT NULL;

CREATE TABLE doc_goods_receipts (
 id UUID PRIMARY KEY,
 number TEXT NOT NULL DEFAULT '',
 date TIMESTAMPTZ NOT NULL,
 posted BOOLEAN NOT NULL DEFAULT FALSE,
 posted_version INT NOT NULL DEFAULT 0,
 basis_type TEXT,
 basis_id UUID,
 CHECK ((basis_type IS NULL) = (basis_id IS NULL)),
 description TEXT NOT NULL DEFAULT '',
 supplier_id UUID NOT NULL REFERENCES cat_counterparties(id),
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 contract_id   UUID REFERENCES cat_contracts(id),
 warehouse_id UUID NOT NULL REFERENCES cat_warehouses(id),
 currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 vat_mode TEXT NOT NULL DEFAULT 'none' CHECK (vat_mode IN ('included', 'on_top', 'none')),
 input_vat TEXT NOT NULL DEFAULT 'cost' CHECK (input_vat IN ('deduct', 'cost')),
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
COMMENT ON TABLE doc_goods_receipts IS 'Приходная накладная: поступление запчастей от поставщика на склад';
CREATE UNIQUE INDEX idx_doc_goods_receipts_number ON doc_goods_receipts (number)
 WHERE NOT deletion_mark AND number != '';
CREATE INDEX idx_doc_goods_receipts_keyset ON doc_goods_receipts (date,id);
CREATE INDEX idx_doc_goods_receipts_organization ON doc_goods_receipts (organization_id);
CREATE INDEX idx_doc_goods_receipts_contract ON doc_goods_receipts (contract_id) WHERE contract_id IS NOT NULL;
CREATE INDEX idx_doc_goods_receipts_basis ON doc_goods_receipts (basis_type, basis_id) WHERE basis_id IS NOT NULL;
CREATE TRIGGER trg_doc_goods_receipts_updated_at BEFORE UPDATE ON doc_goods_receipts FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

-- Table part goods: one row per line, replaced with the document. A line of a
-- supplier order names it and the code of its line; placed_order_id is the
-- customer order that line was bought for, customer_order_id the one the goods
-- are reserved for on arrival.
CREATE TABLE doc_goods_receipts__goods (
 line_id UUID PRIMARY KEY,
 document_id UUID NOT NULL REFERENCES doc_goods_receipts(id) ON DELETE CASCADE,
 line_no INT NOT NULL,
 item_id UUID NOT NULL REFERENCES cat_items(id),
 characteristic_id UUID REFERENCES cat_item_characteristics(id),
 series_id UUID REFERENCES cat_item_series(id),
 marking_codes TEXT NOT NULL DEFAULT '',
 quantity BIGINT NOT NULL CHECK (quantity > 0),
 package_id UUID REFERENCES cat_item_packages(id),
 packages BIGINT NOT NULL DEFAULT 0 CHECK (packages >= 0),
 package_ratio BIGINT NOT NULL DEFAULT 0 CHECK (package_ratio >= 0),
 CHECK ((package_id IS NULL) = (package_ratio = 0) AND (package_id IS NULL) = (packages = 0)),
 price BIGINT NOT NULL DEFAULT 0 CHECK (price >= 0),
 amount BIGINT NOT NULL DEFAULT 0 CHECK (amount >= 0),
 vat_rate_id UUID REFERENCES cat_vat_rates(id),
 vat_amount BIGINT NOT NULL DEFAULT 0 CHECK (vat_amount >= 0),
 total BIGINT NOT NULL DEFAULT 0 CHECK (total >= vat_amount),
 customer_order_id UUID REFERENCES doc_customer_orders(id),
 supplier_order_id UUID REFERENCES doc_supplier_orders(id),
 supplier_order_line INT CHECK (supplier_order_line > 0),
 placed_order_id UUID REFERENCES doc_customer_orders(id),
 bin_id UUID REFERENCES cat_storage_bins(id),
 CHECK (supplier_order_id IS NOT NULL OR supplier_order_line IS NULL AND placed_order_id IS NULL)
);
CREATE INDEX idx_doc_goods_receipts__goods_package ON doc_goods_receipts__goods (package_id) WHERE package_id IS NOT NULL;
CREATE INDEX idx_doc_goods_receipts__goods_document ON doc_goods_receipts__goods (document_id, line_no);
CREATE INDEX idx_doc_goods_receipts__goods_order ON doc_goods_receipts__goods (customer_order_id) WHERE customer_order_id IS NOT NULL;
CREATE INDEX idx_doc_goods_receipts__goods_supplier_order ON doc_goods_receipts__goods (supplier_order_id) WHERE supplier_order_id IS NOT NULL;
CREATE INDEX idx_doc_goods_receipts__goods_series ON doc_goods_receipts__goods (series_id) WHERE series_id IS NOT NULL;

-- Table part prepayment: the advances that pay the receipt, an empty order
-- being the advance without an order.
CREATE TABLE doc_goods_receipts__prepayment (
 line_id UUID PRIMARY KEY,
 document_id UUID NOT NULL REFERENCES doc_goods_receipts(id) ON DELETE CASCADE,
 line_no INT NOT NULL,
 supplier_order_id UUID REFERENCES doc_supplier_orders(id),
 amount BIGINT NOT NULL CHECK (amount > 0)
);
CREATE INDEX idx_doc_goods_receipts__prepayment_document ON doc_goods_receipts__prepayment (document_id, line_no);
CREATE INDEX idx_doc_goods_receipts__prepayment_order ON doc_goods_receipts__prepayment (supplier_order_id) WHERE supplier_order_id IS NOT NULL;

-- The registers are declared in Go (domain/registers/*); their tables follow
-- migration.AccumulationDDL of each declaration. The customer order
-- dimension has no foreign key: the free stock has the zero order, and an
-- order's movements must not depend on when its own row is written, and the tenant
-- migration checks them against it. The platform's shared triggers keep the
-- balances (db/migrations/00005_accumulation_registers.sql).
CREATE TABLE reg_stock_movements (
 line_id           UUID        PRIMARY KEY,
 recorder_id       UUID        NOT NULL,
 recorder_type     TEXT        NOT NULL,
 recorder_version  INT         NOT NULL,
 period            TIMESTAMPTZ NOT NULL,
 record_type       TEXT        NOT NULL CHECK (record_type IN ('receipt', 'expense')),
 created_at        TIMESTAMPTZ NOT NULL,
 organization_id   UUID        NOT NULL REFERENCES cat_organizations(id),
 warehouse_id      UUID        NOT NULL REFERENCES cat_warehouses(id),
 item_id           UUID        NOT NULL REFERENCES cat_items(id),
 characteristic_id UUID        NOT NULL,
 series_id         UUID        NOT NULL,
 customer_order_id UUID        NOT NULL,
 quantity          BIGINT      NOT NULL CHECK (quantity > 0)
);
COMMENT ON TABLE reg_stock_movements IS 'Запасы — движения свободного остатка (нулевой заказ) и резервов под заказы, с опциональными характеристиками и сериями';
CREATE INDEX idx_reg_stock_movements_recorder ON reg_stock_movements (recorder_id, recorder_version);
CREATE INDEX idx_reg_stock_movements_dimensions ON reg_stock_movements (organization_id, warehouse_id, item_id, characteristic_id, series_id, customer_order_id, period);
CREATE INDEX idx_reg_stock_movements_period ON reg_stock_movements (period, line_id);
-- What made the reserve of an order.
CREATE INDEX idx_reg_stock_movements_order ON reg_stock_movements (customer_order_id, item_id, characteristic_id)
 WHERE customer_order_id <> '00000000-0000-0000-0000-000000000000';
-- Fast batch traceability by series.
CREATE INDEX idx_reg_stock_movements_series ON reg_stock_movements (series_id, period)
 WHERE series_id <> '00000000-0000-0000-0000-000000000000';
CREATE TRIGGER trg_reg_stock_immutable BEFORE UPDATE ON reg_stock_movements
    FOR EACH ROW EXECUTE FUNCTION sys_accumulation_movements_immutable();

CREATE TABLE reg_stock_balances (
 organization_id   UUID        NOT NULL REFERENCES cat_organizations(id),
 warehouse_id      UUID        NOT NULL REFERENCES cat_warehouses(id),
 item_id           UUID        NOT NULL REFERENCES cat_items(id),
 characteristic_id UUID        NOT NULL,
 series_id         UUID        NOT NULL,
 customer_order_id UUID        NOT NULL,
 quantity          BIGINT      NOT NULL DEFAULT 0,
 updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
 PRIMARY KEY (organization_id, warehouse_id, item_id, characteristic_id, series_id, customer_order_id)
);
COMMENT ON TABLE reg_stock_balances IS 'Запасы — свободный остаток и резервы, ведутся триггерами движений';
CREATE INDEX idx_reg_stock_balances_series ON reg_stock_balances (series_id)
 WHERE series_id <> '00000000-0000-0000-0000-000000000000' AND quantity <> 0;
CREATE TRIGGER trg_reg_stock_balances_insert
    AFTER INSERT ON reg_stock_movements
    REFERENCING NEW TABLE AS new_rows
    FOR EACH STATEMENT EXECUTE FUNCTION sys_accumulation_balances('reg_stock_balances', 'organization_id,warehouse_id,item_id,characteristic_id,series_id,customer_order_id', 'quantity');
CREATE TRIGGER trg_reg_stock_balances_delete
    AFTER DELETE ON reg_stock_movements
    REFERENCING OLD TABLE AS old_rows
    FOR EACH STATEMENT EXECUTE FUNCTION sys_accumulation_balances('reg_stock_balances', 'organization_id,warehouse_id,item_id,characteristic_id,series_id,customer_order_id', 'quantity');

-- Historical checkpoints of stock balances, independent of the current
-- balance table. The platform worker publishes complete UTC month boundaries.
CREATE TABLE reg_stock_months (
 _boundary DATE PRIMARY KEY CHECK (extract(day FROM _boundary)=1)
);
CREATE TABLE reg_stock_month_totals (
 _boundary DATE NOT NULL REFERENCES reg_stock_months(_boundary) ON DELETE CASCADE,
 organization_id UUID NOT NULL,
 warehouse_id UUID NOT NULL,
 item_id UUID NOT NULL,
 characteristic_id UUID NOT NULL,
 series_id UUID NOT NULL,
 customer_order_id UUID NOT NULL,
 quantity NUMERIC NOT NULL,
 PRIMARY KEY (_boundary, organization_id, warehouse_id, item_id, characteristic_id, series_id, customer_order_id)
);
CREATE TABLE reg_stock_month_dirty (_boundary DATE NOT NULL);
CREATE INDEX idx_reg_stock_month_dirty_boundary ON reg_stock_month_dirty (_boundary);
CREATE TRIGGER trg_reg_stock_month_dirty_insert
    AFTER INSERT ON reg_stock_movements REFERENCING NEW TABLE AS new_rows
    FOR EACH STATEMENT EXECUTE FUNCTION sys_accumulation_monthly_dirty('reg_stock_month_dirty');
CREATE TRIGGER trg_reg_stock_month_dirty_delete
    AFTER DELETE ON reg_stock_movements REFERENCING OLD TABLE AS old_rows
    FOR EACH STATEMENT EXECUTE FUNCTION sys_accumulation_monthly_dirty('reg_stock_month_dirty');
CREATE TRIGGER trg_reg_stock_month_dirty_truncate
    AFTER TRUNCATE ON reg_stock_movements
    FOR EACH STATEMENT EXECUTE FUNCTION sys_accumulation_monthly_dirty('reg_stock_month_dirty');

CREATE TABLE reg_customer_orders_movements (
 line_id           UUID        PRIMARY KEY,
 recorder_id       UUID        NOT NULL,
 recorder_type     TEXT        NOT NULL,
 recorder_version  INT         NOT NULL,
 period            TIMESTAMPTZ NOT NULL,
 record_type       TEXT        NOT NULL CHECK (record_type IN ('receipt', 'expense')),
 created_at        TIMESTAMPTZ NOT NULL,
 customer_order_id UUID        NOT NULL,
 order_line        TEXT        NOT NULL,
 item_id           UUID        NOT NULL REFERENCES cat_items(id),
 characteristic_id UUID        NOT NULL,
 organization_id   UUID        NOT NULL REFERENCES cat_organizations(id),
 quantity          BIGINT      NOT NULL CHECK (quantity > 0)
);
COMMENT ON TABLE reg_customer_orders_movements IS 'Заказы покупателей — заказано (приход) и отгружено (расход)';
CREATE INDEX idx_reg_customer_orders_movements_recorder ON reg_customer_orders_movements (recorder_id, recorder_version);
CREATE INDEX idx_reg_customer_orders_movements_dimensions ON reg_customer_orders_movements (customer_order_id, order_line, item_id, characteristic_id, organization_id, period);
CREATE INDEX idx_reg_customer_orders_movements_period ON reg_customer_orders_movements (period, line_id);
CREATE TRIGGER trg_reg_customer_orders_immutable BEFORE UPDATE ON reg_customer_orders_movements
    FOR EACH ROW EXECUTE FUNCTION sys_accumulation_movements_immutable();

CREATE TABLE reg_customer_orders_balances (
 customer_order_id UUID        NOT NULL,
 order_line        TEXT        NOT NULL,
 item_id           UUID        NOT NULL REFERENCES cat_items(id),
 characteristic_id UUID        NOT NULL,
 organization_id   UUID        NOT NULL REFERENCES cat_organizations(id),
 quantity          BIGINT      NOT NULL DEFAULT 0,
 updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
 PRIMARY KEY (customer_order_id, order_line, item_id, characteristic_id, organization_id)
);
COMMENT ON TABLE reg_customer_orders_balances IS 'Заказы покупателей — остаток к отгрузке, ведётся триггерами движений';
CREATE TRIGGER trg_reg_customer_orders_balances_insert
    AFTER INSERT ON reg_customer_orders_movements
    REFERENCING NEW TABLE AS new_rows
    FOR EACH STATEMENT EXECUTE FUNCTION sys_accumulation_balances('reg_customer_orders_balances', 'customer_order_id,order_line,item_id,characteristic_id,organization_id', 'quantity');
CREATE TRIGGER trg_reg_customer_orders_balances_delete
    AFTER DELETE ON reg_customer_orders_movements
    REFERENCING OLD TABLE AS old_rows
    FOR EACH STATEMENT EXECUTE FUNCTION sys_accumulation_balances('reg_customer_orders_balances', 'customer_order_id,order_line,item_id,characteristic_id,organization_id', 'quantity');

CREATE TABLE reg_supplier_orders_movements (
 line_id           UUID        PRIMARY KEY,
 recorder_id       UUID        NOT NULL,
 recorder_type     TEXT        NOT NULL,
 recorder_version  INT         NOT NULL,
 period            TIMESTAMPTZ NOT NULL,
 record_type       TEXT        NOT NULL CHECK (record_type IN ('receipt', 'expense')),
 created_at        TIMESTAMPTZ NOT NULL,
 organization_id   UUID        NOT NULL REFERENCES cat_organizations(id),
 supplier_id       UUID        NOT NULL REFERENCES cat_counterparties(id),
 warehouse_id      UUID        NOT NULL REFERENCES cat_warehouses(id),
 supplier_order_id UUID        NOT NULL,
 order_line        TEXT        NOT NULL,
 item_id           UUID        NOT NULL REFERENCES cat_items(id),
 characteristic_id UUID        NOT NULL,
 customer_order_id UUID        NOT NULL,
 quantity          BIGINT      NOT NULL CHECK (quantity > 0)
);
COMMENT ON TABLE reg_supplier_orders_movements IS 'Заказы поставщикам — заказано (приход) и поступило (расход); нулевой заказ покупателя означает закупку на склад';
CREATE INDEX idx_reg_supplier_orders_movements_recorder ON reg_supplier_orders_movements (recorder_id, recorder_version);
CREATE INDEX idx_reg_supplier_orders_movements_dimensions ON reg_supplier_orders_movements (organization_id, supplier_id, warehouse_id, supplier_order_id, order_line, item_id, characteristic_id, customer_order_id, period);
CREATE INDEX idx_reg_supplier_orders_movements_period ON reg_supplier_orders_movements (period, line_id);
CREATE TRIGGER trg_reg_supplier_orders_immutable BEFORE UPDATE ON reg_supplier_orders_movements
    FOR EACH ROW EXECUTE FUNCTION sys_accumulation_movements_immutable();

CREATE TABLE reg_supplier_orders_balances (
 organization_id   UUID        NOT NULL REFERENCES cat_organizations(id),
 supplier_id       UUID        NOT NULL REFERENCES cat_counterparties(id),
 warehouse_id      UUID        NOT NULL REFERENCES cat_warehouses(id),
 supplier_order_id UUID        NOT NULL,
 order_line        TEXT        NOT NULL,
 item_id           UUID        NOT NULL REFERENCES cat_items(id),
 characteristic_id UUID        NOT NULL,
 customer_order_id UUID        NOT NULL,
 quantity          BIGINT      NOT NULL DEFAULT 0,
 updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
 PRIMARY KEY (organization_id, supplier_id, warehouse_id, supplier_order_id, order_line, item_id, characteristic_id, customer_order_id)
);
COMMENT ON TABLE reg_supplier_orders_balances IS 'Заказы поставщикам — что ещё едет, ведётся триггерами движений';
CREATE INDEX idx_reg_supplier_orders_balances_order ON reg_supplier_orders_balances (supplier_order_id);
CREATE INDEX idx_reg_supplier_orders_balances_customer_order ON reg_supplier_orders_balances (customer_order_id) WHERE quantity <> 0;
CREATE TRIGGER trg_reg_supplier_orders_balances_insert
    AFTER INSERT ON reg_supplier_orders_movements
    REFERENCING NEW TABLE AS new_rows
    FOR EACH STATEMENT EXECUTE FUNCTION sys_accumulation_balances('reg_supplier_orders_balances', 'organization_id,supplier_id,warehouse_id,supplier_order_id,order_line,item_id,characteristic_id,customer_order_id', 'quantity');
CREATE TRIGGER trg_reg_supplier_orders_balances_delete
    AFTER DELETE ON reg_supplier_orders_movements
    REFERENCING OLD TABLE AS old_rows
    FOR EACH STATEMENT EXECUTE FUNCTION sys_accumulation_balances('reg_supplier_orders_balances', 'organization_id,supplier_id,warehouse_id,supplier_order_id,order_line,item_id,characteristic_id,customer_order_id', 'quantity');

CREATE TABLE reg_supplier_settlements_movements (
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
COMMENT ON TABLE reg_supplier_settlements_movements IS 'Расчёты с поставщиками — движения по накладным; нулевой договор и пустой документ означают расчёты без них';
CREATE INDEX idx_reg_supplier_settlements_movements_recorder ON reg_supplier_settlements_movements (recorder_id, recorder_version);
CREATE INDEX idx_reg_supplier_settlements_movements_dimensions ON reg_supplier_settlements_movements (organization_id, counterparty_id, contract_id, currency_id, kind, settlement_document_type, settlement_document_id, period);
CREATE INDEX idx_reg_supplier_settlements_movements_period ON reg_supplier_settlements_movements (period, line_id);
CREATE TRIGGER trg_reg_supplier_settlements_immutable BEFORE UPDATE ON reg_supplier_settlements_movements
    FOR EACH ROW EXECUTE FUNCTION sys_accumulation_movements_immutable();

CREATE TABLE reg_supplier_settlements_balances (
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
CREATE INDEX idx_reg_supplier_settlements_balances_document ON reg_supplier_settlements_balances (settlement_document_id, kind);
COMMENT ON TABLE reg_supplier_settlements_balances IS 'Расчёты с поставщиками — остатки в валюте документа, ведутся триггерами движений';
CREATE TRIGGER trg_reg_supplier_settlements_balances_insert
    AFTER INSERT ON reg_supplier_settlements_movements
    REFERENCING NEW TABLE AS new_rows
    FOR EACH STATEMENT EXECUTE FUNCTION sys_accumulation_balances('reg_supplier_settlements_balances', 'organization_id,counterparty_id,contract_id,currency_id,kind,settlement_document_type,settlement_document_id', 'amount', 'drop_zero');
CREATE TRIGGER trg_reg_supplier_settlements_balances_delete
    AFTER DELETE ON reg_supplier_settlements_movements
    REFERENCING OLD TABLE AS old_rows
    FOR EACH STATEMENT EXECUTE FUNCTION sys_accumulation_balances('reg_supplier_settlements_balances', 'organization_id,counterparty_id,contract_id,currency_id,kind,settlement_document_type,settlement_document_id', 'amount', 'drop_zero');

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE reg_supplier_settlements_balances;
DROP TABLE reg_supplier_settlements_movements;
DROP TABLE reg_supplier_orders_balances;
DROP TABLE reg_supplier_orders_movements;
DROP TABLE reg_customer_orders_balances;
DROP TABLE reg_customer_orders_movements;
DROP TABLE reg_stock_movements;
DROP TABLE reg_stock_month_dirty;
DROP TABLE reg_stock_month_totals;
DROP TABLE reg_stock_months;
DROP TABLE reg_stock_balances;
DROP TABLE doc_goods_receipts__prepayment;
DROP TABLE doc_goods_receipts__goods;
DROP TABLE doc_goods_receipts;
DROP TABLE doc_supplier_orders__goods;
DROP SEQUENCE supplier_order_line_codes;
DROP TABLE doc_supplier_orders;
DROP TABLE reg_order_state_history;
DROP TABLE doc_customer_orders__goods;
DROP SEQUENCE customer_order_line_codes;
DROP TABLE doc_customer_orders;
-- +goose StatementEnd
