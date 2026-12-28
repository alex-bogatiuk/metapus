-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));

CREATE TABLE doc_workshop_issues__automotive (
 id UUID PRIMARY KEY REFERENCES doc_workshop_issues(id) ON DELETE CASCADE,
 department_id UUID REFERENCES cat_departments(id),
 workshop_id UUID REFERENCES cat_workshops(id),
 service_bay_id UUID REFERENCES cat_service_bays(id),
 CHECK (workshop_id IS NULL OR department_id IS NOT NULL),
 CHECK (service_bay_id IS NULL OR workshop_id IS NOT NULL),
 FOREIGN KEY (workshop_id,department_id) REFERENCES cat_workshops(id,owner_id),
 FOREIGN KEY (service_bay_id,workshop_id) REFERENCES cat_service_bays(id,owner_id)
);
COMMENT ON TABLE doc_workshop_issues__automotive IS 'Место, куда выданы детали';

CREATE TABLE doc_workshop_returns__automotive (
 id UUID PRIMARY KEY REFERENCES doc_workshop_returns(id) ON DELETE CASCADE,
 department_id UUID REFERENCES cat_departments(id),
 workshop_id UUID REFERENCES cat_workshops(id),
 service_bay_id UUID REFERENCES cat_service_bays(id),
 CHECK (workshop_id IS NULL OR department_id IS NOT NULL),
 CHECK (service_bay_id IS NULL OR workshop_id IS NOT NULL),
 FOREIGN KEY (workshop_id,department_id) REFERENCES cat_workshops(id,owner_id),
 FOREIGN KEY (service_bay_id,workshop_id) REFERENCES cat_service_bays(id,owner_id)
);
COMMENT ON TABLE doc_workshop_returns__automotive IS 'Место, откуда вернули детали';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE doc_workshop_returns__automotive;
DROP TABLE doc_workshop_issues__automotive;
-- +goose StatementEnd
