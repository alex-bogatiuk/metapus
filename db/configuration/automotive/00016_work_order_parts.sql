-- «Автобизнес» fields of the goods and materials lines of the base's work
-- orders (Заказ-наряд, строки товаров и включённых материалов): the article
-- requested originally, whether fitment was verified, and the origin line code
-- after a partial or full substitution in repair. Private supplier selection
-- rows keep the purchase floor for work-order margin checks.

-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));

CREATE TABLE doc_work_orders__goods__automotive (
	line_id UUID PRIMARY KEY REFERENCES doc_work_orders__goods(line_id) ON DELETE CASCADE,
	requested_article TEXT NOT NULL DEFAULT '',
	fitment_checked BOOLEAN NOT NULL DEFAULT FALSE,
	origin_line_code INT NOT NULL DEFAULT 0 CHECK (origin_line_code >= 0)
);
COMMENT ON TABLE doc_work_orders__goods__automotive IS 'Исходный артикул, применимость и связь замены для строк товаров заказ-наряда';
COMMENT ON COLUMN doc_work_orders__goods__automotive.requested_article IS 'Артикул, запрошенный исходно до замены';
COMMENT ON COLUMN doc_work_orders__goods__automotive.fitment_checked IS 'Применимость детали к автомобилю проверена';
COMMENT ON COLUMN doc_work_orders__goods__automotive.origin_line_code IS 'Код исходной строки наряда при согласованной замене запчасти';

CREATE TABLE doc_work_orders__materials__automotive (
	line_id UUID PRIMARY KEY REFERENCES doc_work_orders__materials(line_id) ON DELETE CASCADE,
	requested_article TEXT NOT NULL DEFAULT '',
	fitment_checked BOOLEAN NOT NULL DEFAULT FALSE,
	origin_line_code INT NOT NULL DEFAULT 0 CHECK (origin_line_code >= 0)
);
COMMENT ON TABLE doc_work_orders__materials__automotive IS 'Исходный артикул, применимость и связь замены для строк материалов заказ-наряда';
COMMENT ON COLUMN doc_work_orders__materials__automotive.requested_article IS 'Артикул, запрошенный исходно до замены';
COMMENT ON COLUMN doc_work_orders__materials__automotive.fitment_checked IS 'Применимость детали к автомобилю проверена';
COMMENT ON COLUMN doc_work_orders__materials__automotive.origin_line_code IS 'Код исходной строки наряда при согласованной замене запчасти';

CREATE TABLE doc_work_orders__part_selection (
	document_id UUID NOT NULL REFERENCES doc_work_orders(id) ON DELETE CASCADE,
	line_id UUID NOT NULL,
	item_id UUID NOT NULL REFERENCES cat_items(id),
	origin_brand_id UUID NOT NULL REFERENCES cat_part_brands(id),
	origin_article TEXT NOT NULL,
	supplier_id UUID NOT NULL REFERENCES cat_counterparties(id),
	currency_id UUID NOT NULL REFERENCES cat_currencies(id),
	purchase BIGINT NOT NULL CHECK (purchase > 0),
	PRIMARY KEY (document_id, line_id)
);
COMMENT ON TABLE doc_work_orders__part_selection IS 'Закрытый источник предложения для контроля маржи строк товаров заказ-наряда';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE doc_work_orders__part_selection;
DROP TABLE doc_work_orders__materials__automotive;
DROP TABLE doc_work_orders__goods__automotive;
-- +goose StatementEnd
