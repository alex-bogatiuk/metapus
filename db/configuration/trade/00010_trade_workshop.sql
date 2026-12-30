-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));

-- work_order_line is the code of a line of goods or materials of the work order
-- (work_order_line_codes).
CREATE TABLE doc_workshop_issues (
 id UUID PRIMARY KEY,
 number TEXT NOT NULL DEFAULT '',
 date TIMESTAMPTZ NOT NULL,
 posted BOOLEAN NOT NULL DEFAULT FALSE,
 posted_version INT NOT NULL DEFAULT 0,
 description TEXT NOT NULL DEFAULT '',
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 work_order_id UUID NOT NULL REFERENCES doc_work_orders(id),
 warehouse_id UUID NOT NULL REFERENCES cat_warehouses(id),
 recipient_id UUID REFERENCES cat_employees(id),
 created_by UUID,
 updated_by UUID,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON COLUMN doc_workshop_issues.recipient_id IS 'Кто получил детали';
COMMENT ON TABLE doc_workshop_issues IS 'Выдача в цех: товары и материалы заказ-наряда, которые взяли со склада';
CREATE UNIQUE INDEX idx_doc_workshop_issues_number ON doc_workshop_issues (number)
 WHERE NOT deletion_mark AND number != '';
CREATE INDEX idx_doc_workshop_issues_keyset ON doc_workshop_issues (date,id);
CREATE INDEX idx_doc_workshop_issues_organization ON doc_workshop_issues (organization_id);
CREATE INDEX idx_doc_workshop_issues_work_order ON doc_workshop_issues (work_order_id);
CREATE TRIGGER trg_doc_workshop_issues_updated_at BEFORE UPDATE ON doc_workshop_issues FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
CREATE TABLE doc_workshop_issues__goods (
 line_id UUID PRIMARY KEY,
 document_id UUID NOT NULL REFERENCES doc_workshop_issues(id) ON DELETE CASCADE,
 line_no INT NOT NULL,
 work_order_line INT NOT NULL CHECK (work_order_line > 0),
 item_id UUID NOT NULL REFERENCES cat_items(id),
 characteristic_id UUID REFERENCES cat_item_characteristics(id),
 series_id UUID REFERENCES cat_item_series(id),
 marking_codes TEXT NOT NULL DEFAULT '',
 quantity BIGINT NOT NULL CHECK (quantity > 0),
 bin_id UUID REFERENCES cat_storage_bins(id)
);
CREATE INDEX idx_doc_workshop_issues__goods_document ON doc_workshop_issues__goods (document_id, line_no);

CREATE TABLE doc_workshop_returns (
 id UUID PRIMARY KEY,
 number TEXT NOT NULL DEFAULT '',
 date TIMESTAMPTZ NOT NULL,
 posted BOOLEAN NOT NULL DEFAULT FALSE,
 posted_version INT NOT NULL DEFAULT 0,
 description TEXT NOT NULL DEFAULT '',
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 work_order_id UUID NOT NULL REFERENCES doc_work_orders(id),
 warehouse_id UUID NOT NULL REFERENCES cat_warehouses(id),
 returned_by_id UUID REFERENCES cat_employees(id),
 created_by UUID,
 updated_by UUID,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON COLUMN doc_workshop_returns.returned_by_id IS 'Кто сдал детали на склад';
COMMENT ON TABLE doc_workshop_returns IS 'Возврат из цеха: выданное по заказ-наряду, что вернули на склад';
CREATE UNIQUE INDEX idx_doc_workshop_returns_number ON doc_workshop_returns (number)
 WHERE NOT deletion_mark AND number != '';
CREATE INDEX idx_doc_workshop_returns_keyset ON doc_workshop_returns (date,id);
CREATE INDEX idx_doc_workshop_returns_organization ON doc_workshop_returns (organization_id);
CREATE INDEX idx_doc_workshop_returns_work_order ON doc_workshop_returns (work_order_id);
CREATE TRIGGER trg_doc_workshop_returns_updated_at BEFORE UPDATE ON doc_workshop_returns FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
CREATE TABLE doc_workshop_returns__goods (
 line_id UUID PRIMARY KEY,
 document_id UUID NOT NULL REFERENCES doc_workshop_returns(id) ON DELETE CASCADE,
 line_no INT NOT NULL,
 work_order_line INT NOT NULL CHECK (work_order_line > 0),
 item_id UUID NOT NULL REFERENCES cat_items(id),
 characteristic_id UUID REFERENCES cat_item_characteristics(id),
 series_id UUID REFERENCES cat_item_series(id),
 marking_codes TEXT NOT NULL DEFAULT '',
 quantity BIGINT NOT NULL CHECK (quantity > 0),
 bin_id UUID REFERENCES cat_storage_bins(id)
);
CREATE INDEX idx_doc_workshop_returns__goods_document ON doc_workshop_returns__goods (document_id, line_no);

-- What the workshop has of the lines of work orders. warehouse_id is the
-- warehouse that gave it; customer_order_id is the order it was given under, zero
-- for what came from the free stock beside the order. work_code is the work that
-- consumed a material.
CREATE TABLE reg_work_in_progress_movements (
 line_id          UUID        PRIMARY KEY,
 recorder_id      UUID        NOT NULL,
 recorder_type    TEXT        NOT NULL,
 recorder_version INT         NOT NULL,
 period           TIMESTAMPTZ NOT NULL,
 record_type      TEXT        NOT NULL CHECK (record_type IN ('receipt', 'expense')),
 created_at       TIMESTAMPTZ NOT NULL,
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 work_order_id UUID NOT NULL REFERENCES doc_work_orders(id),
 line_code TEXT NOT NULL,
 item_id UUID NOT NULL REFERENCES cat_items(id),
 characteristic_id UUID NOT NULL,
 series_id UUID NOT NULL,
 warehouse_id UUID NOT NULL REFERENCES cat_warehouses(id),
 customer_order_id UUID NOT NULL,
 work_code TEXT NOT NULL,
 quantity BIGINT NOT NULL CHECK (quantity > 0)
);
COMMENT ON TABLE reg_work_in_progress_movements IS 'Детали в цехе — выдано (приход), возвращено и израсходовано (расход)';
CREATE INDEX idx_reg_work_in_progress_movements_recorder ON reg_work_in_progress_movements (recorder_id, recorder_version);
CREATE INDEX idx_reg_work_in_progress_movements_dimensions ON reg_work_in_progress_movements (organization_id, work_order_id, line_code, item_id, characteristic_id, series_id, warehouse_id, customer_order_id, period);
CREATE INDEX idx_reg_work_in_progress_movements_period ON reg_work_in_progress_movements (period, line_id);
CREATE INDEX idx_reg_work_in_progress_movements_work_order ON reg_work_in_progress_movements (work_order_id, recorder_id);
CREATE INDEX idx_reg_work_in_progress_movements_series ON reg_work_in_progress_movements (series_id, period)
 WHERE series_id <> '00000000-0000-0000-0000-000000000000';
CREATE TRIGGER trg_reg_work_in_progress_immutable BEFORE UPDATE ON reg_work_in_progress_movements
    FOR EACH ROW EXECUTE FUNCTION sys_accumulation_movements_immutable();

CREATE TABLE reg_work_in_progress_balances (
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 work_order_id UUID NOT NULL REFERENCES doc_work_orders(id),
 line_code TEXT NOT NULL,
 item_id UUID NOT NULL REFERENCES cat_items(id),
 characteristic_id UUID NOT NULL,
 series_id UUID NOT NULL,
 warehouse_id UUID NOT NULL REFERENCES cat_warehouses(id),
 customer_order_id UUID NOT NULL,
 quantity BIGINT NOT NULL DEFAULT 0,
 updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
 PRIMARY KEY (organization_id, work_order_id, line_code, item_id, characteristic_id, series_id, warehouse_id, customer_order_id)
);
COMMENT ON TABLE reg_work_in_progress_balances IS 'Детали в цехе — остатки, ведутся триггерами движений';
CREATE INDEX idx_reg_work_in_progress_balances_work_order ON reg_work_in_progress_balances (work_order_id);
CREATE INDEX idx_reg_work_in_progress_balances_series ON reg_work_in_progress_balances (series_id)
 WHERE series_id <> '00000000-0000-0000-0000-000000000000' AND quantity <> 0;
CREATE TRIGGER trg_reg_work_in_progress_balances_insert
    AFTER INSERT ON reg_work_in_progress_movements
    REFERENCING NEW TABLE AS new_rows
    FOR EACH STATEMENT EXECUTE FUNCTION sys_accumulation_balances('reg_work_in_progress_balances', 'organization_id,work_order_id,line_code,item_id,characteristic_id,series_id,warehouse_id,customer_order_id', 'quantity');
CREATE TRIGGER trg_reg_work_in_progress_balances_delete
    AFTER DELETE ON reg_work_in_progress_movements
    REFERENCING OLD TABLE AS old_rows
    FOR EACH STATEMENT EXECUTE FUNCTION sys_accumulation_balances('reg_work_in_progress_balances', 'organization_id,work_order_id,line_code,item_id,characteristic_id,series_id,warehouse_id,customer_order_id', 'quantity');
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE reg_work_in_progress_balances;
DROP TABLE reg_work_in_progress_movements;
DROP TABLE doc_workshop_returns__goods;
DROP TABLE doc_workshop_returns;
DROP TABLE doc_workshop_issues__goods;
DROP TABLE doc_workshop_issues;
-- +goose StatementEnd
