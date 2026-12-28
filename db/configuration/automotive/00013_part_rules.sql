-- +goose Up
-- +goose StatementBegin
CREATE TABLE reg_part_crosses (
 brand_id UUID NOT NULL REFERENCES cat_part_brands(id),
 article TEXT NOT NULL CHECK (length(article) BETWEEN 1 AND 120),
 target_brand_id UUID NOT NULL REFERENCES cat_part_brands(id),
 target_article TEXT NOT NULL CHECK (length(target_article) BETWEEN 1 AND 120),
 source TEXT NOT NULL CHECK (length(source) BETWEEN 1 AND 100),
 kind TEXT NOT NULL CHECK (kind IN ('Оригинал','Прямой дубликат','Эконом','Устаревший')),
 bilateral BOOLEAN NOT NULL,
 priority BIGINT NOT NULL CHECK (priority BETWEEN 10000 AND 99990000 AND priority % 10000 = 0),
 CHECK ((brand_id, article) <> (target_brand_id, target_article)),
 PRIMARY KEY (brand_id, article, target_brand_id, target_article, source)
);
COMMENT ON TABLE reg_part_crosses IS 'Кроссы артикулов';
CREATE INDEX idx_part_crosses_reverse ON reg_part_crosses (target_brand_id, target_article) WHERE bilateral;

CREATE TABLE reg_part_fitments (
 brand_id UUID NOT NULL REFERENCES cat_part_brands(id),
 article TEXT NOT NULL CHECK (length(article) BETWEEN 1 AND 120),
 model_id UUID NOT NULL REFERENCES cat_vehicle_models(id),
 trim_id UUID NOT NULL,
 fits BOOLEAN NOT NULL,
 note TEXT NOT NULL CHECK (length(note) <= 500),
 PRIMARY KEY (brand_id, article, model_id, trim_id)
);
COMMENT ON TABLE reg_part_fitments IS 'Применяемость запчастей';
CREATE INDEX idx_part_fitments_model ON reg_part_fitments (model_id, trim_id);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE reg_part_fitments;
DROP TABLE reg_part_crosses;
-- +goose StatementEnd
