-- Work suggested for cars: one record for a recommendation, its state derived
-- from the documents that suggest it, offer it to the client and do it.

-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));

CREATE TABLE cat_refusal_reasons (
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
COMMENT ON TABLE cat_refusal_reasons IS 'Причины отказа клиентов от работ';
CREATE UNIQUE INDEX idx_cat_refusal_reasons_code ON cat_refusal_reasons(code) WHERE NOT deletion_mark;
CREATE INDEX idx_cat_refusal_reasons_keyset ON cat_refusal_reasons(name,id);
CREATE TRIGGER trg_cat_refusal_reasons_updated_at BEFORE UPDATE ON cat_refusal_reasons FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
INSERT INTO cat_refusal_reasons(code,name) VALUES ('RF-1','Дорого'),('RF-2','Сделает в другом месте'),('RF-3','Не считает нужным'),('RF-4','Уже сделано'),('RF-5','Продаёт автомобиль');

CREATE TABLE reg_car_recommendations (
 recommendation TEXT NOT NULL,
 vehicle_id UUID NOT NULL,
 vin TEXT NOT NULL,
 state TEXT NOT NULL CHECK (state IN ('actual','offered','agreed','done','declined')),
 source_type TEXT NOT NULL,
 source_id UUID NOT NULL,
 since DATE NOT NULL,
 reason_id UUID NOT NULL,
 item_id UUID NOT NULL,
 description TEXT NOT NULL,
 quantity BIGINT NOT NULL,
 done_quantity BIGINT NOT NULL,
 urgent BOOLEAN NOT NULL,
 document_type TEXT NOT NULL,
 document_id UUID NOT NULL,
 refusal_reason_id UUID NOT NULL,
 comment TEXT NOT NULL,
 PRIMARY KEY (recommendation)
);
COMMENT ON TABLE reg_car_recommendations IS 'Рекомендации автомобилям';
CREATE INDEX idx_reg_car_recommendations_vehicle_id ON reg_car_recommendations (vehicle_id);
CREATE INDEX idx_reg_car_recommendations_vin ON reg_car_recommendations (vin);
CREATE INDEX idx_reg_car_recommendations_document ON reg_car_recommendations (document_id);

-- Which line of which document suggests a recommendation. The link outlives the
-- posting of the document, so a repost finds the same recommendation with its
-- decisions and a repeated suggestion does not make a second one.
CREATE TABLE automotive_recommendation_sources (
 line_id UUID PRIMARY KEY,
 recommendation_id UUID NOT NULL,
 document_type TEXT NOT NULL,
 document_id UUID NOT NULL,
 seen_at TIMESTAMPTZ NOT NULL
);
COMMENT ON TABLE automotive_recommendation_sources IS 'Строки документов, из которых получены рекомендации';
CREATE INDEX idx_automotive_recommendation_sources_recommendation ON automotive_recommendation_sources (recommendation_id);
CREATE INDEX idx_automotive_recommendation_sources_document ON automotive_recommendation_sources (document_id);

-- Changes of the state, never edited. Those an employee made by hand are
-- decisions as well: they count when the state is derived.
CREATE TABLE automotive_recommendation_events (
 id UUID PRIMARY KEY,
 recommendation_id UUID NOT NULL,
 at TIMESTAMPTZ NOT NULL,
 actor UUID,
 manual BOOLEAN NOT NULL,
 state TEXT NOT NULL CHECK (state IN ('actual','offered','agreed','done','declined','withdrawn')),
 done_quantity BIGINT NOT NULL,
 document_type TEXT NOT NULL,
 document_id UUID NOT NULL,
 refusal_reason_id UUID REFERENCES cat_refusal_reasons(id),
 comment TEXT NOT NULL,
 CHECK (state = 'declined' OR refusal_reason_id IS NULL)
);
COMMENT ON TABLE automotive_recommendation_events IS 'История рекомендаций';
CREATE INDEX idx_automotive_recommendation_events_recommendation ON automotive_recommendation_events (recommendation_id, at, id);
CREATE INDEX idx_automotive_recommendation_events_refusal ON automotive_recommendation_events (refusal_reason_id) WHERE refusal_reason_id IS NOT NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE automotive_recommendation_events;
DROP TABLE automotive_recommendation_sources;
DROP TABLE reg_car_recommendations;
DROP TABLE cat_refusal_reasons;
-- +goose StatementEnd
