-- Trade catalogs: VAT rates (Ставки НДС), items (Номенклатура), warehouses
-- (Склады), price types (Виды цен) and customer order states (Состояния заказов покупателей) with the states
-- every store starts with.

-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
-- VAT rates (Ставки НДС): a rate is a row, not a constant, since the law
-- changes them. The first ones every tenant starts with are named in Go
-- (vat_rate.Standard, …).
CREATE TABLE cat_vat_rates (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid_v7(),
 code TEXT NOT NULL DEFAULT '',
 name TEXT NOT NULL,
 parent_id UUID REFERENCES cat_vat_rates(id),
 is_folder BOOLEAN NOT NULL DEFAULT FALSE,
 percent BIGINT NOT NULL DEFAULT 0 CHECK (percent BETWEEN 0 AND 1000000),
 exempt BOOLEAN NOT NULL DEFAULT FALSE,
 is_main BOOLEAN NOT NULL DEFAULT FALSE,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 _deleted_at TIMESTAMPTZ,
 _txid BIGINT NOT NULL DEFAULT txid_current(),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 CHECK (NOT exempt OR percent = 0)
);
COMMENT ON TABLE cat_vat_rates IS 'Ставки НДС: процент в 1/10000, «Без НДС» отличается от 0%';
CREATE UNIQUE INDEX idx_cat_vat_rates_code ON cat_vat_rates (code)
 WHERE _deleted_at IS NULL AND code != '';
CREATE INDEX idx_cat_vat_rates_keyset ON cat_vat_rates (name,id);
CREATE UNIQUE INDEX idx_cat_vat_rates_main ON cat_vat_rates (is_main)
 WHERE is_main AND NOT deletion_mark AND _deleted_at IS NULL;
CREATE FUNCTION trade_clear_main_on_mark() RETURNS trigger AS $$
BEGIN
 NEW.is_main := FALSE;
 RETURN NEW;
END;
$$ LANGUAGE plpgsql;
CREATE TRIGGER trg_cat_vat_rates_clear_main BEFORE UPDATE OF deletion_mark ON cat_vat_rates
 FOR EACH ROW WHEN (NEW.deletion_mark AND NOT OLD.deletion_mark)
 EXECUTE FUNCTION trade_clear_main_on_mark();
CREATE TRIGGER trg_cat_vat_rates_txid BEFORE UPDATE ON cat_vat_rates FOR EACH ROW EXECUTE FUNCTION update_txid_column();
CREATE TRIGGER trg_cat_vat_rates_soft_delete BEFORE UPDATE OF deletion_mark ON cat_vat_rates FOR EACH ROW EXECUTE FUNCTION soft_delete_with_timestamp();
CREATE TRIGGER trg_cat_vat_rates_updated_at BEFORE UPDATE ON cat_vat_rates FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
INSERT INTO cat_vat_rates (id, code, name, percent, exempt, is_main) VALUES
 ('01960000-0000-7000-8000-000000000101', 'VAT22', '22%', 220000, FALSE, TRUE),
 ('01960000-0000-7000-8000-000000000102', 'VAT20', '20%', 200000, FALSE, FALSE),
 ('01960000-0000-7000-8000-000000000103', 'VAT10', '10%', 100000, FALSE, FALSE),
 ('01960000-0000-7000-8000-000000000104', 'VAT7', '7%', 70000, FALSE, FALSE),
 ('01960000-0000-7000-8000-000000000105', 'VAT5', '5%', 50000, FALSE, FALSE),
 ('01960000-0000-7000-8000-000000000106', 'VAT0', '0%', 0, FALSE, FALSE),
 ('01960000-0000-7000-8000-000000000107', 'NOVAT', 'Без НДС', 0, TRUE, FALSE);

CREATE TABLE cat_items (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid_v7(),
 code TEXT NOT NULL DEFAULT '',
 name TEXT NOT NULL,
 parent_id UUID REFERENCES cat_items(id),
 is_folder BOOLEAN NOT NULL DEFAULT FALSE,
 article TEXT NOT NULL DEFAULT '',
 manufacturer TEXT NOT NULL DEFAULT '',
 unit TEXT NOT NULL DEFAULT '',
 vat_rate_id UUID REFERENCES cat_vat_rates(id),
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 _deleted_at TIMESTAMPTZ,
 _txid BIGINT NOT NULL DEFAULT txid_current(),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE cat_items IS 'Номенклатура: запчасти, жидкости и аксессуары по артикулу производителя';
CREATE UNIQUE INDEX idx_cat_items_code ON cat_items (code)
 WHERE _deleted_at IS NULL AND code != '';
CREATE INDEX idx_cat_items_keyset ON cat_items (name,id);
CREATE INDEX idx_cat_items_name_trgm ON cat_items USING gin (name gin_trgm_ops);
CREATE INDEX idx_cat_items_code_trgm ON cat_items USING gin (code gin_trgm_ops);
CREATE INDEX idx_cat_items_article ON cat_items (article) WHERE _deleted_at IS NULL AND article != '';
CREATE TRIGGER trg_cat_items_txid BEFORE UPDATE ON cat_items FOR EACH ROW EXECUTE FUNCTION update_txid_column();
CREATE TRIGGER trg_cat_items_soft_delete BEFORE UPDATE OF deletion_mark ON cat_items FOR EACH ROW EXECUTE FUNCTION soft_delete_with_timestamp();
CREATE TRIGGER trg_cat_items_updated_at BEFORE UPDATE ON cat_items FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TABLE cat_warehouses (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid_v7(),
 code TEXT NOT NULL DEFAULT '',
 name TEXT NOT NULL,
 parent_id UUID REFERENCES cat_warehouses(id),
 is_folder BOOLEAN NOT NULL DEFAULT FALSE,
 address TEXT NOT NULL DEFAULT '',
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 _deleted_at TIMESTAMPTZ,
 _txid BIGINT NOT NULL DEFAULT txid_current(),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE cat_warehouses IS 'Склады: торговый зал, основной склад, склад брака, зона сервиса';
CREATE UNIQUE INDEX idx_cat_warehouses_code ON cat_warehouses (code)
 WHERE _deleted_at IS NULL AND code != '';
CREATE INDEX idx_cat_warehouses_keyset ON cat_warehouses (name,id);
CREATE TRIGGER trg_cat_warehouses_txid BEFORE UPDATE ON cat_warehouses FOR EACH ROW EXECUTE FUNCTION update_txid_column();
CREATE TRIGGER trg_cat_warehouses_soft_delete BEFORE UPDATE OF deletion_mark ON cat_warehouses FOR EACH ROW EXECUTE FUNCTION soft_delete_with_timestamp();
CREATE TRIGGER trg_cat_warehouses_updated_at BEFORE UPDATE ON cat_warehouses FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TABLE cat_customer_order_states (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid_v7(),
 code TEXT NOT NULL DEFAULT '',
 name TEXT NOT NULL,
 parent_id UUID REFERENCES cat_customer_order_states(id),
 is_folder BOOLEAN NOT NULL DEFAULT FALSE,
 status TEXT NOT NULL CHECK (status IN ('open', 'in_progress', 'completed', 'cancelled')),
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 _deleted_at TIMESTAMPTZ,
 _txid BIGINT NOT NULL DEFAULT txid_current(),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE cat_customer_order_states IS 'Состояния заказов покупателей: названия магазина, каждое со статусом open / in_progress / completed / cancelled';
CREATE UNIQUE INDEX idx_cat_customer_order_states_code ON cat_customer_order_states (code)
 WHERE _deleted_at IS NULL AND code != '';
CREATE INDEX idx_cat_customer_order_states_keyset ON cat_customer_order_states (name,id);
CREATE TRIGGER trg_cat_customer_order_states_txid BEFORE UPDATE ON cat_customer_order_states FOR EACH ROW EXECUTE FUNCTION update_txid_column();
CREATE TRIGGER trg_cat_customer_order_states_soft_delete BEFORE UPDATE OF deletion_mark ON cat_customer_order_states FOR EACH ROW EXECUTE FUNCTION soft_delete_with_timestamp();
CREATE TRIGGER trg_cat_customer_order_states_updated_at BEFORE UPDATE ON cat_customer_order_states FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
-- The states order_state names in Go (order_state.New, …).
INSERT INTO cat_customer_order_states (id, code, name, status) VALUES
 ('01960000-0000-7000-8000-000000000001', 'NEW', 'Новый', 'open'),
 ('01960000-0000-7000-8000-000000000002', 'PREPAY', 'Ожидает предоплаты', 'open'),
 ('01960000-0000-7000-8000-000000000003', 'WORK', 'В работе', 'in_progress'),
 ('01960000-0000-7000-8000-000000000004', 'READY', 'Готов к выдаче', 'in_progress'),
 ('01960000-0000-7000-8000-000000000005', 'DONE', 'Выполнен', 'completed'),
 ('01960000-0000-7000-8000-000000000006', 'CANCEL', 'Отменён', 'cancelled');

CREATE TABLE cat_price_types (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid_v7(),
 code TEXT NOT NULL DEFAULT '',
 name TEXT NOT NULL,
 parent_id UUID REFERENCES cat_price_types(id),
 is_folder BOOLEAN NOT NULL DEFAULT FALSE,
 currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 is_main BOOLEAN NOT NULL DEFAULT FALSE,
 without_vat BOOLEAN NOT NULL DEFAULT FALSE,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 _deleted_at TIMESTAMPTZ,
 _txid BIGINT NOT NULL DEFAULT txid_current(),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE cat_price_types IS 'Виды цен: не больше одного основного в каждой валюте';
CREATE UNIQUE INDEX idx_cat_price_types_code ON cat_price_types (code)
 WHERE _deleted_at IS NULL AND code != '';
CREATE INDEX idx_cat_price_types_keyset ON cat_price_types (name,id);
CREATE INDEX idx_cat_price_types_currency ON cat_price_types (currency_id);
CREATE UNIQUE INDEX idx_cat_price_types_main ON cat_price_types (currency_id)
 WHERE is_main AND NOT deletion_mark AND _deleted_at IS NULL;

CREATE TRIGGER trg_cat_price_types_clear_main BEFORE UPDATE OF deletion_mark ON cat_price_types
 FOR EACH ROW WHEN (NEW.deletion_mark AND NOT OLD.deletion_mark)
 EXECUTE FUNCTION trade_clear_main_on_mark();
CREATE TRIGGER trg_cat_price_types_txid BEFORE UPDATE ON cat_price_types FOR EACH ROW EXECUTE FUNCTION update_txid_column();
CREATE TRIGGER trg_cat_price_types_soft_delete BEFORE UPDATE OF deletion_mark ON cat_price_types FOR EACH ROW EXECUTE FUNCTION soft_delete_with_timestamp();
CREATE TRIGGER trg_cat_price_types_updated_at BEFORE UPDATE ON cat_price_types FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TABLE cat_contracts__trade (
 id UUID PRIMARY KEY REFERENCES cat_contracts(id) ON DELETE CASCADE,
 price_type_id UUID REFERENCES cat_price_types(id)
);
CREATE INDEX idx_cat_contracts__trade_price_type ON cat_contracts__trade (price_type_id)
 WHERE price_type_id IS NOT NULL;
-- +goose StatementEnd

-- Tenant migration derives catalog permissions from the registered entities
-- and grants them to the admin role.

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE cat_contracts__trade;
DROP TABLE cat_price_types;
DROP TABLE cat_customer_order_states;
DROP TABLE cat_warehouses;
DROP TABLE cat_items;
DROP TABLE cat_vat_rates;
DROP FUNCTION trade_clear_main_on_mark();
-- +goose StatementEnd
