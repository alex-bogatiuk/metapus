-- Recommendations from posted customer orders. The engine writes records before saving the order.
-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
CREATE TABLE reg_car_recommendations (
    recorder_id UUID NOT NULL,
    recorder_type TEXT NOT NULL,
    vin TEXT NOT NULL,
    recommendation_line_id TEXT NOT NULL,
    item_id UUID NOT NULL,
    description TEXT NOT NULL,
    quantity BIGINT NOT NULL,
    urgent BOOLEAN NOT NULL,
    PRIMARY KEY (vin, recommendation_line_id)
);
COMMENT ON TABLE reg_car_recommendations IS 'Рекомендации автомобилям';
CREATE INDEX idx_reg_car_recommendations_recorder ON reg_car_recommendations (recorder_id);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE reg_car_recommendations;
-- +goose StatementEnd
