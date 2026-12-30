-- Returns and corrections of invoices (Возвраты и корректировки накладных): what
-- came back of a goods issue or went back of a goods receipt, and what an
-- invoice should have said about quantity, price and VAT. The invoice itself
-- stays as it was. source_line is the number of the invoice's line; an
-- invoice with posted returns or corrections keeps its lines.

-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));

CREATE TABLE doc_sales_returns (
 id UUID PRIMARY KEY,
 number TEXT NOT NULL DEFAULT '',
 date TIMESTAMPTZ NOT NULL,
 posted BOOLEAN NOT NULL DEFAULT FALSE,
 posted_version INT NOT NULL DEFAULT 0,
 description TEXT NOT NULL DEFAULT '',
 goods_issue_id UUID NOT NULL REFERENCES doc_goods_issues(id),
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 customer_id UUID NOT NULL REFERENCES cat_counterparties(id),
 payer_id UUID REFERENCES cat_counterparties(id),
 contract_id UUID REFERENCES cat_contracts(id),
 warehouse_id UUID NOT NULL REFERENCES cat_warehouses(id),
 currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 cost_currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 vat_mode TEXT NOT NULL CHECK (vat_mode IN ('included', 'on_top', 'none')),
 total_amount BIGINT NOT NULL DEFAULT 0 CHECK (total_amount >= 0),
 debt_amount BIGINT NOT NULL DEFAULT 0 CHECK (debt_amount >= 0),
 refund_amount BIGINT NOT NULL DEFAULT 0 CHECK (refund_amount >= 0),
 created_by UUID,
 updated_by UUID,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE doc_sales_returns IS 'Возврат от покупателя: товары расходной накладной, которые вернулись на склад';
CREATE UNIQUE INDEX idx_doc_sales_returns_number ON doc_sales_returns (number)
 WHERE NOT deletion_mark AND number != '';
CREATE INDEX idx_doc_sales_returns_keyset ON doc_sales_returns (date,id);
CREATE INDEX idx_doc_sales_returns_organization ON doc_sales_returns (organization_id);
CREATE INDEX idx_doc_sales_returns_source ON doc_sales_returns (goods_issue_id);
CREATE TRIGGER trg_doc_sales_returns_updated_at BEFORE UPDATE ON doc_sales_returns FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
CREATE TABLE doc_sales_returns__goods (
 line_id UUID PRIMARY KEY,
 document_id UUID NOT NULL REFERENCES doc_sales_returns(id) ON DELETE CASCADE,
 line_no INT NOT NULL,
 source_line INT NOT NULL CHECK (source_line > 0),
 item_id UUID NOT NULL REFERENCES cat_items(id),
 characteristic_id UUID REFERENCES cat_item_characteristics(id),
 series_id UUID REFERENCES cat_item_series(id),
 marking_codes TEXT NOT NULL DEFAULT '',
 unit TEXT NOT NULL DEFAULT '',
 quantity BIGINT NOT NULL CHECK (quantity > 0),
 price BIGINT NOT NULL CHECK (price >= 0),
 amount BIGINT NOT NULL CHECK (amount >= 0),
 vat_rate_id UUID REFERENCES cat_vat_rates(id),
 vat_amount BIGINT NOT NULL CHECK (vat_amount >= 0),
 total BIGINT NOT NULL CHECK (total >= vat_amount),
 bin_id UUID REFERENCES cat_storage_bins(id)
);
CREATE INDEX idx_doc_sales_returns__goods_document ON doc_sales_returns__goods (document_id, line_no);

CREATE TABLE doc_purchase_returns (
 id UUID PRIMARY KEY,
 number TEXT NOT NULL DEFAULT '',
 date TIMESTAMPTZ NOT NULL,
 posted BOOLEAN NOT NULL DEFAULT FALSE,
 posted_version INT NOT NULL DEFAULT 0,
 description TEXT NOT NULL DEFAULT '',
 goods_receipt_id UUID NOT NULL REFERENCES doc_goods_receipts(id),
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 supplier_id UUID NOT NULL REFERENCES cat_counterparties(id),
 contract_id UUID REFERENCES cat_contracts(id),
 warehouse_id UUID NOT NULL REFERENCES cat_warehouses(id),
 currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 cost_currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 vat_mode TEXT NOT NULL CHECK (vat_mode IN ('included', 'on_top', 'none')),
 input_vat TEXT NOT NULL CHECK (input_vat IN ('deduct', 'cost')),
 total_amount BIGINT NOT NULL DEFAULT 0 CHECK (total_amount >= 0),
 debt_amount BIGINT NOT NULL DEFAULT 0 CHECK (debt_amount >= 0),
 refund_amount BIGINT NOT NULL DEFAULT 0 CHECK (refund_amount >= 0),
 created_by UUID,
 updated_by UUID,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE doc_purchase_returns IS 'Возврат поставщику: товары приходной накладной, которые отдали обратно';
CREATE UNIQUE INDEX idx_doc_purchase_returns_number ON doc_purchase_returns (number)
 WHERE NOT deletion_mark AND number != '';
CREATE INDEX idx_doc_purchase_returns_keyset ON doc_purchase_returns (date,id);
CREATE INDEX idx_doc_purchase_returns_organization ON doc_purchase_returns (organization_id);
CREATE INDEX idx_doc_purchase_returns_source ON doc_purchase_returns (goods_receipt_id);
CREATE TRIGGER trg_doc_purchase_returns_updated_at BEFORE UPDATE ON doc_purchase_returns FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
CREATE TABLE doc_purchase_returns__goods (
 line_id UUID PRIMARY KEY,
 document_id UUID NOT NULL REFERENCES doc_purchase_returns(id) ON DELETE CASCADE,
 line_no INT NOT NULL,
 source_line INT NOT NULL CHECK (source_line > 0),
 item_id UUID NOT NULL REFERENCES cat_items(id),
 characteristic_id UUID REFERENCES cat_item_characteristics(id),
 series_id UUID REFERENCES cat_item_series(id),
 marking_codes TEXT NOT NULL DEFAULT '',
 unit TEXT NOT NULL DEFAULT '',
 quantity BIGINT NOT NULL CHECK (quantity > 0),
 price BIGINT NOT NULL CHECK (price >= 0),
 amount BIGINT NOT NULL CHECK (amount >= 0),
 vat_rate_id UUID REFERENCES cat_vat_rates(id),
 vat_amount BIGINT NOT NULL CHECK (vat_amount >= 0),
 total BIGINT NOT NULL CHECK (total >= vat_amount),
 bin_id UUID REFERENCES cat_storage_bins(id)
);
CREATE INDEX idx_doc_purchase_returns__goods_document ON doc_purchase_returns__goods (document_id, line_no);

CREATE TABLE doc_sales_corrections (
 id UUID PRIMARY KEY,
 number TEXT NOT NULL DEFAULT '',
 date TIMESTAMPTZ NOT NULL,
 posted BOOLEAN NOT NULL DEFAULT FALSE,
 posted_version INT NOT NULL DEFAULT 0,
 description TEXT NOT NULL DEFAULT '',
 goods_issue_id UUID NOT NULL REFERENCES doc_goods_issues(id),
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 customer_id UUID NOT NULL REFERENCES cat_counterparties(id),
 payer_id UUID REFERENCES cat_counterparties(id),
 contract_id UUID REFERENCES cat_contracts(id),
 warehouse_id UUID REFERENCES cat_warehouses(id),
 currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 cost_currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 vat_mode TEXT NOT NULL CHECK (vat_mode IN ('included', 'on_top', 'none')),
 total_amount BIGINT NOT NULL DEFAULT 0,
 debt_amount BIGINT NOT NULL DEFAULT 0 CHECK (debt_amount >= 0),
 refund_amount BIGINT NOT NULL DEFAULT 0 CHECK (refund_amount >= 0),
 created_by UUID,
 updated_by UUID,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE doc_sales_corrections IS 'Корректировка реализации: новые количество, цена и НДС строк расходной накладной';
CREATE UNIQUE INDEX idx_doc_sales_corrections_number ON doc_sales_corrections (number)
 WHERE NOT deletion_mark AND number != '';
CREATE INDEX idx_doc_sales_corrections_keyset ON doc_sales_corrections (date,id);
CREATE INDEX idx_doc_sales_corrections_organization ON doc_sales_corrections (organization_id);
CREATE INDEX idx_doc_sales_corrections_source ON doc_sales_corrections (goods_issue_id);
CREATE TRIGGER trg_doc_sales_corrections_updated_at BEFORE UPDATE ON doc_sales_corrections FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
CREATE TABLE doc_sales_corrections__goods (
 line_id UUID PRIMARY KEY,
 document_id UUID NOT NULL REFERENCES doc_sales_corrections(id) ON DELETE CASCADE,
 line_no INT NOT NULL,
 source_line INT NOT NULL CHECK (source_line > 0),
 item_id UUID NOT NULL REFERENCES cat_items(id),
 characteristic_id UUID REFERENCES cat_item_characteristics(id),
 series_id UUID REFERENCES cat_item_series(id),
 marking_codes TEXT NOT NULL DEFAULT '',
 item_kind TEXT NOT NULL CHECK (item_kind IN ('goods', 'service', 'work')),
 unit TEXT NOT NULL DEFAULT '',
 old_quantity BIGINT NOT NULL CHECK (old_quantity >= 0),
 old_price BIGINT NOT NULL CHECK (old_price >= 0),
 old_amount BIGINT NOT NULL CHECK (old_amount >= 0),
 old_vat_rate_id UUID REFERENCES cat_vat_rates(id),
 old_vat_amount BIGINT NOT NULL CHECK (old_vat_amount >= 0),
 old_total BIGINT NOT NULL CHECK (old_total >= old_vat_amount),
 quantity BIGINT NOT NULL CHECK (quantity >= 0 AND quantity <= old_quantity),
 price BIGINT NOT NULL CHECK (price >= 0),
 amount BIGINT NOT NULL CHECK (amount >= 0),
 vat_rate_id UUID REFERENCES cat_vat_rates(id),
 vat_amount BIGINT NOT NULL CHECK (vat_amount >= 0),
 total BIGINT NOT NULL CHECK (total >= vat_amount),
 difference BIGINT NOT NULL CHECK (difference = total - old_total),
 bin_id UUID REFERENCES cat_storage_bins(id)
);
CREATE INDEX idx_doc_sales_corrections__goods_document ON doc_sales_corrections__goods (document_id, line_no);

CREATE TABLE doc_purchase_corrections (
 id UUID PRIMARY KEY,
 number TEXT NOT NULL DEFAULT '',
 date TIMESTAMPTZ NOT NULL,
 posted BOOLEAN NOT NULL DEFAULT FALSE,
 posted_version INT NOT NULL DEFAULT 0,
 description TEXT NOT NULL DEFAULT '',
 goods_receipt_id UUID NOT NULL REFERENCES doc_goods_receipts(id),
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 supplier_id UUID NOT NULL REFERENCES cat_counterparties(id),
 contract_id UUID REFERENCES cat_contracts(id),
 warehouse_id UUID NOT NULL REFERENCES cat_warehouses(id),
 currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 cost_currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 vat_mode TEXT NOT NULL CHECK (vat_mode IN ('included', 'on_top', 'none')),
 input_vat TEXT NOT NULL CHECK (input_vat IN ('deduct', 'cost')),
 total_amount BIGINT NOT NULL DEFAULT 0,
 debt_amount BIGINT NOT NULL DEFAULT 0 CHECK (debt_amount >= 0),
 refund_amount BIGINT NOT NULL DEFAULT 0 CHECK (refund_amount >= 0),
 created_by UUID,
 updated_by UUID,
 deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
 version INT NOT NULL DEFAULT 1,
 attributes JSONB NOT NULL DEFAULT '{}',
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE doc_purchase_corrections IS 'Корректировка поступления: новые количество, цена и НДС строк приходной накладной';
CREATE UNIQUE INDEX idx_doc_purchase_corrections_number ON doc_purchase_corrections (number)
 WHERE NOT deletion_mark AND number != '';
CREATE INDEX idx_doc_purchase_corrections_keyset ON doc_purchase_corrections (date,id);
CREATE INDEX idx_doc_purchase_corrections_organization ON doc_purchase_corrections (organization_id);
CREATE INDEX idx_doc_purchase_corrections_source ON doc_purchase_corrections (goods_receipt_id);
CREATE TRIGGER trg_doc_purchase_corrections_updated_at BEFORE UPDATE ON doc_purchase_corrections FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
CREATE TABLE doc_purchase_corrections__goods (
 line_id UUID PRIMARY KEY,
 document_id UUID NOT NULL REFERENCES doc_purchase_corrections(id) ON DELETE CASCADE,
 line_no INT NOT NULL,
 source_line INT NOT NULL CHECK (source_line > 0),
 item_id UUID NOT NULL REFERENCES cat_items(id),
 characteristic_id UUID REFERENCES cat_item_characteristics(id),
 series_id UUID REFERENCES cat_item_series(id),
 marking_codes TEXT NOT NULL DEFAULT '',
 item_kind TEXT NOT NULL CHECK (item_kind IN ('goods', 'service', 'work')),
 unit TEXT NOT NULL DEFAULT '',
 old_quantity BIGINT NOT NULL CHECK (old_quantity >= 0),
 old_price BIGINT NOT NULL CHECK (old_price >= 0),
 old_amount BIGINT NOT NULL CHECK (old_amount >= 0),
 old_vat_rate_id UUID REFERENCES cat_vat_rates(id),
 old_vat_amount BIGINT NOT NULL CHECK (old_vat_amount >= 0),
 old_total BIGINT NOT NULL CHECK (old_total >= old_vat_amount),
 quantity BIGINT NOT NULL CHECK (quantity >= 0 AND quantity <= old_quantity),
 price BIGINT NOT NULL CHECK (price >= 0),
 amount BIGINT NOT NULL CHECK (amount >= 0),
 vat_rate_id UUID REFERENCES cat_vat_rates(id),
 vat_amount BIGINT NOT NULL CHECK (vat_amount >= 0),
 total BIGINT NOT NULL CHECK (total >= vat_amount),
 difference BIGINT NOT NULL CHECK (difference = total - old_total),
 bin_id UUID REFERENCES cat_storage_bins(id)
);
CREATE INDEX idx_doc_purchase_corrections__goods_document ON doc_purchase_corrections__goods (document_id, line_no);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE doc_purchase_corrections__goods;
DROP TABLE doc_purchase_corrections;
DROP TABLE doc_sales_corrections__goods;
DROP TABLE doc_sales_corrections;
DROP TABLE doc_purchase_returns__goods;
DROP TABLE doc_purchase_returns;
DROP TABLE doc_sales_returns__goods;
DROP TABLE doc_sales_returns;
-- +goose StatementEnd
