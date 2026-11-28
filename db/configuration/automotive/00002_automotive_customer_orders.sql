-- «Автобизнес» fields of the base's customer orders (Заказ покупателя): the
-- VIN and the mileage of the car the parts are for, in the add-on's own table
-- one to one with doc_customer_orders (registry.Extend). The base's table is
-- not altered: an order's row here goes with it (ON DELETE CASCADE). An order
-- without a row, stored before the add-on, reads as an order without a car.

-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
CREATE TABLE doc_customer_orders__automotive (
 id UUID PRIMARY KEY REFERENCES doc_customer_orders(id) ON DELETE CASCADE,
 vin TEXT NOT NULL DEFAULT '',
 mileage INTEGER NOT NULL DEFAULT 0 CHECK (mileage >= 0)
);
COMMENT ON TABLE doc_customer_orders__automotive IS 'Реквизиты «Автобизнеса» к заказу покупателя: автомобиль, для которого заказаны запчасти';
COMMENT ON COLUMN doc_customer_orders__automotive.vin IS 'VIN автомобиля в верхнем регистре без пробелов и «-»; пустой у заказа без автомобиля';
COMMENT ON COLUMN doc_customer_orders__automotive.mileage IS 'Пробег автомобиля при заказе, км';
-- The order list search matches a prefix of the VIN.
CREATE INDEX idx_doc_customer_orders__automotive_vin ON doc_customer_orders__automotive (vin text_pattern_ops)
 WHERE vin != '';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE doc_customer_orders__automotive;
-- +goose StatementEnd
