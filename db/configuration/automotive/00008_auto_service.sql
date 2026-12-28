-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));

CREATE TABLE cat_departments (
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
COMMENT ON TABLE cat_departments IS 'Подразделения';
CREATE UNIQUE INDEX idx_cat_departments_code ON cat_departments (code) WHERE NOT deletion_mark;
CREATE INDEX idx_cat_departments_keyset ON cat_departments (name, id);
CREATE TRIGGER trg_cat_departments_updated_at BEFORE UPDATE ON cat_departments FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TABLE cat_workshops (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid_v7(),
 code TEXT NOT NULL DEFAULT '',
 name TEXT NOT NULL,
 parent_id UUID,
 is_folder BOOLEAN NOT NULL DEFAULT FALSE,
 owner_id UUID NOT NULL REFERENCES cat_departments(id),
 UNIQUE(id, owner_id),
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE cat_workshops IS 'Цеха';
CREATE UNIQUE INDEX idx_cat_workshops_code ON cat_workshops (owner_id, code) WHERE NOT deletion_mark;
CREATE INDEX idx_cat_workshops_keyset ON cat_workshops (name, id);
CREATE TRIGGER trg_cat_workshops_updated_at BEFORE UPDATE ON cat_workshops FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TABLE cat_service_bays (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid_v7(),
 code TEXT NOT NULL DEFAULT '',
 name TEXT NOT NULL,
 parent_id UUID,
 is_folder BOOLEAN NOT NULL DEFAULT FALSE,
 owner_id UUID NOT NULL REFERENCES cat_workshops(id),
 UNIQUE(id, owner_id),
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE cat_service_bays IS 'Посты';
CREATE UNIQUE INDEX idx_cat_service_bays_code ON cat_service_bays (owner_id, code) WHERE NOT deletion_mark;
CREATE INDEX idx_cat_service_bays_keyset ON cat_service_bays (name, id);
CREATE TRIGGER trg_cat_service_bays_updated_at BEFORE UPDATE ON cat_service_bays FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TABLE cat_repair_kinds (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid_v7(),
 code TEXT NOT NULL DEFAULT '',
 name TEXT NOT NULL,
 parent_id UUID,
 is_folder BOOLEAN NOT NULL DEFAULT FALSE,
 walk_in_customer_id UUID REFERENCES cat_counterparties(id),
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE cat_repair_kinds IS 'Виды ремонта';
CREATE UNIQUE INDEX idx_cat_repair_kinds_code ON cat_repair_kinds (code) WHERE NOT deletion_mark;
CREATE INDEX idx_cat_repair_kinds_keyset ON cat_repair_kinds (name, id);
CREATE TRIGGER trg_cat_repair_kinds_updated_at BEFORE UPDATE ON cat_repair_kinds FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

INSERT INTO cat_repair_kinds(id,code,name) VALUES
 ('01960000-0000-7000-8000-000000000201','RK-1','Экспресс-обслуживание'),
 ('01960000-0000-7000-8000-000000000202','RK-2','Коммерческий ремонт'),
 ('01960000-0000-7000-8000-000000000203','RK-3','Техническое обслуживание'),
 ('01960000-0000-7000-8000-000000000204','RK-4','Гарантийный ремонт'),
 ('01960000-0000-7000-8000-000000000205','RK-5','Страховой ремонт'),
 ('01960000-0000-7000-8000-000000000206','RK-6','Внутренний ремонт');

CREATE TABLE doc_work_orders__automotive (
 id UUID PRIMARY KEY REFERENCES doc_work_orders(id) ON DELETE CASCADE,
 repair_request_type TEXT,
 repair_request_id UUID,
 promised_at TIMESTAMPTZ,
 CHECK ((repair_request_type IS NULL) = (repair_request_id IS NULL)),
 CHECK (repair_request_type='RepairRequest'),
 vehicle_id UUID REFERENCES cat_vehicles(id),
 mileage INTEGER NOT NULL DEFAULT 0 CHECK (mileage >= 0),
 repair_kind_id UUID REFERENCES cat_repair_kinds(id),
 advisor_id UUID REFERENCES cat_employees(id),
 department_id UUID REFERENCES cat_departments(id),
 workshop_id UUID REFERENCES cat_workshops(id),
 service_bay_id UUID REFERENCES cat_service_bays(id),
 CHECK (workshop_id IS NULL OR department_id IS NOT NULL),
 CHECK (service_bay_id IS NULL OR workshop_id IS NOT NULL),
 FOREIGN KEY (workshop_id,department_id) REFERENCES cat_workshops(id,owner_id),
 FOREIGN KEY (service_bay_id,workshop_id) REFERENCES cat_service_bays(id,owner_id)
);
CREATE TABLE doc_work_orders__automotive__recommendations (
 line_id UUID PRIMARY KEY,
 document_id UUID NOT NULL REFERENCES doc_work_orders(id) ON DELETE CASCADE,
 line_no INT NOT NULL,
 item_id UUID REFERENCES cat_items(id),
 description TEXT NOT NULL DEFAULT '',
 quantity BIGINT NOT NULL DEFAULT 0 CHECK (quantity >= 0),
 urgent BOOLEAN NOT NULL DEFAULT FALSE,
 CHECK (item_id IS NOT NULL OR description <> '')
);
COMMENT ON TABLE doc_work_orders__automotive__recommendations IS 'Рекомендации клиенту в заказ-наряде';
CREATE INDEX idx_doc_work_orders__automotive__recommendations_document ON doc_work_orders__automotive__recommendations (document_id, line_no);
CREATE INDEX idx_doc_work_orders__automotive__recommendations_item ON doc_work_orders__automotive__recommendations (item_id) WHERE item_id IS NOT NULL;
CREATE TABLE automotive_vehicle_handovers (
 work_order_id UUID PRIMARY KEY REFERENCES doc_work_orders(id),
 order_version INTEGER NOT NULL,
 handed_over_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 handed_over_by UUID NOT NULL
);
COMMENT ON TABLE automotive_vehicle_handovers IS 'Выдача автомобиля по закрытому заказ-наряду';
COMMENT ON TABLE doc_work_orders__automotive IS 'Приёмка автомобиля по заказ-наряду';
CREATE INDEX idx_work_orders_automotive_vehicle ON doc_work_orders__automotive (vehicle_id, id) WHERE vehicle_id IS NOT NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE automotive_vehicle_handovers;
DROP TABLE doc_work_orders__automotive__recommendations;
DROP TABLE doc_work_orders__automotive;
DROP TABLE cat_service_bays;
DROP TABLE cat_workshops;
DROP TABLE cat_departments;
DROP TABLE cat_repair_kinds;
-- +goose StatementEnd
