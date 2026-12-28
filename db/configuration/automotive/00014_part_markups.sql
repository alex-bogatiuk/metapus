-- +goose Up
-- +goose StatementBegin
CREATE TABLE reg_part_markups (
 price_type_id UUID NOT NULL REFERENCES cat_price_types(id),
 price_group_id UUID NOT NULL,
 brand_id UUID NOT NULL,
 band TEXT NOT NULL CHECK (length(btrim(band)) BETWEEN 1 AND 80),
 currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 lower_price BIGINT NOT NULL CHECK (lower_price >= 0),
 upper_price BIGINT NOT NULL CHECK (upper_price = 0 OR upper_price > lower_price),
 markup BIGINT NOT NULL CHECK (markup >= 0),
 rounding_step BIGINT NOT NULL CHECK (rounding_step >= 0),
 PRIMARY KEY (price_type_id, price_group_id, brand_id, band)
);
COMMENT ON TABLE reg_part_markups IS 'Матрица наценок на запчасти';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE reg_part_markups;
-- +goose StatementEnd
