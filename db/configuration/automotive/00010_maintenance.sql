-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
CREATE TABLE reg_work_norms (
 item_id UUID NOT NULL REFERENCES cat_items(id),
 model_id UUID NOT NULL REFERENCES cat_vehicle_models(id),
 trim_id UUID NOT NULL,
 hours BIGINT NOT NULL CHECK(hours>0),
 PRIMARY KEY (item_id, model_id, trim_id)
);
COMMENT ON TABLE reg_work_norms IS 'Нормы времени работ';

CREATE TABLE reg_work_tariffs (
 period TIMESTAMPTZ NOT NULL,
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 work_class_id UUID NOT NULL REFERENCES cat_work_classes(id),
 currency_id UUID NOT NULL REFERENCES cat_currencies(id),
 repair_kind_id UUID NOT NULL,
 workshop_id UUID NOT NULL,
 price_type_id UUID NOT NULL,
 rate BIGINT NOT NULL CHECK(rate>0),
 PRIMARY KEY (period, organization_id, work_class_id, currency_id, repair_kind_id, workshop_id, price_type_id)
);
COMMENT ON TABLE reg_work_tariffs IS 'Тарифы нормо-часа';

CREATE TABLE reg_maintenance_components (
 source_type TEXT NOT NULL,
 source_id UUID NOT NULL,
 item_id UUID NOT NULL REFERENCES cat_items(id),
 model_id UUID NOT NULL,
 trim_id UUID NOT NULL,
 quantity BIGINT NOT NULL CHECK(quantity>0),
 PRIMARY KEY (source_type, source_id, item_id, model_id, trim_id)
);
COMMENT ON TABLE reg_maintenance_components IS 'Состав ТО и сопутствующие позиции';

CREATE INDEX idx_reg_work_tariffs_slice ON reg_work_tariffs(organization_id, currency_id, work_class_id, period DESC);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE reg_maintenance_components;
DROP TABLE reg_work_tariffs;
DROP TABLE reg_work_norms;
-- +goose StatementEnd
