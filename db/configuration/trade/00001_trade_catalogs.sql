-- Trade catalogs: VAT rates (Ставки НДС), items (Номенклатура), warehouses
-- (Склады), price types (Виды цен) and customer order states (Состояния заказов покупателей) with the states
-- every store starts with. An item has packages (Упаковки) and barcodes
-- (Штрихкоды) of its own and may be in a group of analogs (Группы аналогов)
-- and a price group (Ценовые группы).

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
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 CHECK (NOT exempt OR percent = 0)
);
COMMENT ON TABLE cat_vat_rates IS 'Ставки НДС: процент в 1/10000, «Без НДС» отличается от 0%';
CREATE UNIQUE INDEX idx_cat_vat_rates_code ON cat_vat_rates (code)
 WHERE NOT deletion_mark AND code != '';
CREATE INDEX idx_cat_vat_rates_keyset ON cat_vat_rates (name,id);
CREATE UNIQUE INDEX idx_cat_vat_rates_main ON cat_vat_rates (is_main)
 WHERE is_main AND NOT deletion_mark;
CREATE FUNCTION trade_clear_main_on_mark() RETURNS trigger AS $$
BEGIN
 NEW.is_main := FALSE;
 RETURN NEW;
END;
$$ LANGUAGE plpgsql;
CREATE TRIGGER trg_cat_vat_rates_clear_main BEFORE UPDATE OF deletion_mark ON cat_vat_rates
 FOR EACH ROW WHEN (NEW.deletion_mark AND NOT OLD.deletion_mark)
 EXECUTE FUNCTION trade_clear_main_on_mark();
CREATE TRIGGER trg_cat_vat_rates_updated_at BEFORE UPDATE ON cat_vat_rates FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
INSERT INTO cat_vat_rates (id, code, name, percent, exempt, is_main) VALUES
 ('01960000-0000-7000-8000-000000000101', 'VAT22', '22%', 220000, FALSE, TRUE),
 ('01960000-0000-7000-8000-000000000102', 'VAT20', '20%', 200000, FALSE, FALSE),
 ('01960000-0000-7000-8000-000000000103', 'VAT10', '10%', 100000, FALSE, FALSE),
 ('01960000-0000-7000-8000-000000000104', 'VAT7', '7%', 70000, FALSE, FALSE),
 ('01960000-0000-7000-8000-000000000105', 'VAT5', '5%', 50000, FALSE, FALSE),
 ('01960000-0000-7000-8000-000000000106', 'VAT0', '0%', 0, FALSE, FALSE),
 ('01960000-0000-7000-8000-000000000107', 'NOVAT', 'Без НДС', 0, TRUE, FALSE);

CREATE TABLE cat_price_groups (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid_v7(),
 code TEXT NOT NULL DEFAULT '',
 name TEXT NOT NULL,
 parent_id UUID REFERENCES cat_price_groups(id),
 is_folder BOOLEAN NOT NULL DEFAULT FALSE,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE cat_price_groups IS 'Ценовые группы: по ним отбирают номенклатуру и назначают наценки';
CREATE UNIQUE INDEX idx_cat_price_groups_code ON cat_price_groups (code)
 WHERE NOT deletion_mark AND code != '';
CREATE INDEX idx_cat_price_groups_keyset ON cat_price_groups (name,id);
CREATE TRIGGER trg_cat_price_groups_updated_at BEFORE UPDATE ON cat_price_groups FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TABLE cat_analog_groups (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid_v7(),
 code TEXT NOT NULL DEFAULT '',
 name TEXT NOT NULL,
 parent_id UUID REFERENCES cat_analog_groups(id),
 is_folder BOOLEAN NOT NULL DEFAULT FALSE,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE cat_analog_groups IS 'Группы аналогов: позиции одной группы заменяют друг друга';
CREATE UNIQUE INDEX idx_cat_analog_groups_code ON cat_analog_groups (code)
 WHERE NOT deletion_mark AND code != '';
CREATE INDEX idx_cat_analog_groups_keyset ON cat_analog_groups (name,id);
CREATE TRIGGER trg_cat_analog_groups_updated_at BEFORE UPDATE ON cat_analog_groups FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TABLE cat_items (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid_v7(),
 code TEXT NOT NULL DEFAULT '',
 name TEXT NOT NULL,
 parent_id UUID REFERENCES cat_items(id),
 is_folder BOOLEAN NOT NULL DEFAULT FALSE,
 kind TEXT NOT NULL DEFAULT 'goods' CHECK (kind IN ('goods', 'service', 'work')),
 time_norm BIGINT NOT NULL DEFAULT 0 CHECK (time_norm >= 0),
 hourly BOOLEAN NOT NULL DEFAULT FALSE,
 CHECK (kind = 'work' OR time_norm = 0),
 CHECK (NOT hourly OR time_norm > 0),
 unmarked_retail BOOLEAN NOT NULL DEFAULT FALSE,
 marking_group TEXT NOT NULL DEFAULT '' CHECK (marking_group IN ('','oil','tire')),
 gtin TEXT NOT NULL DEFAULT '',
 marking_capacity BIGINT NOT NULL DEFAULT 0,
 CHECK ((marking_group='' AND gtin='' AND marking_capacity=0) OR
 (marking_group<>'' AND kind='goods' AND NOT unmarked_retail AND gtin ~ '^[0-9]{14}$' AND marking_capacity>0)),
 use_characteristics BOOLEAN NOT NULL DEFAULT FALSE,
 use_series BOOLEAN NOT NULL DEFAULT FALSE,
 serial_numbers BOOLEAN NOT NULL DEFAULT FALSE,
 CHECK (kind = 'goods' OR (NOT use_characteristics AND NOT use_series AND NOT serial_numbers)),
 CHECK (NOT serial_numbers OR use_series),
 article TEXT NOT NULL DEFAULT '',
 manufacturer TEXT NOT NULL DEFAULT '',
 unit TEXT NOT NULL DEFAULT '',
 okei_code TEXT NOT NULL DEFAULT '',
 vat_rate_id UUID REFERENCES cat_vat_rates(id),
 price_group_id UUID REFERENCES cat_price_groups(id),
 analog_group_id UUID REFERENCES cat_analog_groups(id),
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX idx_cat_items_gtin ON cat_items(gtin) WHERE gtin<>'';
COMMENT ON TABLE cat_items IS 'Номенклатура: товары, услуги и работы. Норма времени в 1/10000 часа';
CREATE UNIQUE INDEX idx_cat_items_code ON cat_items (code)
 WHERE NOT deletion_mark AND code != '';
CREATE INDEX idx_cat_items_keyset ON cat_items (name,id);
CREATE INDEX idx_cat_items_name_trgm ON cat_items USING gin (name gin_trgm_ops);
CREATE INDEX idx_cat_items_code_trgm ON cat_items USING gin (code gin_trgm_ops);
CREATE INDEX idx_cat_items_article ON cat_items (article) WHERE NOT deletion_mark AND article != '';
CREATE INDEX idx_cat_items_analog_group ON cat_items (analog_group_id) WHERE analog_group_id IS NOT NULL;
CREATE INDEX idx_cat_items_price_group ON cat_items (price_group_id) WHERE price_group_id IS NOT NULL;
CREATE TRIGGER trg_cat_items_updated_at BEFORE UPDATE ON cat_items FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

-- The packages an item is bought in: ratio is how many of the item's units one
-- holds, in 1/10000. A document keeps the ratio its line was entered with, so
-- a new one changes no old document.
CREATE TABLE cat_item_packages (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid_v7(),
 owner_id UUID NOT NULL REFERENCES cat_items(id),
 code TEXT NOT NULL DEFAULT '',
 name TEXT NOT NULL,
 parent_id UUID REFERENCES cat_item_packages(id),
 is_folder BOOLEAN NOT NULL DEFAULT FALSE,
 ratio BIGINT NOT NULL CHECK (ratio > 0),
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE cat_item_packages IS 'Упаковки номенклатуры: сколько единиц учёта в одной упаковке, в 1/10000';
CREATE UNIQUE INDEX idx_cat_item_packages_owner_code ON cat_item_packages (owner_id, code)
 WHERE NOT deletion_mark AND code != '';
CREATE INDEX idx_cat_item_packages_owner ON cat_item_packages (owner_id);
CREATE INDEX idx_cat_item_packages_keyset ON cat_item_packages (name,id);
CREATE TRIGGER trg_cat_item_packages_updated_at BEFORE UPDATE ON cat_item_packages FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

-- Item characteristics (Характеристики номенклатуры): variants of a goods item
-- such as tire size, color or execution. Owned by cat_items.
CREATE TABLE cat_item_characteristics (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid_v7(),
 owner_id UUID NOT NULL REFERENCES cat_items(id),
 code TEXT NOT NULL DEFAULT '',
 name TEXT NOT NULL,
 parent_id UUID REFERENCES cat_item_characteristics(id),
 is_folder BOOLEAN NOT NULL DEFAULT FALSE,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE cat_item_characteristics IS 'Характеристики номенклатуры: исполнения, типоразмеры, цвета и другие варианты товара';
CREATE UNIQUE INDEX idx_cat_item_characteristics_owner_code ON cat_item_characteristics (owner_id, code)
 WHERE NOT deletion_mark AND code != '';
CREATE UNIQUE INDEX idx_cat_item_characteristics_owner_name ON cat_item_characteristics (owner_id, lower(btrim(name)))
 WHERE NOT deletion_mark;
CREATE INDEX idx_cat_item_characteristics_owner ON cat_item_characteristics (owner_id);
CREATE INDEX idx_cat_item_characteristics_keyset ON cat_item_characteristics (name,id);
CREATE TRIGGER trg_cat_item_characteristics_updated_at BEFORE UPDATE ON cat_item_characteristics FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

-- Item series / batches (Серии и партии номенклатуры): specific batches, lots
-- or individual serial numbers of a goods item (and optionally its
-- characteristic). origin_document records the first posted receipt or surplus.
CREATE TABLE cat_item_series (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid_v7(),
 owner_id UUID NOT NULL REFERENCES cat_items(id),
 characteristic_id UUID REFERENCES cat_item_characteristics(id),
 code TEXT NOT NULL DEFAULT '',
 name TEXT NOT NULL,
 batch_number TEXT NOT NULL DEFAULT '',
 parent_id UUID REFERENCES cat_item_series(id),
 is_folder BOOLEAN NOT NULL DEFAULT FALSE,
 production_date DATE,
 expiry_date DATE,
 CHECK (expiry_date IS NULL OR production_date IS NULL OR expiry_date >= production_date),
 origin_document_type TEXT,
 origin_document_id UUID,
 CHECK ((origin_document_type IS NULL) = (origin_document_id IS NULL)),
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE cat_item_series IS 'Серии, партии и индивидуальные серийные номера номенклатуры';
CREATE UNIQUE INDEX idx_cat_item_series_owner_code ON cat_item_series (owner_id, code)
 WHERE NOT deletion_mark AND code != '';
CREATE INDEX idx_cat_item_series_owner_batch ON cat_item_series (owner_id, lower(btrim(batch_number)))
 WHERE NOT deletion_mark AND batch_number != '';
CREATE UNIQUE INDEX idx_cat_item_series_owner_char_name ON cat_item_series (
 owner_id,
 COALESCE(characteristic_id, '00000000-0000-0000-0000-000000000000'::uuid),
 lower(btrim(name))
) WHERE NOT deletion_mark;
CREATE INDEX idx_cat_item_series_owner ON cat_item_series (owner_id);
CREATE INDEX idx_cat_item_series_characteristic ON cat_item_series (characteristic_id) WHERE characteristic_id IS NOT NULL;
CREATE INDEX idx_cat_item_series_origin ON cat_item_series (origin_document_type, origin_document_id) WHERE origin_document_id IS NOT NULL;
CREATE INDEX idx_cat_item_series_expiry ON cat_item_series (expiry_date) WHERE expiry_date IS NOT NULL AND NOT deletion_mark;
CREATE INDEX idx_cat_item_series_keyset ON cat_item_series (name,id);
CREATE TRIGGER trg_cat_item_series_updated_at BEFORE UPDATE ON cat_item_series FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

-- The barcodes of an item or of one of its packages. The name is the code as it
-- was entered, scan_key the form codes are compared in (item_barcode.Key). One
-- code may be on two items: suppliers repeat them, and a scan offers a choice.
CREATE TABLE cat_item_barcodes (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid_v7(),
 owner_id UUID NOT NULL REFERENCES cat_items(id),
 code TEXT NOT NULL DEFAULT '',
 name TEXT NOT NULL,
 parent_id UUID REFERENCES cat_item_barcodes(id),
 is_folder BOOLEAN NOT NULL DEFAULT FALSE,
 characteristic_id UUID REFERENCES cat_item_characteristics(id),
 package_id UUID REFERENCES cat_item_packages(id),
 scan_key TEXT NOT NULL CHECK (scan_key != ''),
 format TEXT NOT NULL CHECK (format IN ('ean13', 'ean8', 'upca', 'gtin14', 'other', 'wrong_check')),
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE cat_item_barcodes IS 'Штрихкоды номенклатуры, её характеристик и упаковок';
CREATE UNIQUE INDEX idx_cat_item_barcodes_owner_code ON cat_item_barcodes (owner_id, code)
 WHERE NOT deletion_mark AND code != '';
CREATE UNIQUE INDEX idx_cat_item_barcodes_owner_key ON cat_item_barcodes (
 owner_id,
 COALESCE(characteristic_id, '00000000-0000-0000-0000-000000000000'::uuid),
 scan_key
) WHERE NOT deletion_mark;
CREATE INDEX idx_cat_item_barcodes_scan_key ON cat_item_barcodes (scan_key) WHERE NOT deletion_mark;
CREATE INDEX idx_cat_item_barcodes_owner ON cat_item_barcodes (owner_id);
CREATE INDEX idx_cat_item_barcodes_characteristic ON cat_item_barcodes (characteristic_id) WHERE characteristic_id IS NOT NULL;
CREATE INDEX idx_cat_item_barcodes_package ON cat_item_barcodes (package_id) WHERE package_id IS NOT NULL;
CREATE INDEX idx_cat_item_barcodes_keyset ON cat_item_barcodes (name,id);
CREATE TRIGGER trg_cat_item_barcodes_updated_at BEFORE UPDATE ON cat_item_barcodes FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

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
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE cat_warehouses IS 'Склады: торговый зал, основной склад, склад брака, зона сервиса';
CREATE UNIQUE INDEX idx_cat_warehouses_code ON cat_warehouses (code)
 WHERE NOT deletion_mark AND code != '';
CREATE INDEX idx_cat_warehouses_keyset ON cat_warehouses (name,id);
CREATE TRIGGER trg_cat_warehouses_updated_at BEFORE UPDATE ON cat_warehouses FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

-- The bins of the option «Складские ячейки», each of one warehouse. The lines of
-- the goods receipts and issues name them.
CREATE TABLE cat_storage_bins (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid_v7(),
 owner_id UUID NOT NULL REFERENCES cat_warehouses(id),
 code TEXT NOT NULL DEFAULT '',
 name TEXT NOT NULL,
 parent_id UUID REFERENCES cat_storage_bins(id),
 is_folder BOOLEAN NOT NULL DEFAULT FALSE,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE cat_storage_bins IS 'Складские ячейки: места хранения внутри склада — стеллаж, полка, короб';
CREATE UNIQUE INDEX idx_cat_storage_bins_owner_code ON cat_storage_bins (owner_id, code)
 WHERE NOT deletion_mark AND code != '';
CREATE INDEX idx_cat_storage_bins_owner ON cat_storage_bins (owner_id);
CREATE INDEX idx_cat_storage_bins_keyset ON cat_storage_bins (name,id);
CREATE TRIGGER trg_cat_storage_bins_updated_at BEFORE UPDATE ON cat_storage_bins FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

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
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE cat_customer_order_states IS 'Состояния заказов покупателей: названия магазина, каждое со статусом open / in_progress / completed / cancelled';
CREATE UNIQUE INDEX idx_cat_customer_order_states_code ON cat_customer_order_states (code)
 WHERE NOT deletion_mark AND code != '';
CREATE INDEX idx_cat_customer_order_states_keyset ON cat_customer_order_states (name,id);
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
 base_price_type_id UUID REFERENCES cat_price_types(id),
 markup BIGINT NOT NULL DEFAULT 0 CHECK (markup > -1000000),
 rounding_step BIGINT NOT NULL DEFAULT 0 CHECK (rounding_step >= 0),
 CHECK (base_price_type_id IS DISTINCT FROM id),
 CHECK (base_price_type_id IS NOT NULL OR (markup = 0 AND rounding_step = 0)),
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE cat_price_types IS 'Виды цен: не больше одного основного в каждой валюте';
CREATE UNIQUE INDEX idx_cat_price_types_code ON cat_price_types (code)
 WHERE NOT deletion_mark AND code != '';
CREATE INDEX idx_cat_price_types_keyset ON cat_price_types (name,id);
CREATE INDEX idx_cat_price_types_currency ON cat_price_types (currency_id);
CREATE UNIQUE INDEX idx_cat_price_types_main ON cat_price_types (currency_id)
 WHERE is_main AND NOT deletion_mark;

CREATE TRIGGER trg_cat_price_types_clear_main BEFORE UPDATE OF deletion_mark ON cat_price_types
 FOR EACH ROW WHEN (NEW.deletion_mark AND NOT OLD.deletion_mark)
 EXECUTE FUNCTION trade_clear_main_on_mark();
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
DROP TABLE cat_storage_bins;
DROP TABLE cat_warehouses;
DROP TABLE cat_item_barcodes;
DROP TABLE cat_item_series;
DROP TABLE cat_item_characteristics;
DROP TABLE cat_item_packages;
DROP TABLE cat_items;
DROP TABLE cat_analog_groups;
DROP TABLE cat_price_groups;
DROP TABLE cat_vat_rates;
DROP FUNCTION trade_clear_main_on_mark();
-- +goose StatementEnd
