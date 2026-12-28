-- «Автобизнес» fields of the goods lines of the base's customer orders
-- (Заказ покупателя, строки товаров): the article the customer asked for —
-- often the original number when an analog is sold — and whether the part's
-- fitment was checked. The add-on's own table, one row per line by line_id
-- (registry.ExtendPart); the base's part table is not altered. A row exists
-- only while one of its fields is nonzero, and goes with its line
-- (ON DELETE CASCADE).

-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
CREATE TABLE doc_customer_orders__goods__automotive (
 line_id UUID PRIMARY KEY REFERENCES doc_customer_orders__goods(line_id) ON DELETE CASCADE,
 requested_article TEXT NOT NULL DEFAULT '',
 fitment_checked BOOLEAN NOT NULL DEFAULT FALSE,
 origin_line_code INT NOT NULL DEFAULT 0 CHECK (origin_line_code >= 0)
);
COMMENT ON TABLE doc_customer_orders__goods__automotive IS 'Артикул и применимость, запрошенные покупателем для строки заказа';
COMMENT ON COLUMN doc_customer_orders__goods__automotive.requested_article IS 'Артикул, который назвал покупатель, как введён';
COMMENT ON COLUMN doc_customer_orders__goods__automotive.fitment_checked IS 'Применимость детали к автомобилю покупателя проверена';
COMMENT ON COLUMN doc_customer_orders__goods__automotive.origin_line_code IS 'Код исходной строки заказа покупателя при частичной замене артикула';
-- The base replaces its part rows when editing an order. Keep the private
-- source on the document, joined to the current row by stable line_id.
CREATE TABLE doc_customer_orders__part_selection (
 document_id UUID NOT NULL REFERENCES doc_customer_orders(id) ON DELETE CASCADE,
 line_id UUID NOT NULL,
 item_id UUID NOT NULL REFERENCES cat_items(id),
 origin_brand_id UUID NOT NULL REFERENCES cat_part_brands(id),
 origin_article TEXT NOT NULL,
 supplier_id UUID NOT NULL REFERENCES cat_counterparties(id),
 currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 purchase BIGINT NOT NULL CHECK (purchase > 0),
 PRIMARY KEY(document_id, line_id)
);
COMMENT ON TABLE doc_customer_orders__part_selection IS 'Закрытый источник предложения строки заказа';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE doc_customer_orders__part_selection;
DROP TABLE doc_customer_orders__goods__automotive;
-- +goose StatementEnd
