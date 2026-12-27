-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
CREATE TABLE reg_vehicle_history (
    period TIMESTAMPTZ NOT NULL,
    vehicle_id UUID NOT NULL,
    proprietor_id UUID NOT NULL,
    plate TEXT NOT NULL,
    mileage BIGINT NOT NULL CHECK (mileage >= 0),
    PRIMARY KEY (period, vehicle_id)
);
COMMENT ON TABLE reg_vehicle_history IS 'История владельцев, госномеров и пробега автомобилей';
COMMENT ON COLUMN reg_vehicle_history.mileage IS 'Пробег (км) в единицах Quantity';
CREATE INDEX idx_reg_vehicle_history_vehicle ON reg_vehicle_history (vehicle_id, period);
CREATE INDEX idx_cat_vehicles_vin_trgm ON cat_vehicles USING gin (vin gin_trgm_ops);
CREATE INDEX idx_cat_vehicles_plate_trgm ON cat_vehicles USING gin (plate gin_trgm_ops);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP INDEX idx_cat_vehicles_plate_trgm;
DROP INDEX idx_cat_vehicles_vin_trgm;
DROP TABLE reg_vehicle_history;
-- +goose StatementEnd
