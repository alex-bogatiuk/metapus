-- +goose Up
-- +goose StatementBegin
-- Identity history only. Quantities for financial and warehouse reports
-- continue to come from stock, bin_stock and work_in_progress.
CREATE TABLE sys_marking_events (
 event_no BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 cis TEXT COLLATE "C" NOT NULL CHECK (length(cis)=31),
 document_id UUID NOT NULL,
 document_type TEXT NOT NULL,
 entity_key TEXT NOT NULL,
 line_no INT NOT NULL,
 period TIMESTAMPTZ NOT NULL,
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 warehouse_id UUID NOT NULL REFERENCES cat_warehouses(id),
 item_id UUID NOT NULL REFERENCES cat_items(id),
 operation JSONB NOT NULL,
 result JSONB NOT NULL,
 UNIQUE(document_type, document_id, cis)
);
CREATE INDEX idx_marking_history ON sys_marking_events(cis,event_no DESC);
CREATE INDEX idx_marking_item ON sys_marking_events(organization_id,item_id,warehouse_id);

CREATE TABLE sys_marking_deliveries (
 receipt_id UUID PRIMARY KEY REFERENCES doc_goods_receipts(id),
 actor_id UUID NOT NULL,
 file_id TEXT NOT NULL UNIQUE,
 digest TEXT NOT NULL UNIQUE,
 source_xml BYTEA NOT NULL,
 matched_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE sys_marking_deliveries;
DROP TABLE sys_marking_events;
-- +goose StatementEnd
