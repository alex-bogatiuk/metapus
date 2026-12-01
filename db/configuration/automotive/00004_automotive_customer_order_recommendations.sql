-- «Автобизнес» recommendations for the base's customer orders
-- (Заказ покупателя, рекомендации): a suggested item, a note or both,
-- with quantity and urgency. The add-on owns these rows (registry.AddPart).
-- They are removed when their order is deleted (ON DELETE CASCADE).

-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
CREATE TABLE doc_customer_orders__automotive__recommendations (
 line_id UUID PRIMARY KEY,
 document_id UUID NOT NULL REFERENCES doc_customer_orders(id) ON DELETE CASCADE,
 line_no INT NOT NULL,
 item_id UUID REFERENCES cat_items(id),
 description TEXT NOT NULL DEFAULT '',
 quantity BIGINT NOT NULL DEFAULT 0 CHECK (quantity >= 0),
 urgent BOOLEAN NOT NULL DEFAULT FALSE,
 CHECK (item_id IS NOT NULL OR description <> '')
);
CREATE INDEX idx_doc_customer_orders__automotive__recommendations_document
 ON doc_customer_orders__automotive__recommendations (document_id, line_no);
CREATE INDEX idx_doc_customer_orders__automotive__recommendations_item
 ON doc_customer_orders__automotive__recommendations (item_id) WHERE item_id IS NOT NULL;
COMMENT ON TABLE doc_customer_orders__automotive__recommendations IS 'Рекомендации покупателю в заказе';
COMMENT ON COLUMN doc_customer_orders__automotive__recommendations.line_id IS 'Идентификатор строки рекомендации';
COMMENT ON COLUMN doc_customer_orders__automotive__recommendations.document_id IS 'Заказ покупателя';
COMMENT ON COLUMN doc_customer_orders__automotive__recommendations.line_no IS 'Порядковый номер строки';
COMMENT ON COLUMN doc_customer_orders__automotive__recommendations.item_id IS 'Рекомендованная номенклатура';
COMMENT ON COLUMN doc_customer_orders__automotive__recommendations.description IS 'Текст рекомендации';
COMMENT ON COLUMN doc_customer_orders__automotive__recommendations.quantity IS 'Рекомендованное количество';
COMMENT ON COLUMN doc_customer_orders__automotive__recommendations.urgent IS 'Срочная рекомендация';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE doc_customer_orders__automotive__recommendations;
-- +goose StatementEnd
