-- «Автобизнес» order desk (Стол заказов): storage bin zones and locations,
-- supplier order line external tracking and status history register.

-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));

CREATE TABLE cat_storage_bins__automotive (
    id UUID PRIMARY KEY REFERENCES cat_storage_bins(id) ON DELETE CASCADE,
    zone TEXT NOT NULL DEFAULT '' CHECK (zone IN ('', 'receiving', 'storage', 'pickup', 'workshop', 'defect', 'tires')),
    rack TEXT NOT NULL DEFAULT '',
    row TEXT NOT NULL DEFAULT '',
    shelf TEXT NOT NULL DEFAULT '',
    barcode TEXT NOT NULL DEFAULT ''
);
COMMENT ON TABLE cat_storage_bins__automotive IS 'Зоны хранения и адресные реквизиты складских ячеек';
COMMENT ON COLUMN cat_storage_bins__automotive.zone IS 'Зона хранения: receiving, storage, pickup, workshop, defect, tires';
CREATE INDEX idx_cat_storage_bins__automotive_barcode ON cat_storage_bins__automotive (barcode) WHERE barcode <> '';
CREATE INDEX idx_cat_storage_bins__automotive_zone ON cat_storage_bins__automotive (zone) WHERE zone <> '';

CREATE TABLE doc_supplier_orders__goods__automotive (
    line_id UUID PRIMARY KEY REFERENCES doc_supplier_orders__goods(line_id) ON DELETE CASCADE,
    external_number TEXT NOT NULL DEFAULT '',
    expected_date DATE,
    supplier_status TEXT NOT NULL DEFAULT '' CHECK (supplier_status IN ('', 'ordered', 'confirmed', 'in_transit', 'delayed', 'substituted', 'refused')),
    substitute_article TEXT NOT NULL DEFAULT '',
    refusal_reason TEXT NOT NULL DEFAULT ''
);
COMMENT ON TABLE doc_supplier_orders__goods__automotive IS 'Внешний номер, срок, статус, замена и причина отказа по строкам заказа поставщику';
CREATE INDEX idx_doc_supplier_orders__goods__auto_ext ON doc_supplier_orders__goods__automotive (external_number) WHERE external_number <> '';

CREATE TABLE reg_order_line_statuses (
    period TIMESTAMPTZ NOT NULL,
    customer_order_id UUID NOT NULL,
    order_line TEXT NOT NULL,
    supplier_order_id UUID NOT NULL,
    supplier_line TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL CHECK (status IN ('ordered', 'confirmed', 'in_transit', 'delayed', 'substituted', 'refused', 'reordered', 'ready')),
    external_number TEXT NOT NULL DEFAULT '',
    expected_date TEXT NOT NULL DEFAULT '',
    original_article TEXT NOT NULL DEFAULT '',
    substitute_article TEXT NOT NULL DEFAULT '',
    item_id UUID NOT NULL,
    refusal_reason TEXT NOT NULL DEFAULT '',
    author_id UUID NOT NULL,
    PRIMARY KEY (period, customer_order_id, order_line)
);
COMMENT ON TABLE reg_order_line_statuses IS 'История статусов, замен, отказов, переносов срока и готовности строк заказов';
CREATE INDEX idx_reg_order_line_statuses_order ON reg_order_line_statuses (customer_order_id, order_line, period DESC);
CREATE INDEX idx_reg_order_line_statuses_supplier ON reg_order_line_statuses (supplier_order_id, supplier_line, period DESC);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE reg_order_line_statuses;
DROP TABLE doc_supplier_orders__goods__automotive;
DROP TABLE cat_storage_bins__automotive;
-- +goose StatementEnd
