-- Client and vehicle dossier: interaction-to-request link, authorized persons
-- (trustees) scoped to the granting owner, vehicle registration/insurance
-- documents (vehicle-level or owner-scoped), and installed vehicle equipment.

-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));

CREATE TABLE automotive_event_requests (
 repair_request_id UUID PRIMARY KEY REFERENCES doc_repair_requests(id) ON DELETE CASCADE,
 event_id UUID NOT NULL REFERENCES sys_customer_events(id),
 created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 created_by UUID
);
COMMENT ON TABLE automotive_event_requests IS 'Связь обращения клиента с оформленной заявкой на ремонт';
CREATE INDEX idx_automotive_event_requests_event ON automotive_event_requests (event_id);

-- Authorized persons belong to the owner who granted authority so a change of
-- vehicle proprietor never discloses the previous owner's contacts or proxies.
CREATE TABLE automotive_client_trustees (
 id UUID PRIMARY KEY,
 counterparty_id UUID NOT NULL REFERENCES cat_counterparties(id),
 vehicle_id UUID REFERENCES cat_vehicles(id) ON DELETE SET NULL,
 full_name TEXT NOT NULL CHECK (full_name <> ''),
 phone TEXT NOT NULL DEFAULT '',
 email TEXT NOT NULL DEFAULT '',
 relation TEXT NOT NULL DEFAULT '',
 authority_doc TEXT NOT NULL DEFAULT '',
 valid_from DATE,
 valid_until DATE,
 active BOOLEAN NOT NULL DEFAULT TRUE,
 notes TEXT NOT NULL DEFAULT '',
 version INT NOT NULL DEFAULT 1 CHECK (version > 0),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 CHECK (valid_from IS NULL OR valid_until IS NULL OR valid_until >= valid_from)
);
COMMENT ON TABLE automotive_client_trustees IS 'Доверенные лица клиентов и водители автомобилей';
CREATE INDEX idx_automotive_client_trustees_counterparty ON automotive_client_trustees (counterparty_id, active, full_name, id);
CREATE INDEX idx_automotive_client_trustees_vehicle ON automotive_client_trustees (vehicle_id) WHERE vehicle_id IS NOT NULL;
CREATE TRIGGER trg_automotive_client_trustees_updated_at BEFORE UPDATE ON automotive_client_trustees FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

-- Vehicle-level documents (PTS, diagnostic card, service book) stay with the car
-- (counterparty_id IS NULL); owner-scoped documents (STS, OSAGO, KASKO, other)
-- belong to the owner who recorded them.
CREATE TABLE automotive_vehicle_documents (
 id UUID PRIMARY KEY,
 vehicle_id UUID NOT NULL REFERENCES cat_vehicles(id) ON DELETE CASCADE,
 counterparty_id UUID REFERENCES cat_counterparties(id),
 kind TEXT NOT NULL CHECK (kind IN ('pts','sts','osago','kasko','diagnostic_card','service_book','other')),
 number TEXT NOT NULL CHECK (number <> ''),
 issuer TEXT NOT NULL DEFAULT '',
 issued_at DATE,
 valid_until DATE,
 notes TEXT NOT NULL DEFAULT '',
 active BOOLEAN NOT NULL DEFAULT TRUE,
 version INT NOT NULL DEFAULT 1 CHECK (version > 0),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 CHECK (issued_at IS NULL OR valid_until IS NULL OR valid_until >= issued_at)
);
COMMENT ON TABLE automotive_vehicle_documents IS 'Документы автомобиля (ПТС, СТС, полисы, диагностическая карта)';
CREATE INDEX idx_automotive_vehicle_documents_vehicle ON automotive_vehicle_documents (vehicle_id, active, kind, id);
CREATE INDEX idx_automotive_vehicle_documents_owner ON automotive_vehicle_documents (counterparty_id) WHERE counterparty_id IS NOT NULL;
CREATE TRIGGER trg_automotive_vehicle_documents_updated_at BEFORE UPDATE ON automotive_vehicle_documents FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TABLE automotive_vehicle_equipment (
 id UUID PRIMARY KEY,
 vehicle_id UUID NOT NULL REFERENCES cat_vehicles(id) ON DELETE CASCADE,
 name TEXT NOT NULL CHECK (name <> ''),
 category TEXT NOT NULL DEFAULT '',
 serial_number TEXT NOT NULL DEFAULT '',
 installed_at DATE,
 warranty_until DATE,
 work_order_id UUID REFERENCES doc_work_orders(id) ON DELETE SET NULL,
 notes TEXT NOT NULL DEFAULT '',
 active BOOLEAN NOT NULL DEFAULT TRUE,
 version INT NOT NULL DEFAULT 1 CHECK (version > 0),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 CHECK (installed_at IS NULL OR warranty_until IS NULL OR warranty_until >= installed_at)
);
COMMENT ON TABLE automotive_vehicle_equipment IS 'Установленное дополнительное оборудование автомобиля';
CREATE INDEX idx_automotive_vehicle_equipment_vehicle ON automotive_vehicle_equipment (vehicle_id, active, name, id);
CREATE TRIGGER trg_automotive_vehicle_equipment_updated_at BEFORE UPDATE ON automotive_vehicle_equipment FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE automotive_vehicle_equipment;
DROP TABLE automotive_vehicle_documents;
DROP TABLE automotive_client_trustees;
DROP TABLE automotive_event_requests;
-- +goose StatementEnd
