-- What happens to goods between buying and selling them: transfers between
-- warehouses, write-offs, goods found and the stock count, with the register the
-- month closing takes them into the cost of the stock from.

-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));

CREATE TABLE doc_stock_transfers (
 id UUID PRIMARY KEY,
 number TEXT NOT NULL DEFAULT '',
 date TIMESTAMPTZ NOT NULL,
 posted BOOLEAN NOT NULL DEFAULT FALSE,
 posted_version INT NOT NULL DEFAULT 0,
 description TEXT NOT NULL DEFAULT '',
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 from_warehouse_id UUID NOT NULL REFERENCES cat_warehouses(id),
 to_warehouse_id UUID NOT NULL REFERENCES cat_warehouses(id),
 currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 created_by UUID,
 updated_by UUID,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 CHECK (from_warehouse_id <> to_warehouse_id)
);
COMMENT ON TABLE doc_stock_transfers IS 'Перемещение товаров: свободный остаток с одного склада на другой';
CREATE UNIQUE INDEX idx_doc_stock_transfers_number ON doc_stock_transfers (number)
 WHERE NOT deletion_mark AND number != '';
CREATE INDEX idx_doc_stock_transfers_keyset ON doc_stock_transfers (date,id);
CREATE INDEX idx_doc_stock_transfers_organization ON doc_stock_transfers (organization_id);
CREATE TRIGGER trg_doc_stock_transfers_updated_at BEFORE UPDATE ON doc_stock_transfers FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
CREATE TABLE doc_stock_transfers__goods (
 line_id UUID PRIMARY KEY,
 document_id UUID NOT NULL REFERENCES doc_stock_transfers(id) ON DELETE CASCADE,
 line_no INT NOT NULL,
 item_id UUID NOT NULL REFERENCES cat_items(id),
 characteristic_id UUID REFERENCES cat_item_characteristics(id),
 series_id UUID REFERENCES cat_item_series(id),
 marking_codes TEXT NOT NULL DEFAULT '',
 quantity BIGINT NOT NULL CHECK (quantity > 0),
 from_bin_id UUID REFERENCES cat_storage_bins(id),
 to_bin_id UUID REFERENCES cat_storage_bins(id)
);
CREATE INDEX idx_doc_stock_transfers__goods_document ON doc_stock_transfers__goods (document_id, line_no);

CREATE TABLE doc_stock_write_offs (
 id UUID PRIMARY KEY,
 number TEXT NOT NULL DEFAULT '',
 date TIMESTAMPTZ NOT NULL,
 posted BOOLEAN NOT NULL DEFAULT FALSE,
 posted_version INT NOT NULL DEFAULT 0,
 basis_type TEXT,
 basis_id UUID,
 CHECK ((basis_type IS NULL) = (basis_id IS NULL)),
 description TEXT NOT NULL DEFAULT '',
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 warehouse_id UUID NOT NULL REFERENCES cat_warehouses(id),
 currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 created_by UUID,
 updated_by UUID,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE doc_stock_write_offs IS 'Списание товаров: бой, порча, недостача и расход на свои нужды';
CREATE UNIQUE INDEX idx_doc_stock_write_offs_number ON doc_stock_write_offs (number)
 WHERE NOT deletion_mark AND number != '';
CREATE INDEX idx_doc_stock_write_offs_keyset ON doc_stock_write_offs (date,id);
CREATE INDEX idx_doc_stock_write_offs_organization ON doc_stock_write_offs (organization_id);
CREATE INDEX idx_doc_stock_write_offs_basis ON doc_stock_write_offs (basis_type, basis_id) WHERE basis_id IS NOT NULL;
CREATE TRIGGER trg_doc_stock_write_offs_updated_at BEFORE UPDATE ON doc_stock_write_offs FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
CREATE TABLE doc_stock_write_offs__goods (
 line_id UUID PRIMARY KEY,
 document_id UUID NOT NULL REFERENCES doc_stock_write_offs(id) ON DELETE CASCADE,
 line_no INT NOT NULL,
 item_id UUID NOT NULL REFERENCES cat_items(id),
 characteristic_id UUID REFERENCES cat_item_characteristics(id),
 series_id UUID REFERENCES cat_item_series(id),
 marking_codes TEXT NOT NULL DEFAULT '',
 quantity BIGINT NOT NULL CHECK (quantity > 0),
 bin_id UUID REFERENCES cat_storage_bins(id)
);
CREATE INDEX idx_doc_stock_write_offs__goods_document ON doc_stock_write_offs__goods (document_id, line_no);

CREATE TABLE doc_stock_surpluses (
 id UUID PRIMARY KEY,
 number TEXT NOT NULL DEFAULT '',
 date TIMESTAMPTZ NOT NULL,
 posted BOOLEAN NOT NULL DEFAULT FALSE,
 posted_version INT NOT NULL DEFAULT 0,
 basis_type TEXT,
 basis_id UUID,
 CHECK ((basis_type IS NULL) = (basis_id IS NULL)),
 description TEXT NOT NULL DEFAULT '',
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 warehouse_id UUID NOT NULL REFERENCES cat_warehouses(id),
 currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 total_amount BIGINT NOT NULL DEFAULT 0 CHECK (total_amount >= 0),
 created_by UUID,
 updated_by UUID,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE doc_stock_surpluses IS 'Оприходование товаров: найденное сверх учёта, по цене в валюте учёта';
CREATE UNIQUE INDEX idx_doc_stock_surpluses_number ON doc_stock_surpluses (number)
 WHERE NOT deletion_mark AND number != '';
CREATE INDEX idx_doc_stock_surpluses_keyset ON doc_stock_surpluses (date,id);
CREATE INDEX idx_doc_stock_surpluses_organization ON doc_stock_surpluses (organization_id);
CREATE INDEX idx_doc_stock_surpluses_basis ON doc_stock_surpluses (basis_type, basis_id) WHERE basis_id IS NOT NULL;
CREATE TRIGGER trg_doc_stock_surpluses_updated_at BEFORE UPDATE ON doc_stock_surpluses FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
CREATE TABLE doc_stock_surpluses__goods (
 line_id UUID PRIMARY KEY,
 document_id UUID NOT NULL REFERENCES doc_stock_surpluses(id) ON DELETE CASCADE,
 line_no INT NOT NULL,
 item_id UUID NOT NULL REFERENCES cat_items(id),
 characteristic_id UUID REFERENCES cat_item_characteristics(id),
 series_id UUID REFERENCES cat_item_series(id),
 marking_codes TEXT NOT NULL DEFAULT '',
 quantity BIGINT NOT NULL CHECK (quantity > 0),
 price BIGINT NOT NULL DEFAULT 0 CHECK (price >= 0),
 amount BIGINT NOT NULL DEFAULT 0 CHECK (amount >= 0),
 bin_id UUID REFERENCES cat_storage_bins(id)
);
CREATE INDEX idx_doc_stock_surpluses__goods_document ON doc_stock_surpluses__goods (document_id, line_no);
CREATE INDEX idx_doc_stock_surpluses__goods_series ON doc_stock_surpluses__goods (series_id) WHERE series_id IS NOT NULL;

CREATE TABLE doc_stock_counts (
 id UUID PRIMARY KEY,
 number TEXT NOT NULL DEFAULT '',
 date TIMESTAMPTZ NOT NULL,
 posted BOOLEAN NOT NULL DEFAULT FALSE,
 posted_version INT NOT NULL DEFAULT 0,
 description TEXT NOT NULL DEFAULT '',
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 warehouse_id UUID NOT NULL REFERENCES cat_warehouses(id),
 by_bins BOOLEAN NOT NULL DEFAULT FALSE,
 by_characteristics BOOLEAN NOT NULL DEFAULT FALSE,
 by_series BOOLEAN NOT NULL DEFAULT FALSE,
 created_by UUID,
 updated_by UUID,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE doc_stock_counts IS 'Инвентаризация: учётные и фактические остатки склада; остатков не меняет';
CREATE UNIQUE INDEX idx_doc_stock_counts_number ON doc_stock_counts (number)
 WHERE NOT deletion_mark AND number != '';
CREATE INDEX idx_doc_stock_counts_keyset ON doc_stock_counts (date,id);
CREATE INDEX idx_doc_stock_counts_organization ON doc_stock_counts (organization_id);
CREATE TRIGGER trg_doc_stock_counts_updated_at BEFORE UPDATE ON doc_stock_counts FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
-- An empty actual quantity is a line nobody has counted yet.
CREATE TABLE doc_stock_counts__goods (
 line_id UUID PRIMARY KEY,
 document_id UUID NOT NULL REFERENCES doc_stock_counts(id) ON DELETE CASCADE,
 line_no INT NOT NULL,
 item_id UUID NOT NULL REFERENCES cat_items(id),
 characteristic_id UUID REFERENCES cat_item_characteristics(id),
 series_id UUID REFERENCES cat_item_series(id),
 bin_id UUID REFERENCES cat_storage_bins(id),
 book BIGINT NOT NULL,
 actual BIGINT CHECK (actual >= 0),
 difference BIGINT,
 CHECK (difference IS NOT DISTINCT FROM actual - book)
);
CREATE INDEX idx_doc_stock_counts__goods_document ON doc_stock_counts__goods (document_id, line_no);

-- The document writes the quantity (a surplus its cost too), the month closing
-- the cost of the transfers and the write-offs. Only a transfer has a warehouse
-- the goods come to; the others have the zero one, so it has no foreign key.
CREATE TABLE reg_stock_operations_movements (
 line_id          UUID        PRIMARY KEY,
 recorder_id      UUID        NOT NULL,
 recorder_type    TEXT        NOT NULL,
 recorder_version INT         NOT NULL,
 period           TIMESTAMPTZ NOT NULL,
 record_type      TEXT        NOT NULL CHECK (record_type IN ('receipt', 'expense')),
 created_at       TIMESTAMPTZ NOT NULL,
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 kind TEXT NOT NULL CHECK (kind IN ('transfer', 'write_off', 'surplus', 'consumption',
  'sales_return', 'purchase_return', 'sales_correction', 'purchase_correction')),
 warehouse_id UUID NOT NULL REFERENCES cat_warehouses(id),
 to_warehouse_id UUID NOT NULL,
 item_id UUID NOT NULL REFERENCES cat_items(id),
 characteristic_id UUID NOT NULL,
 work_order_id UUID NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000',
 work_code TEXT NOT NULL DEFAULT '',
 currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 quantity BIGINT NOT NULL CHECK (quantity >= 0),
 cost BIGINT NOT NULL -- below zero when a cheaper receipt lowers what has already left
);
COMMENT ON TABLE reg_stock_operations_movements IS 'Складские операции — обороты перемещений, списаний, оприходований, расхода материалов на работы, возвратов и корректировок накладных';
CREATE INDEX idx_reg_stock_operations_movements_recorder ON reg_stock_operations_movements (recorder_id, recorder_version);
CREATE INDEX idx_reg_stock_operations_movements_dimensions ON reg_stock_operations_movements (organization_id, kind, warehouse_id, to_warehouse_id, item_id, characteristic_id, currency_id, period);
CREATE INDEX idx_reg_stock_operations_movements_period ON reg_stock_operations_movements (period, line_id);
CREATE TRIGGER trg_reg_stock_operations_immutable BEFORE UPDATE ON reg_stock_operations_movements
    FOR EACH ROW EXECUTE FUNCTION sys_accumulation_movements_immutable();
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE reg_stock_operations_movements;
DROP TABLE doc_stock_surpluses__goods;
DROP TABLE doc_stock_surpluses;
DROP TABLE doc_stock_write_offs__goods;
DROP TABLE doc_stock_write_offs;
DROP TABLE doc_stock_counts__goods;
DROP TABLE doc_stock_counts;
DROP TABLE doc_stock_transfers__goods;
DROP TABLE doc_stock_transfers;
-- +goose StatementEnd
