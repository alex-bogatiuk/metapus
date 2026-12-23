-- What suppliers offer (Предложения поставщиков) and the documents of the price
-- lists that said so (Загрузка прайс-листа). The processing load_price_list
-- writes both in one transaction.

-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
CREATE TABLE reg_supplier_offers (
 supplier_id UUID NOT NULL REFERENCES cat_counterparties(id),
 article TEXT NOT NULL,
 brand_id UUID NOT NULL REFERENCES cat_part_brands(id),
 name TEXT NOT NULL,
 price BIGINT NOT NULL,
 currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 stock BIGINT NOT NULL,
 stock_known BOOLEAN NOT NULL,
 delivery_days BIGINT NOT NULL,
 multiplicity BIGINT NOT NULL,
 probability BIGINT NOT NULL,
 actual_on DATE NOT NULL,
 PRIMARY KEY (supplier_id, article, brand_id)
);
COMMENT ON TABLE reg_supplier_offers IS 'Предложения поставщиков';
-- Who offers an article, whatever the supplier.
CREATE INDEX idx_reg_supplier_offers_article ON reg_supplier_offers (article, brand_id);

CREATE TABLE doc_price_list_loads (
 id UUID PRIMARY KEY,
 number TEXT NOT NULL DEFAULT '',
 date TIMESTAMPTZ NOT NULL,
 posted BOOLEAN NOT NULL DEFAULT FALSE,
 posted_version INT NOT NULL DEFAULT 0,
 description TEXT NOT NULL DEFAULT '',
 supplier_id UUID NOT NULL REFERENCES cat_counterparties(id),
 currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 rate NUMERIC(38,18) NOT NULL CHECK (rate > 0),
 author TEXT NOT NULL,
 file_name TEXT NOT NULL,
 mode TEXT NOT NULL CHECK (mode IN ('replace', 'update')),
 lines INT NOT NULL CHECK (lines >= 0),
 added INT NOT NULL CHECK (added >= 0),
 changed INT NOT NULL CHECK (changed >= 0),
 same INT NOT NULL CHECK (same >= 0),
 held INT NOT NULL CHECK (held >= 0),
 removed INT NOT NULL CHECK (removed >= 0),
 skipped INT NOT NULL CHECK (skipped >= 0),
 created_by UUID,
 updated_by UUID,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 _deleted_at TIMESTAMPTZ,
 _txid BIGINT NOT NULL DEFAULT txid_current(),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE doc_price_list_loads IS 'Загрузки прайс-листов поставщиков; ID документа равен ID запуска обработки';
CREATE UNIQUE INDEX idx_doc_price_list_loads_number ON doc_price_list_loads (number)
 WHERE _deleted_at IS NULL AND number != '';
CREATE INDEX idx_doc_price_list_loads_keyset ON doc_price_list_loads (date,id);
CREATE INDEX idx_doc_price_list_loads_supplier ON doc_price_list_loads (supplier_id);
CREATE TRIGGER trg_doc_price_list_loads_txid BEFORE UPDATE ON doc_price_list_loads FOR EACH ROW EXECUTE FUNCTION update_txid_column();
CREATE TRIGGER trg_doc_price_list_loads_soft_delete BEFORE UPDATE OF deletion_mark ON doc_price_list_loads FOR EACH ROW EXECUTE FUNCTION soft_delete_with_timestamp();
CREATE TRIGGER trg_doc_price_list_loads_updated_at BEFORE UPDATE ON doc_price_list_loads FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE doc_price_list_loads;
DROP TABLE reg_supplier_offers;
-- +goose StatementEnd
