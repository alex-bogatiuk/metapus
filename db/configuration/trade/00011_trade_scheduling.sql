-- Resource scheduling for «Торговля и сервис» (T10):
--   cat_qualifications          — skills and specializations of resources
--   cat_work_schedules          — cyclic shift templates with IANA time zone
--   cat_resources               — schedulable resources (employees, workplaces, equipment)
--   reg_schedule_shifts         — daily shift windows & breaks per cycle day
--   reg_schedule_exceptions     — date overrides for a schedule or a resource
--   reg_resource_qualifications — qualifications assigned to resources
--   doc_resource_bookings       — multi-resource interval bookings with status lifecycle

-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));

CREATE TABLE cat_qualifications (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid_v7(),
 code TEXT NOT NULL DEFAULT '',
 name TEXT NOT NULL,
 description TEXT NOT NULL DEFAULT '',
 parent_id UUID REFERENCES cat_qualifications(id),
 is_folder BOOLEAN NOT NULL DEFAULT FALSE,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE cat_qualifications IS 'Квалификации и специализации ресурсов';
CREATE UNIQUE INDEX idx_cat_qualifications_code ON cat_qualifications (code) WHERE NOT deletion_mark;
CREATE INDEX idx_cat_qualifications_keyset ON cat_qualifications (name, id);
CREATE TRIGGER trg_cat_qualifications_updated_at BEFORE UPDATE ON cat_qualifications FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TABLE cat_work_schedules (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid_v7(),
 code TEXT NOT NULL DEFAULT '',
 name TEXT NOT NULL,
 time_zone TEXT NOT NULL DEFAULT '',
 cycle_days INT NOT NULL DEFAULT 7 CHECK (cycle_days >= 1 AND cycle_days <= 366),
 anchor_date DATE NOT NULL DEFAULT DATE '2026-01-05',
 parent_id UUID,
 is_folder BOOLEAN NOT NULL DEFAULT FALSE,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE cat_work_schedules IS 'Графики смен';
CREATE UNIQUE INDEX idx_cat_work_schedules_code ON cat_work_schedules (code) WHERE NOT deletion_mark;
CREATE INDEX idx_cat_work_schedules_keyset ON cat_work_schedules (name, id);
CREATE TRIGGER trg_cat_work_schedules_updated_at BEFORE UPDATE ON cat_work_schedules FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TABLE cat_resources (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid_v7(),
 code TEXT NOT NULL DEFAULT '',
 name TEXT NOT NULL,
 organization_id UUID REFERENCES cat_organizations(id),
 kind TEXT NOT NULL DEFAULT 'workplace' CHECK (kind IN ('employee', 'workplace', 'equipment', 'other')),
 employee_id UUID REFERENCES cat_employees(id),
 schedule_id UUID REFERENCES cat_work_schedules(id),
 time_zone TEXT NOT NULL DEFAULT '',
 capacity INT NOT NULL DEFAULT 1 CHECK (capacity >= 1),
 active BOOLEAN NOT NULL DEFAULT TRUE,
 color TEXT NOT NULL DEFAULT 'blue',
 parent_id UUID REFERENCES cat_resources(id),
 is_folder BOOLEAN NOT NULL DEFAULT FALSE,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE cat_resources IS 'Ресурсы планирования';
CREATE UNIQUE INDEX idx_cat_resources_code ON cat_resources (code) WHERE NOT deletion_mark;
CREATE INDEX idx_cat_resources_keyset ON cat_resources (name, id);
CREATE INDEX idx_cat_resources_organization ON cat_resources (organization_id) WHERE organization_id IS NOT NULL;
CREATE INDEX idx_cat_resources_schedule ON cat_resources (schedule_id) WHERE schedule_id IS NOT NULL;
CREATE INDEX idx_cat_resources_employee ON cat_resources (employee_id) WHERE employee_id IS NOT NULL;
CREATE TRIGGER trg_cat_resources_updated_at BEFORE UPDATE ON cat_resources FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TABLE reg_schedule_shifts (
 schedule_id UUID NOT NULL REFERENCES cat_work_schedules(id),
 day_of_cycle TEXT NOT NULL,
 shift_no TEXT NOT NULL,
 start_time TEXT NOT NULL,
 end_time TEXT NOT NULL,
 break_start TEXT NOT NULL,
 break_end TEXT NOT NULL,
 PRIMARY KEY (schedule_id, day_of_cycle, shift_no)
);
COMMENT ON TABLE reg_schedule_shifts IS 'Смены графиков работы';

CREATE TABLE reg_schedule_exceptions (
 work_date DATE NOT NULL,
 schedule_id UUID NOT NULL,
 resource_id UUID NOT NULL,
 kind TEXT NOT NULL CHECK (kind IN ('day_off', 'working', 'extra_break')),
 start_time TEXT NOT NULL,
 end_time TEXT NOT NULL,
 break_start TEXT NOT NULL,
 break_end TEXT NOT NULL,
 reason TEXT NOT NULL,
 PRIMARY KEY (work_date, schedule_id, resource_id)
);
COMMENT ON TABLE reg_schedule_exceptions IS 'Исключения графиков работы';
CREATE INDEX idx_reg_schedule_exceptions_schedule_id ON reg_schedule_exceptions (schedule_id);
CREATE INDEX idx_reg_schedule_exceptions_resource_id ON reg_schedule_exceptions (resource_id);

CREATE TABLE reg_resource_qualifications (
 resource_id UUID NOT NULL REFERENCES cat_resources(id),
 qualification_id UUID NOT NULL REFERENCES cat_qualifications(id),
 level BIGINT NOT NULL CHECK (level > 0),
 priority BIGINT NOT NULL CHECK (priority >= 0),
 valid_until TEXT NOT NULL,
 PRIMARY KEY (resource_id, qualification_id)
);
COMMENT ON TABLE reg_resource_qualifications IS 'Квалификации ресурсов';
CREATE INDEX idx_reg_resource_qualifications_qualification_id ON reg_resource_qualifications (qualification_id);

CREATE TABLE doc_resource_bookings (
 id UUID PRIMARY KEY,
 number TEXT NOT NULL DEFAULT '',
 date TIMESTAMPTZ NOT NULL,
 posted BOOLEAN NOT NULL DEFAULT FALSE,
 posted_version INT NOT NULL DEFAULT 0,
 description TEXT NOT NULL DEFAULT '',
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 status TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'confirmed', 'in_progress', 'completed', 'cancelled', 'no_show')),
 subject TEXT NOT NULL DEFAULT '',
 customer_id UUID REFERENCES cat_counterparties(id),
 work_order_id UUID REFERENCES doc_work_orders(id),
 starts_at TIMESTAMPTZ NOT NULL,
 ends_at TIMESTAMPTZ NOT NULL,
 time_zone TEXT NOT NULL DEFAULT '',
 cancel_reason TEXT NOT NULL DEFAULT '',
 created_by UUID,
 updated_by UUID,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 CHECK (ends_at > starts_at)
);
COMMENT ON TABLE doc_resource_bookings IS 'Бронирования ресурсов';
CREATE UNIQUE INDEX idx_doc_resource_bookings_number ON doc_resource_bookings (number)
 WHERE NOT deletion_mark AND number != '';
CREATE INDEX idx_doc_resource_bookings_keyset ON doc_resource_bookings (date, id);
CREATE INDEX idx_doc_resource_bookings_number_trgm ON doc_resource_bookings USING gin (number gin_trgm_ops);
CREATE INDEX idx_doc_resource_bookings_organization ON doc_resource_bookings (organization_id);
CREATE INDEX idx_doc_resource_bookings_window ON doc_resource_bookings (starts_at, ends_at)
 WHERE posted AND NOT deletion_mark AND status IN ('confirmed', 'in_progress', 'completed');
CREATE INDEX idx_doc_resource_bookings_work_order ON doc_resource_bookings (work_order_id) WHERE work_order_id IS NOT NULL;
CREATE TRIGGER trg_doc_resource_bookings_updated_at BEFORE UPDATE ON doc_resource_bookings FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TABLE doc_resource_bookings__allocations (
 line_id UUID PRIMARY KEY,
 document_id UUID NOT NULL REFERENCES doc_resource_bookings(id) ON DELETE CASCADE,
 line_no INT NOT NULL,
 resource_id UUID NOT NULL REFERENCES cat_resources(id),
 qualification_id UUID REFERENCES cat_qualifications(id),
 starts_at TIMESTAMPTZ NOT NULL,
 ends_at TIMESTAMPTZ NOT NULL,
 units INT NOT NULL DEFAULT 1 CHECK (units >= 1),
 note TEXT NOT NULL DEFAULT '',
 CHECK (ends_at > starts_at)
);
CREATE INDEX idx_doc_resource_bookings__allocations_document ON doc_resource_bookings__allocations (document_id, line_no);
CREATE INDEX idx_doc_resource_bookings__allocations_resource_window ON doc_resource_bookings__allocations (resource_id, starts_at, ends_at);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE doc_resource_bookings__allocations;
DROP TABLE doc_resource_bookings;
DROP TABLE reg_resource_qualifications;
DROP TABLE reg_schedule_exceptions;
DROP TABLE reg_schedule_shifts;
DROP TABLE cat_resources;
DROP TABLE cat_work_schedules;
DROP TABLE cat_qualifications;
-- +goose StatementEnd
