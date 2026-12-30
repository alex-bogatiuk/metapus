-- «Автобизнес» fields of the base's customer orders (Заказ покупателя): the
-- VIN and the mileage of the car the parts are for, in the add-on's own table
-- one to one with doc_customer_orders (registry.Extend). The base's table is
-- not altered: an order's row here goes with it (ON DELETE CASCADE). An order
-- without a row, stored before the add-on, reads as an order without a car.

-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));

CREATE TABLE cat_vehicle_makes (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid_v7(),
 code TEXT NOT NULL DEFAULT '',
 name TEXT NOT NULL,
 parent_id UUID,
 is_folder BOOLEAN NOT NULL DEFAULT FALSE,
 country TEXT NOT NULL DEFAULT '',
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE cat_vehicle_makes IS 'Марки автомобилей';
CREATE UNIQUE INDEX idx_cat_vehicle_makes_code ON cat_vehicle_makes (code) WHERE NOT deletion_mark;
CREATE INDEX idx_cat_vehicle_makes_keyset ON cat_vehicle_makes (name, id);
CREATE TRIGGER trg_cat_vehicle_makes_updated_at BEFORE UPDATE ON cat_vehicle_makes FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TABLE cat_vehicle_models (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid_v7(),
 code TEXT NOT NULL DEFAULT '',
 name TEXT NOT NULL,
 parent_id UUID,
 is_folder BOOLEAN NOT NULL DEFAULT FALSE,
 owner_id UUID NOT NULL REFERENCES cat_vehicle_makes(id),
 UNIQUE (id, owner_id),
 generation TEXT NOT NULL DEFAULT '',
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE cat_vehicle_models IS 'Модели автомобилей';
CREATE UNIQUE INDEX idx_cat_vehicle_models_code ON cat_vehicle_models (owner_id, code) WHERE NOT deletion_mark;
CREATE INDEX idx_cat_vehicle_models_keyset ON cat_vehicle_models (name, id);
CREATE TRIGGER trg_cat_vehicle_models_updated_at BEFORE UPDATE ON cat_vehicle_models FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
CREATE INDEX idx_cat_vehicle_models_owner ON cat_vehicle_models (owner_id);

CREATE TABLE cat_vehicle_trims (
 work_class_id UUID REFERENCES cat_work_classes(id),
 id UUID PRIMARY KEY DEFAULT gen_random_uuid_v7(),
 code TEXT NOT NULL DEFAULT '',
 name TEXT NOT NULL,
 parent_id UUID,
 is_folder BOOLEAN NOT NULL DEFAULT FALSE,
 owner_id UUID NOT NULL REFERENCES cat_vehicle_models(id),
 UNIQUE (id, owner_id),
 engine TEXT NOT NULL DEFAULT '',
 power INTEGER NOT NULL DEFAULT 0 CHECK (power >= 0),
 transmission TEXT NOT NULL DEFAULT '',
 drive TEXT NOT NULL DEFAULT '',
 year_from INTEGER NOT NULL DEFAULT 0 CHECK (year_from BETWEEN 0 AND 9999),
 year_to INTEGER NOT NULL DEFAULT 0 CHECK (year_to = 0 OR year_to BETWEEN year_from AND 9999),
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE cat_vehicle_trims IS 'Комплектации автомобилей';
CREATE UNIQUE INDEX idx_cat_vehicle_trims_code ON cat_vehicle_trims (owner_id, code) WHERE NOT deletion_mark;
CREATE INDEX idx_cat_vehicle_trims_keyset ON cat_vehicle_trims (name, id);
CREATE TRIGGER trg_cat_vehicle_trims_updated_at BEFORE UPDATE ON cat_vehicle_trims FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
CREATE INDEX idx_cat_vehicle_trims_owner ON cat_vehicle_trims (owner_id);

CREATE TABLE cat_vehicles (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid_v7(),
 code TEXT NOT NULL DEFAULT '',
 name TEXT NOT NULL,
 parent_id UUID,
 is_folder BOOLEAN NOT NULL DEFAULT FALSE,
 vin TEXT NOT NULL DEFAULT '' CHECK (vin = '' OR vin ~ '^[A-HJ-NPR-Z0-9]{17}$'),
 plate TEXT NOT NULL DEFAULT '',
 proprietor_id UUID REFERENCES cat_counterparties(id),
 mileage INTEGER NOT NULL DEFAULT 0 CHECK (mileage >= 0),
 make_id UUID REFERENCES cat_vehicle_makes(id),
 model_id UUID REFERENCES cat_vehicle_models(id),
 trim_id UUID REFERENCES cat_vehicle_trims(id),
 year INTEGER NOT NULL DEFAULT 0 CHECK (year BETWEEN 0 AND 9999),
 color TEXT NOT NULL DEFAULT '',
 body_number TEXT NOT NULL DEFAULT '',
 chassis_number TEXT NOT NULL DEFAULT '',
 engine_number TEXT NOT NULL DEFAULT '',
 warranty_until DATE,
 next_service_date DATE,
 next_service_mileage INTEGER NOT NULL DEFAULT 0 CHECK (next_service_mileage >= 0),
 next_service_note TEXT NOT NULL DEFAULT '',
 CHECK (model_id IS NULL OR make_id IS NOT NULL),
 CHECK (trim_id IS NULL OR model_id IS NOT NULL),
 FOREIGN KEY (model_id, make_id) REFERENCES cat_vehicle_models(id, owner_id),
 FOREIGN KEY (trim_id, model_id) REFERENCES cat_vehicle_trims(id, owner_id),
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE cat_vehicles IS 'Автомобили';
CREATE UNIQUE INDEX idx_cat_vehicles_code ON cat_vehicles (code) WHERE NOT deletion_mark;
CREATE INDEX idx_cat_vehicles_keyset ON cat_vehicles (name, id);
CREATE TRIGGER trg_cat_vehicles_updated_at BEFORE UPDATE ON cat_vehicles FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE UNIQUE INDEX ux_cat_vehicles_vin ON cat_vehicles (vin) WHERE vin != '' AND NOT deletion_mark;
CREATE INDEX idx_cat_vehicles_proprietor ON cat_vehicles (proprietor_id) WHERE proprietor_id IS NOT NULL;
CREATE INDEX idx_cat_vehicles_make ON cat_vehicles (make_id) WHERE make_id IS NOT NULL;
CREATE INDEX idx_cat_vehicles_model ON cat_vehicles (model_id) WHERE model_id IS NOT NULL;
CREATE INDEX idx_cat_vehicles_trim ON cat_vehicles (trim_id) WHERE trim_id IS NOT NULL;

CREATE TABLE doc_customer_orders__automotive (
 vehicle_id UUID REFERENCES cat_vehicles(id),
 id UUID PRIMARY KEY REFERENCES doc_customer_orders(id) ON DELETE CASCADE,
 vin TEXT NOT NULL DEFAULT '',
 mileage INTEGER NOT NULL DEFAULT 0 CHECK (mileage >= 0)
);
COMMENT ON TABLE doc_customer_orders__automotive IS 'Реквизиты «Автобизнеса» к заказу покупателя: автомобиль, для которого заказаны запчасти';
COMMENT ON COLUMN doc_customer_orders__automotive.vin IS 'VIN автомобиля в верхнем регистре без пробелов и «-»; пустой у заказа без автомобиля';
COMMENT ON COLUMN doc_customer_orders__automotive.mileage IS 'Пробег автомобиля при заказе, км';
CREATE INDEX idx_doc_customer_orders__automotive_vehicle ON doc_customer_orders__automotive (vehicle_id) WHERE vehicle_id IS NOT NULL;
-- The order list search matches a prefix of the VIN.
CREATE INDEX idx_doc_customer_orders__automotive_vin ON doc_customer_orders__automotive (vin text_pattern_ops)
 WHERE vin != '';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE doc_customer_orders__automotive;
DROP TABLE cat_vehicles;
DROP TABLE cat_vehicle_trims;
DROP TABLE cat_vehicle_models;
DROP TABLE cat_vehicle_makes;
-- +goose StatementEnd
