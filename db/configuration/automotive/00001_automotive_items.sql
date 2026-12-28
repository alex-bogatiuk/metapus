-- Part brands with their synonyms, and the «Автобизнес» fields of the base's
-- items (Номенклатура): the brand of a part and its normalized article, in the add-on's own table one to one
-- with cat_items (registry.Extend). The base's table is not altered: an
-- item's row here goes with it (ON DELETE CASCADE).

-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
-- A brand is compared by its spelling: upper case, letters and digits only
-- (part_brand.Spelling). The write hook keeps it unique across both tables.
CREATE TABLE cat_part_brands (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid_v7(),
 code TEXT NOT NULL DEFAULT '',
 name TEXT NOT NULL,
 parent_id UUID,
 is_folder BOOLEAN NOT NULL DEFAULT FALSE,
 country TEXT NOT NULL DEFAULT '',
 original BOOLEAN NOT NULL DEFAULT FALSE,
 quality TEXT NOT NULL DEFAULT '' CHECK (quality IN ('', 'premium', 'standard', 'economy')),
 spelling TEXT NOT NULL CHECK (spelling != ''),
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE cat_part_brands IS 'Бренды запчастей';
CREATE UNIQUE INDEX idx_cat_part_brands_code ON cat_part_brands (code) WHERE deletion_mark = FALSE;
CREATE UNIQUE INDEX ux_cat_part_brands_spelling ON cat_part_brands (spelling) WHERE deletion_mark = FALSE;
CREATE INDEX idx_cat_part_brands_keyset ON cat_part_brands (name,id);
CREATE TRIGGER trg_cat_part_brands_updated_at BEFORE UPDATE ON cat_part_brands FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TABLE cat_part_brand_synonyms (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid_v7(),
 code TEXT NOT NULL DEFAULT '',
 name TEXT NOT NULL,
 parent_id UUID,
 is_folder BOOLEAN NOT NULL DEFAULT FALSE,
 owner_id UUID NOT NULL REFERENCES cat_part_brands(id),
 spelling TEXT NOT NULL CHECK (spelling != ''),
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE cat_part_brand_synonyms IS 'Синонимы брендов: как бренд пишут поставщики';
CREATE INDEX idx_cat_part_brand_synonyms_owner ON cat_part_brand_synonyms (owner_id);
CREATE UNIQUE INDEX idx_cat_part_brand_synonyms_code ON cat_part_brand_synonyms (owner_id, code) WHERE deletion_mark = FALSE;
CREATE UNIQUE INDEX ux_cat_part_brand_synonyms_spelling ON cat_part_brand_synonyms (spelling) WHERE deletion_mark = FALSE;
CREATE INDEX idx_cat_part_brand_synonyms_keyset ON cat_part_brand_synonyms (name,id);
CREATE TRIGGER trg_cat_part_brand_synonyms_updated_at BEFORE UPDATE ON cat_part_brand_synonyms FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TABLE cat_work_classes (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid_v7(),
 code TEXT NOT NULL DEFAULT '',
 name TEXT NOT NULL,
 parent_id UUID,
 is_folder BOOLEAN NOT NULL DEFAULT FALSE,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE cat_work_classes IS 'Классы работ';
CREATE UNIQUE INDEX idx_cat_work_classes_code ON cat_work_classes(code) WHERE NOT deletion_mark;
CREATE INDEX idx_cat_work_classes_keyset ON cat_work_classes(name,id);
CREATE TRIGGER trg_cat_work_classes_updated_at BEFORE UPDATE ON cat_work_classes FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TABLE cat_items__automotive (
 work_class_id UUID REFERENCES cat_work_classes(id),
 id UUID PRIMARY KEY REFERENCES cat_items(id) ON DELETE CASCADE,
 brand_id UUID REFERENCES cat_part_brands(id),
 normalized_article TEXT NOT NULL DEFAULT ''
);
COMMENT ON TABLE cat_items__automotive IS 'Реквизиты «Автобизнеса» к номенклатуре: бренд и нормализованный артикул';
COMMENT ON COLUMN cat_items__automotive.normalized_article IS 'Артикул в верхнем регистре без «-», «/», «.» и пробелов; заполняется при записи позиции';
CREATE UNIQUE INDEX ux_automotive_part ON cat_items__automotive(brand_id, normalized_article) WHERE brand_id IS NOT NULL AND normalized_article <> '';
CREATE INDEX idx_cat_items__automotive_brand ON cat_items__automotive (brand_id) WHERE brand_id IS NOT NULL;
-- The list search matches a prefix of the normalized article.
CREATE INDEX idx_cat_items__automotive_normalized_article ON cat_items__automotive (normalized_article text_pattern_ops)
 WHERE normalized_article != '';

-- A tenant of the base that installs the add-on gets the rows of its items,
-- normalized as the add-on's write hook does (item_automotive.NormalizeArticle).
INSERT INTO cat_items__automotive (id, normalized_article)
SELECT id, upper(regexp_replace(article, '[-/.[:space:]]', '', 'g')) FROM cat_items;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE cat_items__automotive;
DROP TABLE cat_work_classes;
DROP TABLE cat_part_brand_synonyms;
DROP TABLE cat_part_brands;
-- +goose StatementEnd
