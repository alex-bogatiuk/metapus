-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));

-- A tenant's own templates of registered print forms. The built-in templates
-- stay in the binary; a row here replaces one form's page in HTML and PDF,
-- and deleting it brings the built-in page back.
CREATE TABLE sys_print_templates (
    entity_key TEXT NOT NULL CHECK (entity_key <> ''),
    form_name TEXT NOT NULL CHECK (form_name <> ''),
    body TEXT NOT NULL CHECK (octet_length(body) BETWEEN 1 AND 65536),
    version INTEGER NOT NULL CHECK (version > 0),
    updated_by UUID,
    updated_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (entity_key, form_name)
);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE sys_print_templates;
-- +goose StatementEnd
