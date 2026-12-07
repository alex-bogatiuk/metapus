-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
CREATE TABLE sys_functional_options (
    key        TEXT        PRIMARY KEY CHECK (key ~ '^[a-z][a-z0-9]*(_[a-z0-9]+)*$' AND length(key) <= 64),
    enabled    BOOLEAN     NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by UUID
);
COMMENT ON TABLE sys_functional_options IS 'Функциональные опции тенанта. При отсутствии строки действует значение по умолчанию из конфигурации';
COMMENT ON COLUMN sys_functional_options.key IS 'Ключ опции, объявленный конфигурацией';
COMMENT ON COLUMN sys_functional_options.enabled IS 'Значение, сохранённое тенантом, до учёта зависимостей';
COMMENT ON COLUMN sys_functional_options.updated_at IS 'Время последнего изменения сохранённого значения';
COMMENT ON COLUMN sys_functional_options.updated_by IS 'Пользователь, изменивший значение';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE sys_functional_options;
-- +goose StatementEnd
