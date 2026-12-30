-- Where the stock lies (складские ячейки): the register of the stock by bins,
-- which the goods receipts and issues write whether the bins are enabled or
-- not, and the transfer between bins.

-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));

-- The bin has no foreign key: the stock outside the bins has the zero one.
CREATE TABLE reg_bin_stock_movements (
 line_id          UUID        PRIMARY KEY,
 recorder_id      UUID        NOT NULL,
 recorder_type    TEXT        NOT NULL,
 recorder_version INT         NOT NULL,
 period           TIMESTAMPTZ NOT NULL,
 record_type      TEXT        NOT NULL CHECK (record_type IN ('receipt', 'expense')),
 created_at       TIMESTAMPTZ NOT NULL,
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 warehouse_id UUID NOT NULL REFERENCES cat_warehouses(id),
 item_id UUID NOT NULL REFERENCES cat_items(id),
 characteristic_id UUID NOT NULL,
 series_id UUID NOT NULL,
 bin_id UUID NOT NULL,
 quantity BIGINT NOT NULL CHECK (quantity >= 0)
);
COMMENT ON TABLE reg_bin_stock_movements IS 'Запасы в ячейках — движения; нулевая ячейка означает товар вне ячеек';
CREATE INDEX idx_reg_bin_stock_movements_recorder ON reg_bin_stock_movements (recorder_id, recorder_version);
CREATE INDEX idx_reg_bin_stock_movements_dimensions ON reg_bin_stock_movements (organization_id, warehouse_id, item_id, characteristic_id, series_id, bin_id, period);
CREATE INDEX idx_reg_bin_stock_movements_period ON reg_bin_stock_movements (period, line_id);
-- Whether goods have been in a bin; a shop without bins has no rows here.
CREATE INDEX idx_reg_bin_stock_movements_bin ON reg_bin_stock_movements (bin_id)
 WHERE bin_id <> '00000000-0000-0000-0000-000000000000';
CREATE INDEX idx_reg_bin_stock_movements_series ON reg_bin_stock_movements (series_id, period)
 WHERE series_id <> '00000000-0000-0000-0000-000000000000';
CREATE TRIGGER trg_reg_bin_stock_immutable BEFORE UPDATE ON reg_bin_stock_movements
    FOR EACH ROW EXECUTE FUNCTION sys_accumulation_movements_immutable();

CREATE TABLE reg_bin_stock_balances (
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 warehouse_id UUID NOT NULL REFERENCES cat_warehouses(id),
 item_id UUID NOT NULL REFERENCES cat_items(id),
 characteristic_id UUID NOT NULL,
 series_id UUID NOT NULL,
 bin_id UUID NOT NULL,
 quantity BIGINT NOT NULL DEFAULT 0,
 updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
 PRIMARY KEY (organization_id, warehouse_id, item_id, characteristic_id, series_id, bin_id)
);
COMMENT ON TABLE reg_bin_stock_balances IS 'Запасы в ячейках — остатки, ведутся триггерами движений';
CREATE TRIGGER trg_reg_bin_stock_balances_insert
    AFTER INSERT ON reg_bin_stock_movements
    REFERENCING NEW TABLE AS new_rows
    FOR EACH STATEMENT EXECUTE FUNCTION sys_accumulation_balances('reg_bin_stock_balances', 'organization_id,warehouse_id,item_id,characteristic_id,series_id,bin_id', 'quantity');
CREATE TRIGGER trg_reg_bin_stock_balances_delete
    AFTER DELETE ON reg_bin_stock_movements
    REFERENCING OLD TABLE AS old_rows
    FOR EACH STATEMENT EXECUTE FUNCTION sys_accumulation_balances('reg_bin_stock_balances', 'organization_id,warehouse_id,item_id,characteristic_id,series_id,bin_id', 'quantity');

CREATE TABLE doc_bin_transfers (
 id UUID PRIMARY KEY,
 number TEXT NOT NULL DEFAULT '',
 date TIMESTAMPTZ NOT NULL,
 posted BOOLEAN NOT NULL DEFAULT FALSE,
 posted_version INT NOT NULL DEFAULT 0,
 description TEXT NOT NULL DEFAULT '',
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 warehouse_id UUID NOT NULL REFERENCES cat_warehouses(id),
 created_by UUID,
 updated_by UUID,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE doc_bin_transfers IS 'Перемещение по ячейкам: раскладка и перекладывание товара внутри склада';
CREATE UNIQUE INDEX idx_doc_bin_transfers_number ON doc_bin_transfers (number)
 WHERE NOT deletion_mark AND number != '';
CREATE INDEX idx_doc_bin_transfers_keyset ON doc_bin_transfers (date,id);
CREATE INDEX idx_doc_bin_transfers_organization ON doc_bin_transfers (organization_id);
CREATE TRIGGER trg_doc_bin_transfers_updated_at BEFORE UPDATE ON doc_bin_transfers FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

-- Table part goods: an empty bin is the stock outside the bins.
CREATE TABLE doc_bin_transfers__goods (
 line_id UUID PRIMARY KEY,
 document_id UUID NOT NULL REFERENCES doc_bin_transfers(id) ON DELETE CASCADE,
 line_no INT NOT NULL,
 item_id UUID NOT NULL REFERENCES cat_items(id),
 characteristic_id UUID REFERENCES cat_item_characteristics(id),
 series_id UUID REFERENCES cat_item_series(id),
 marking_codes TEXT NOT NULL DEFAULT '',
 quantity BIGINT NOT NULL CHECK (quantity > 0),
 from_bin_id UUID REFERENCES cat_storage_bins(id),
 to_bin_id UUID REFERENCES cat_storage_bins(id),
 CHECK (from_bin_id IS DISTINCT FROM to_bin_id)
);
CREATE INDEX idx_doc_bin_transfers__goods_document ON doc_bin_transfers__goods (document_id, line_no);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE doc_bin_transfers__goods;
DROP TABLE doc_bin_transfers;
DROP TABLE reg_bin_stock_balances;
DROP TABLE reg_bin_stock_movements;
-- +goose StatementEnd
