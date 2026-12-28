-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));

CREATE TABLE cat_repair_reasons (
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
COMMENT ON TABLE cat_repair_reasons IS 'Типовые причины обращения в автосервис';
CREATE UNIQUE INDEX idx_cat_repair_reasons_code ON cat_repair_reasons(code) WHERE NOT deletion_mark;
CREATE INDEX idx_cat_repair_reasons_keyset ON cat_repair_reasons(name,id);
CREATE TRIGGER trg_cat_repair_reasons_updated_at BEFORE UPDATE ON cat_repair_reasons FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
INSERT INTO cat_repair_reasons(code,name) VALUES ('RR-1','Плановое ТО'),('RR-2','Диагностика');

CREATE TABLE cat_work_packages (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid_v7(),
 code TEXT NOT NULL DEFAULT '',
 name TEXT NOT NULL,
 reason_id UUID REFERENCES cat_repair_reasons(id),
 parent_id UUID,
 is_folder BOOLEAN NOT NULL DEFAULT FALSE,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE cat_work_packages IS 'Пакеты ТО';
CREATE UNIQUE INDEX idx_cat_work_packages_code ON cat_work_packages(code) WHERE NOT deletion_mark;
CREATE INDEX idx_cat_work_packages_keyset ON cat_work_packages(name,id);
CREATE TRIGGER trg_cat_work_packages_updated_at BEFORE UPDATE ON cat_work_packages FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
CREATE INDEX idx_cat_work_packages_reason ON cat_work_packages(reason_id);

CREATE TABLE doc_repair_requests (
 id UUID PRIMARY KEY,
 number TEXT NOT NULL DEFAULT '',
 date TIMESTAMPTZ NOT NULL,
 posted BOOLEAN NOT NULL DEFAULT FALSE,
 posted_version INT NOT NULL DEFAULT 0,
 description TEXT NOT NULL DEFAULT '',
 basis_type TEXT CHECK (basis_type IN ('WorkOrder','VehicleInspection')),
 basis_id UUID,
 client_name TEXT NOT NULL,
 phone TEXT NOT NULL,
 model TEXT NOT NULL,
 vehicle_id UUID REFERENCES cat_vehicles(id),
 vehicle_model_id UUID REFERENCES cat_vehicle_models(id),
 trim_id UUID REFERENCES cat_vehicle_trims(id),
 repair_kind_id UUID REFERENCES cat_repair_kinds(id),
 department_id UUID REFERENCES cat_departments(id),
 workshop_id UUID REFERENCES cat_workshops(id),
 vin TEXT NOT NULL DEFAULT '',
 advisor_id UUID REFERENCES cat_employees(id),
 planned_at TIMESTAMPTZ,
 due_at TIMESTAMPTZ,
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 warehouse_id UUID REFERENCES cat_warehouses(id),
 currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 price_type_id UUID REFERENCES cat_price_types(id),
 vat_mode TEXT NOT NULL CHECK (vat_mode IN ('included','on_top','none')),
 estimate_version INT NOT NULL DEFAULT 0 CHECK(estimate_version>=0),
 total_amount BIGINT NOT NULL CHECK(total_amount>=0),
 agreed_amount BIGINT NOT NULL CHECK(agreed_amount BETWEEN 0 AND total_amount),
 created_by UUID,
 updated_by UUID,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 FOREIGN KEY(trim_id,vehicle_model_id) REFERENCES cat_vehicle_trims(id,owner_id),
 FOREIGN KEY(workshop_id,department_id) REFERENCES cat_workshops(id,owner_id),
 CHECK(trim_id IS NULL OR vehicle_model_id IS NOT NULL),
 CHECK(workshop_id IS NULL OR department_id IS NOT NULL),
 CHECK(due_at>=planned_at),
 CHECK((basis_type IS NULL)=(basis_id IS NULL))
);
COMMENT ON TABLE doc_repair_requests IS 'Заявки на ремонт';
CREATE UNIQUE INDEX idx_doc_repair_requests_number ON doc_repair_requests(number) WHERE NOT deletion_mark AND number<>'';
CREATE INDEX idx_doc_repair_requests_keyset ON doc_repair_requests(date,id);
CREATE INDEX idx_doc_repair_requests_basis ON doc_repair_requests(basis_id,basis_type) WHERE basis_id IS NOT NULL;
CREATE INDEX idx_doc_repair_requests_vehicle ON doc_repair_requests(vehicle_id) WHERE vehicle_id IS NOT NULL;
CREATE INDEX idx_doc_repair_requests_organization ON doc_repair_requests(organization_id);
CREATE TRIGGER trg_doc_repair_requests_updated_at BEFORE UPDATE ON doc_repair_requests FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TABLE doc_repair_requests__reasons (
 line_id UUID PRIMARY KEY,
 document_id UUID NOT NULL REFERENCES doc_repair_requests(id) ON DELETE CASCADE,
 line_no INT NOT NULL,
 reason_code INT NOT NULL CHECK(reason_code>0),
 reason_id UUID REFERENCES cat_repair_reasons(id),
 complaint TEXT NOT NULL DEFAULT '',
 source TEXT NOT NULL CHECK(source IN ('client','inspection','diagnostics','recommendation')),
 recommendation_id UUID,
 CHECK(reason_id IS NOT NULL OR complaint<>''),
 UNIQUE(document_id,reason_code),
 UNIQUE(document_id,recommendation_id)
);
CREATE INDEX idx_doc_repair_requests__reasons_document ON doc_repair_requests__reasons(document_id,line_no);
CREATE INDEX idx_doc_repair_requests__reasons_recommendation ON doc_repair_requests__reasons(recommendation_id) WHERE recommendation_id IS NOT NULL;

CREATE TABLE doc_repair_requests__lines (
 line_id UUID PRIMARY KEY,
 document_id UUID NOT NULL REFERENCES doc_repair_requests(id) ON DELETE CASCADE,
 line_no INT NOT NULL,
 reason_code INT NOT NULL,
 item_id UUID NOT NULL REFERENCES cat_items(id),
 decision TEXT NOT NULL CHECK(decision IN ('pending','agreed','declined','deferred')),
 decided_at TIMESTAMPTZ,
 refusal_reason_id UUID REFERENCES cat_refusal_reasons(id),
 recommendation_id UUID,
 quantity BIGINT NOT NULL CHECK(quantity>0),
 unit TEXT NOT NULL,
 price BIGINT NOT NULL CHECK(price>=0),
 amount BIGINT NOT NULL CHECK(amount>=0),
 vat_rate_id UUID REFERENCES cat_vat_rates(id),
 vat_amount BIGINT NOT NULL CHECK(vat_amount>=0),
 total BIGINT NOT NULL CHECK(total>=vat_amount),
 item_kind TEXT NOT NULL CHECK(item_kind IN ('goods','work','service')),
 package_id UUID REFERENCES cat_work_packages(id),
 work_class_id UUID REFERENCES cat_work_classes(id),
 norm_source TEXT NOT NULL DEFAULT '',
 tariff BIGINT NOT NULL CHECK(tariff>=0),
 tariff_choice TEXT NOT NULL DEFAULT '',
 coefficient BIGINT NOT NULL CHECK(coefficient>=0),
 time_norm BIGINT NOT NULL CHECK(time_norm>=0),
 CHECK((decision='pending')=(decided_at IS NULL)),
 CHECK((decision='declined')=(refusal_reason_id IS NOT NULL)),
 UNIQUE(document_id,recommendation_id),
 FOREIGN KEY(document_id,reason_code) REFERENCES doc_repair_requests__reasons(document_id,reason_code) DEFERRABLE INITIALLY DEFERRED
);
CREATE INDEX idx_doc_repair_requests__lines_document ON doc_repair_requests__lines(document_id,line_no);
CREATE INDEX idx_doc_repair_requests__lines_recommendation ON doc_repair_requests__lines(recommendation_id) WHERE recommendation_id IS NOT NULL;

-- What the client was shown and what the client answered. A version is closed
-- when the terms change and the next one opens.
CREATE TABLE automotive_estimate_versions (
 request_id UUID NOT NULL REFERENCES doc_repair_requests(id) ON DELETE CASCADE,
 version INT NOT NULL CHECK(version>0),
 created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 created_by UUID,
 currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 total_amount BIGINT NOT NULL,
 agreed_amount BIGINT NOT NULL,
 PRIMARY KEY(request_id,version)
);
COMMENT ON TABLE automotive_estimate_versions IS 'Версии сметы заявки на ремонт';
CREATE TABLE automotive_estimate_version_lines (
 request_id UUID NOT NULL,
 version INT NOT NULL,
 line_no INT NOT NULL,
 line_id UUID NOT NULL,
 reason_code INT NOT NULL,
 reason_id UUID REFERENCES cat_repair_reasons(id),
 complaint TEXT NOT NULL,
 source TEXT NOT NULL,
 item_id UUID NOT NULL REFERENCES cat_items(id),
 item_kind TEXT NOT NULL,
 quantity BIGINT NOT NULL,
 unit TEXT NOT NULL,
 price BIGINT NOT NULL,
 vat_amount BIGINT NOT NULL,
 total BIGINT NOT NULL,
 decision TEXT NOT NULL,
 decided_at TIMESTAMPTZ,
 PRIMARY KEY(request_id,version,line_no),
 FOREIGN KEY(request_id,version) REFERENCES automotive_estimate_versions(request_id,version) ON DELETE CASCADE
);
COMMENT ON TABLE automotive_estimate_version_lines IS 'Состав, цены и решения клиента в версии сметы';

-- A durable receipt survives changes to the lines of the resulting draft.
CREATE TABLE automotive_receptions (
 request_id UUID PRIMARY KEY REFERENCES doc_repair_requests(id),
 work_order_id UUID NOT NULL UNIQUE REFERENCES doc_work_orders(id),
 request_version INT NOT NULL,
 received_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);
CREATE TABLE automotive_reception_lines (
 request_id UUID NOT NULL REFERENCES automotive_receptions(request_id),
 source_line_id UUID PRIMARY KEY REFERENCES doc_repair_requests__lines(line_id) DEFERRABLE INITIALLY DEFERRED,
 target_line_id UUID NOT NULL UNIQUE
);
CREATE INDEX idx_automotive_reception_lines_request ON automotive_reception_lines(request_id);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE automotive_reception_lines;
DROP TABLE automotive_receptions;
DROP TABLE automotive_estimate_version_lines;
DROP TABLE automotive_estimate_versions;
DROP TABLE doc_repair_requests__lines;
DROP TABLE doc_repair_requests__reasons;
DROP TABLE doc_repair_requests;
DROP TABLE cat_work_packages;
DROP TABLE cat_repair_reasons;
-- +goose StatementEnd
