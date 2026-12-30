-- +goose Up
-- +goose StatementBegin
CREATE TABLE doc_container_openings (
 id UUID PRIMARY KEY,
 number TEXT NOT NULL DEFAULT '',
 date TIMESTAMPTZ NOT NULL,
 posted BOOLEAN NOT NULL DEFAULT FALSE,
 posted_version INT NOT NULL DEFAULT 0,
 description TEXT NOT NULL DEFAULT '',
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 warehouse_id UUID NOT NULL REFERENCES cat_warehouses(id),
 bin_id UUID REFERENCES cat_storage_bins(id),
 item_id UUID NOT NULL REFERENCES cat_items(id),
 characteristic_id UUID REFERENCES cat_item_characteristics(id),
 series_id UUID REFERENCES cat_item_series(id),
 marking_codes TEXT NOT NULL,
 created_by UUID,
 updated_by UUID,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX idx_doc_container_openings_number ON doc_container_openings(number) WHERE NOT deletion_mark AND number<>'';
CREATE INDEX idx_doc_container_openings_keyset ON doc_container_openings(date,id);
CREATE INDEX idx_doc_container_openings_org ON doc_container_openings(organization_id);
CREATE TRIGGER trg_doc_container_openings_updated_at BEFORE UPDATE ON doc_container_openings FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE doc_container_openings;
-- +goose StatementEnd
