-- Service appointments (A12):
--   cat_resources__automotive          — the department, workshop and bay of a resource of the base
--   doc_resource_bookings__automotive  — the client, the car, the estimate and the advisor of a booked visit

-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));

CREATE TABLE cat_resources__automotive (
 id UUID PRIMARY KEY REFERENCES cat_resources(id) ON DELETE CASCADE,
 department_id UUID REFERENCES cat_departments(id),
 workshop_id UUID REFERENCES cat_workshops(id),
 service_bay_id UUID REFERENCES cat_service_bays(id),
 CHECK (workshop_id IS NULL OR department_id IS NOT NULL),
 CHECK (service_bay_id IS NULL OR workshop_id IS NOT NULL),
 FOREIGN KEY (workshop_id,department_id) REFERENCES cat_workshops(id,owner_id),
 FOREIGN KEY (service_bay_id,workshop_id) REFERENCES cat_service_bays(id,owner_id)
);
COMMENT ON TABLE cat_resources__automotive IS 'Место ресурса в автосервисе';
CREATE INDEX idx_cat_resources__automotive_workshop ON cat_resources__automotive (workshop_id) WHERE workshop_id IS NOT NULL;
CREATE INDEX idx_cat_resources__automotive_bay ON cat_resources__automotive (service_bay_id) WHERE service_bay_id IS NOT NULL;

CREATE TABLE doc_resource_bookings__automotive (
 id UUID PRIMARY KEY REFERENCES doc_resource_bookings(id) ON DELETE CASCADE,
 client_name TEXT NOT NULL DEFAULT '',
 phone TEXT NOT NULL DEFAULT '',
 model TEXT NOT NULL DEFAULT '',
 vehicle_id UUID REFERENCES cat_vehicles(id),
 vehicle_model_id UUID REFERENCES cat_vehicle_models(id),
 repair_request_type TEXT,
 repair_request_id UUID REFERENCES doc_repair_requests(id),
 CHECK ((repair_request_type IS NULL) = (repair_request_id IS NULL)),
 CHECK (repair_request_type = 'RepairRequest'),
 advisor_id UUID REFERENCES cat_employees(id),
 specialization_id UUID REFERENCES cat_qualifications(id)
);
COMMENT ON TABLE doc_resource_bookings__automotive IS 'Запись в автосервис';
CREATE INDEX idx_doc_resource_bookings__automotive_request ON doc_resource_bookings__automotive (repair_request_id) WHERE repair_request_id IS NOT NULL;
CREATE INDEX idx_doc_resource_bookings__automotive_vehicle ON doc_resource_bookings__automotive (vehicle_id) WHERE vehicle_id IS NOT NULL;
CREATE INDEX idx_doc_resource_bookings__automotive_phone ON doc_resource_bookings__automotive (phone) WHERE phone <> '';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE doc_resource_bookings__automotive;
DROP TABLE cat_resources__automotive;
-- +goose StatementEnd
