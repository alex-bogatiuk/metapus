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
 requested_article_normalized TEXT NOT NULL DEFAULT '',
 fitment_checked BOOLEAN NOT NULL DEFAULT FALSE
);
COMMENT ON TABLE doc_customer_orders__goods__automotive IS 'Артикул и применимость, запрошенные покупателем для строки заказа';
COMMENT ON COLUMN doc_customer_orders__goods__automotive.requested_article IS 'Артикул, который назвал покупатель, как введён';
COMMENT ON COLUMN doc_customer_orders__goods__automotive.requested_article_normalized IS 'Запрошенный артикул в верхнем регистре без разделителей; вычисляется при записи';
COMMENT ON COLUMN doc_customer_orders__goods__automotive.fitment_checked IS 'Применимость детали к автомобилю покупателя проверена';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE doc_customer_orders__goods__automotive;
-- +goose StatementEnd
