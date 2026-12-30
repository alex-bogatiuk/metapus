-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));

CREATE TABLE cat_crews (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid_v7(),
 code TEXT NOT NULL DEFAULT '',
 name TEXT NOT NULL,
 parent_id UUID,
 is_folder BOOLEAN NOT NULL DEFAULT FALSE,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE cat_crews IS 'Бригады';
CREATE UNIQUE INDEX idx_cat_crews_code ON cat_crews (code) WHERE NOT deletion_mark;
CREATE INDEX idx_cat_crews_keyset ON cat_crews (name, id);
CREATE TRIGGER trg_cat_crews_updated_at BEFORE UPDATE ON cat_crews FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TABLE cat_employees (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid_v7(),
 code TEXT NOT NULL DEFAULT '',
 name TEXT NOT NULL,
 parent_id UUID,
 is_folder BOOLEAN NOT NULL DEFAULT FALSE,
 crew_id UUID REFERENCES cat_crews(id),
 position TEXT NOT NULL DEFAULT '',
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE cat_employees IS 'Сотрудники';
CREATE UNIQUE INDEX idx_cat_employees_code ON cat_employees (code) WHERE NOT deletion_mark;
CREATE INDEX idx_cat_employees_keyset ON cat_employees (name, id);
CREATE TRIGGER trg_cat_employees_updated_at BEFORE UPDATE ON cat_employees FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TABLE cat_work_order_states (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid_v7(),
 code TEXT NOT NULL DEFAULT '',
 name TEXT NOT NULL,
 parent_id UUID,
 is_folder BOOLEAN NOT NULL DEFAULT FALSE,
 status TEXT NOT NULL CHECK (status IN ('draft','in_progress','completed','closed','cancelled')),
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE cat_work_order_states IS 'Состояния заказ-нарядов';
CREATE UNIQUE INDEX idx_cat_work_order_states_code ON cat_work_order_states (code) WHERE NOT deletion_mark;
CREATE INDEX idx_cat_work_order_states_keyset ON cat_work_order_states (name, id);
CREATE TRIGGER trg_cat_work_order_states_updated_at BEFORE UPDATE ON cat_work_order_states FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

INSERT INTO cat_work_order_states(id,code,name,status) VALUES
 ('01960000-0000-7000-8000-000000000101', 'WS-1', 'Заявка', 'draft'),
 ('01960000-0000-7000-8000-000000000102', 'WS-2', 'В работе', 'in_progress'),
 ('01960000-0000-7000-8000-000000000103', 'WS-3', 'Выполнен', 'completed'),
 ('01960000-0000-7000-8000-000000000104', 'WS-4', 'Закрыт', 'closed'),
 ('01960000-0000-7000-8000-000000000105', 'WS-5', 'Отменён', 'cancelled');

CREATE TABLE doc_work_orders (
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
 cost_currency_id UUID REFERENCES cat_currencies(id),
 price_type_id UUID REFERENCES cat_price_types(id),
 vat_mode TEXT NOT NULL DEFAULT 'none' CHECK (vat_mode IN ('included', 'on_top', 'none')),
 responsible_id UUID REFERENCES cat_employees(id),
 started_at TIMESTAMPTZ,
 completed_at TIMESTAMPTZ,
 closed_at TIMESTAMPTZ,
 state_id UUID NOT NULL REFERENCES cat_work_order_states(id),
 status TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'in_progress', 'completed', 'closed', 'cancelled')),
 workshop_stock BOOLEAN NOT NULL DEFAULT FALSE,
 applied_advance BIGINT NOT NULL DEFAULT 0 CHECK (applied_advance >= 0 AND applied_advance <= total_amount AND (status = 'closed' OR applied_advance=0)),
 total_amount BIGINT NOT NULL DEFAULT 0 CHECK (total_amount >= 0),
 supply_order_id UUID REFERENCES doc_customer_orders(id) CHECK (supply_order_id IS NULL OR status = 'closed'),
 created_by UUID,
 updated_by UUID,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE doc_work_orders IS 'Заказ-наряд';
CREATE UNIQUE INDEX idx_doc_work_orders_number ON doc_work_orders (number)
 WHERE NOT deletion_mark AND number != '';
CREATE INDEX idx_doc_work_orders_keyset ON doc_work_orders (date,id);
CREATE INDEX idx_doc_work_orders_number_trgm ON doc_work_orders USING gin (number gin_trgm_ops);
CREATE INDEX idx_doc_work_orders_organization ON doc_work_orders (organization_id);
CREATE INDEX idx_doc_work_orders_payer ON doc_work_orders (payer_id) WHERE payer_id IS NOT NULL;
CREATE INDEX idx_doc_work_orders_contract ON doc_work_orders (contract_id) WHERE contract_id IS NOT NULL;
CREATE INDEX idx_doc_work_orders_price_type ON doc_work_orders (price_type_id) WHERE price_type_id IS NOT NULL;
CREATE INDEX idx_doc_work_orders_supply_order ON doc_work_orders (supply_order_id) WHERE supply_order_id IS NOT NULL;
CREATE TRIGGER trg_doc_work_orders_updated_at BEFORE UPDATE ON doc_work_orders FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
ALTER TABLE doc_customer_orders ADD CONSTRAINT doc_customer_orders_work_order_id_fkey FOREIGN KEY (work_order_id) REFERENCES doc_work_orders(id);

CREATE TABLE doc_work_orders__works (
 line_id UUID PRIMARY KEY,
 document_id UUID NOT NULL REFERENCES doc_work_orders(id) ON DELETE CASCADE,
 line_no INT NOT NULL,
 work_code INT NOT NULL CHECK (work_code>0),
 item_id UUID NOT NULL REFERENCES cat_items(id),
 quantity BIGINT NOT NULL CHECK (quantity>0),
 item_kind TEXT NOT NULL CHECK (item_kind IN ('service','work')),
 time_norm BIGINT NOT NULL CHECK (time_norm>=0),
 coefficient BIGINT NOT NULL DEFAULT 0 CHECK(coefficient>=0),
 tariff BIGINT NOT NULL CHECK (tariff>=0),
 UNIQUE(document_id,work_code),
 unit TEXT NOT NULL DEFAULT '',
 price BIGINT NOT NULL DEFAULT 0 CHECK (price >= 0),
 amount BIGINT NOT NULL DEFAULT 0 CHECK (amount >= 0),
 vat_rate_id UUID REFERENCES cat_vat_rates(id),
 vat_amount BIGINT NOT NULL DEFAULT 0 CHECK (vat_amount >= 0),
 total BIGINT NOT NULL DEFAULT 0 CHECK (total >= vat_amount)
);
CREATE INDEX idx_doc_work_orders__works_document ON doc_work_orders__works(document_id,line_no);

-- code names a line of goods or materials for the order that supplies it: one
-- sequence serves both parts, so a code is one line of one work order. On
-- closing, supplied is how much of the line closes what the line order_line of
-- the supplying order awaits, and reserve how much of that its reserve gives.
CREATE SEQUENCE work_order_line_codes;
CREATE TABLE doc_work_orders__goods (
 line_id UUID PRIMARY KEY,
 document_id UUID NOT NULL REFERENCES doc_work_orders(id) ON DELETE CASCADE,
 line_no INT NOT NULL,
 code INT NOT NULL UNIQUE CHECK (code>0),
 bin_id UUID REFERENCES cat_storage_bins(id),
 item_id UUID NOT NULL REFERENCES cat_items(id),
 characteristic_id UUID REFERENCES cat_item_characteristics(id),
 series_id UUID REFERENCES cat_item_series(id),
 marking_codes TEXT NOT NULL DEFAULT '',
 quantity BIGINT NOT NULL CHECK (quantity>0),
 unit TEXT NOT NULL DEFAULT '',
 price BIGINT NOT NULL DEFAULT 0 CHECK (price >= 0),
 amount BIGINT NOT NULL DEFAULT 0 CHECK (amount >= 0),
 vat_rate_id UUID REFERENCES cat_vat_rates(id),
 vat_amount BIGINT NOT NULL DEFAULT 0 CHECK (vat_amount >= 0),
 total BIGINT NOT NULL DEFAULT 0 CHECK (total >= vat_amount),
 order_line INT CHECK (order_line>0),
 supplied BIGINT NOT NULL DEFAULT 0 CHECK (supplied>=0 AND supplied<=quantity AND (supplied=0 OR order_line IS NOT NULL)),
 reserve BIGINT NOT NULL DEFAULT 0 CHECK (reserve>=0 AND reserve<=supplied)
);
CREATE INDEX idx_doc_work_orders__goods_document ON doc_work_orders__goods(document_id,line_no);

CREATE TABLE doc_work_orders__materials (
 line_id UUID PRIMARY KEY,
 document_id UUID NOT NULL REFERENCES doc_work_orders(id) ON DELETE CASCADE,
 line_no INT NOT NULL,
 code INT NOT NULL UNIQUE CHECK (code>0),
 work_code INT NOT NULL CHECK (work_code>0),
 bin_id UUID REFERENCES cat_storage_bins(id),
 item_id UUID NOT NULL REFERENCES cat_items(id),
 characteristic_id UUID REFERENCES cat_item_characteristics(id),
 series_id UUID REFERENCES cat_item_series(id),
 marking_codes TEXT NOT NULL DEFAULT '',
 quantity BIGINT NOT NULL CHECK (quantity>0),
 order_line INT CHECK (order_line>0),
 supplied BIGINT NOT NULL DEFAULT 0 CHECK (supplied>=0 AND supplied<=quantity AND (supplied=0 OR order_line IS NOT NULL)),
 reserve BIGINT NOT NULL DEFAULT 0 CHECK (reserve>=0 AND reserve<=supplied),
 FOREIGN KEY(document_id,work_code) REFERENCES doc_work_orders__works(document_id,work_code) DEFERRABLE INITIALLY DEFERRED
);
CREATE INDEX idx_doc_work_orders__materials_document ON doc_work_orders__materials(document_id,line_no);

CREATE TABLE doc_work_orders__performers (
 line_id UUID PRIMARY KEY,
 document_id UUID NOT NULL REFERENCES doc_work_orders(id) ON DELETE CASCADE,
 line_no INT NOT NULL,
 work_code INT NOT NULL CHECK (work_code>0),
 employee_id UUID REFERENCES cat_employees(id),
 crew_id UUID REFERENCES cat_crews(id),
 share BIGINT NOT NULL CHECK (share>0 AND share<=1000000),
 CHECK (num_nonnulls(employee_id,crew_id)=1),
 FOREIGN KEY(document_id,work_code) REFERENCES doc_work_orders__works(document_id,work_code) DEFERRABLE INITIALLY DEFERRED
);
CREATE INDEX idx_doc_work_orders__performers_document ON doc_work_orders__performers(document_id,line_no);

CREATE TABLE reg_work_order_history (
 period            TIMESTAMPTZ NOT NULL,
 work_order_id UUID        NOT NULL,
 state_id          UUID        NOT NULL REFERENCES cat_work_order_states(id),
 status            TEXT        NOT NULL,
 author_id         UUID        NOT NULL,
 PRIMARY KEY (period, work_order_id)
);
COMMENT ON TABLE reg_work_order_history IS 'История состояний заказ-нарядов';
CREATE INDEX idx_work_order_history ON reg_work_order_history(work_order_id,period);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE reg_work_order_history;
DROP TABLE doc_work_orders__performers,doc_work_orders__materials,doc_work_orders__goods,doc_work_orders__works;
DROP SEQUENCE work_order_line_codes;
ALTER TABLE doc_customer_orders DROP CONSTRAINT doc_customer_orders_work_order_id_fkey;
DROP TABLE doc_work_orders;
DROP TABLE cat_work_order_states,cat_employees,cat_crews;
-- +goose StatementEnd
