-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));

CREATE TABLE doc_money_transfers (
    id UUID PRIMARY KEY,
    number TEXT NOT NULL DEFAULT '',
    date TIMESTAMPTZ NOT NULL,
    posted BOOLEAN NOT NULL DEFAULT FALSE,
    posted_version INT NOT NULL DEFAULT 0,
    description TEXT NOT NULL DEFAULT '',
    organization_id UUID NOT NULL REFERENCES cat_organizations(id),
    from_account_type TEXT NOT NULL CHECK (from_account_type IN ('CashDesk', 'BankAccount')),
    from_account_id UUID NOT NULL,
    to_account_type TEXT NOT NULL CHECK (to_account_type IN ('CashDesk', 'BankAccount')),
    to_account_id UUID NOT NULL,
    CHECK (from_account_type <> to_account_type OR from_account_id <> to_account_id),
    currency_id UUID NOT NULL REFERENCES cat_currencies(id),
    amount BIGINT NOT NULL CHECK (amount > 0),
    created_by UUID,
    updated_by UUID,
    deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
    version INT NOT NULL DEFAULT 1,
    attributes JSONB NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE doc_money_transfers IS 'Перемещение денег между кассами и банковскими счетами';
CREATE UNIQUE INDEX idx_doc_money_transfers_number ON doc_money_transfers (number)
    WHERE NOT deletion_mark AND number != '';
CREATE INDEX idx_doc_money_transfers_keyset ON doc_money_transfers (date, id);
CREATE INDEX idx_doc_money_transfers_from ON doc_money_transfers (from_account_type, from_account_id);
CREATE INDEX idx_doc_money_transfers_to ON doc_money_transfers (to_account_type, to_account_id);
CREATE TRIGGER trg_doc_money_transfers_updated_at
    BEFORE UPDATE ON doc_money_transfers
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE doc_money_transfers;
-- +goose StatementEnd
