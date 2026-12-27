-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));

CREATE TABLE cat_vehicle_equipment (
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
COMMENT ON TABLE cat_vehicle_equipment IS 'Что проверяют в автомобиле при приёмке';
CREATE UNIQUE INDEX idx_cat_vehicle_equipment_code ON cat_vehicle_equipment(code) WHERE NOT deletion_mark;
CREATE INDEX idx_cat_vehicle_equipment_keyset ON cat_vehicle_equipment(name,id);
CREATE TRIGGER trg_cat_vehicle_equipment_updated_at BEFORE UPDATE ON cat_vehicle_equipment FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
INSERT INTO cat_vehicle_equipment(code,name) VALUES
 ('01','Свидетельство о регистрации'),
 ('02','Ключи'),
 ('03','Сигнализация (брелок)'),
 ('04','Запасное колесо'),
 ('05','Домкрат'),
 ('06','Баллонный ключ'),
 ('07','Аптечка'),
 ('08','Огнетушитель'),
 ('09','Знак аварийной остановки'),
 ('10','Мультимедиа'),
 ('11','Коврики'),
 ('12','Колпаки колёс');

CREATE TABLE doc_vehicle_inspections (
 id UUID PRIMARY KEY,
 number TEXT NOT NULL DEFAULT '',
 date TIMESTAMPTZ NOT NULL,
 posted BOOLEAN NOT NULL DEFAULT FALSE,
 posted_version INT NOT NULL DEFAULT 0,
 description TEXT NOT NULL DEFAULT '',
 basis_type TEXT CHECK (basis_type IN ('RepairRequest','WorkOrder')),
 basis_id UUID,
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 vehicle_id UUID REFERENCES cat_vehicles(id),
 customer_id UUID REFERENCES cat_counterparties(id),
 client_name TEXT NOT NULL DEFAULT '',
 advisor_id UUID REFERENCES cat_employees(id),
 mileage INT NOT NULL DEFAULT 0 CHECK (mileage >= 0),
 fuel_level TEXT NOT NULL DEFAULT '' CHECK (fuel_level IN ('','reserve','quarter','half','three_quarters','full')),
 revision INT NOT NULL DEFAULT 0 CHECK (revision >= 0),
 created_by UUID,
 updated_by UUID,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 CHECK ((basis_type IS NULL) = (basis_id IS NULL)),
 CHECK (NOT posted OR vehicle_id IS NOT NULL AND advisor_id IS NOT NULL AND client_name <> '' AND fuel_level <> '')
);
COMMENT ON TABLE doc_vehicle_inspections IS 'Акты осмотра автомобилей';
CREATE UNIQUE INDEX idx_doc_vehicle_inspections_number ON doc_vehicle_inspections(number) WHERE NOT deletion_mark AND number<>'';
CREATE INDEX idx_doc_vehicle_inspections_keyset ON doc_vehicle_inspections(date,id);
CREATE INDEX idx_doc_vehicle_inspections_organization ON doc_vehicle_inspections(organization_id);
CREATE INDEX idx_doc_vehicle_inspections_vehicle ON doc_vehicle_inspections(vehicle_id,date) WHERE vehicle_id IS NOT NULL;
CREATE INDEX idx_doc_vehicle_inspections_basis ON doc_vehicle_inspections(basis_id,basis_type) WHERE basis_id IS NOT NULL;
CREATE TRIGGER trg_doc_vehicle_inspections_updated_at BEFORE UPDATE ON doc_vehicle_inspections FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TABLE doc_vehicle_inspections__equipment (
 line_id UUID PRIMARY KEY,
 document_id UUID NOT NULL REFERENCES doc_vehicle_inspections(id) ON DELETE CASCADE,
 line_no INT NOT NULL,
 equipment_id UUID NOT NULL REFERENCES cat_vehicle_equipment(id),
 presence TEXT NOT NULL CHECK (presence IN ('present','absent','broken')),
 comment TEXT NOT NULL DEFAULT '',
 UNIQUE (document_id, equipment_id)
);
CREATE INDEX idx_doc_vehicle_inspections__equipment_document ON doc_vehicle_inspections__equipment(document_id,line_no);

CREATE TABLE doc_vehicle_inspections__damages (
 line_id UUID PRIMARY KEY,
 document_id UUID NOT NULL REFERENCES doc_vehicle_inspections(id) ON DELETE CASCADE,
 line_no INT NOT NULL,
 zone TEXT NOT NULL CHECK (zone <> ''),
 kind TEXT NOT NULL CHECK (kind IN ('scratch','dent','chip','crack','paint','rust','missing','other')),
 description TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_doc_vehicle_inspections__damages_document ON doc_vehicle_inspections__damages(document_id,line_no);

CREATE TABLE doc_vehicle_inspections__findings (
 line_id UUID PRIMARY KEY,
 document_id UUID NOT NULL REFERENCES doc_vehicle_inspections(id) ON DELETE CASCADE,
 line_no INT NOT NULL,
 reason_id UUID REFERENCES cat_repair_reasons(id),
 description TEXT NOT NULL DEFAULT '',
 CHECK (reason_id IS NOT NULL OR description <> '')
);
CREATE INDEX idx_doc_vehicle_inspections__findings_document ON doc_vehicle_inspections__findings(document_id,line_no);

-- What was signed. The act keeps every revision: its document cannot be
-- deleted, and the files listed here cannot be removed from it.
CREATE TABLE automotive_inspection_revisions (
 inspection_id UUID NOT NULL REFERENCES doc_vehicle_inspections(id),
 revision INT NOT NULL CHECK (revision > 0),
 signed_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 signed_by UUID NOT NULL,
 digest TEXT NOT NULL CHECK (length(digest) = 64),
 content JSONB NOT NULL,
 files UUID[] NOT NULL,
 PRIMARY KEY (inspection_id, revision)
);
COMMENT ON TABLE automotive_inspection_revisions IS 'Подписанные редакции актов осмотра';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE automotive_inspection_revisions;
DROP TABLE doc_vehicle_inspections__findings;
DROP TABLE doc_vehicle_inspections__damages;
DROP TABLE doc_vehicle_inspections__equipment;
DROP TABLE doc_vehicle_inspections;
DROP TABLE cat_vehicle_equipment;
-- +goose StatementEnd
