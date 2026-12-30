-- Closing tax documents (R04): invoices (Счёт-фактура / УПД), correction
-- documents (Корректировочный СФ / УКД), immutable issued revisions with XML
-- payloads (FNS 5.03 / 5.02) and EDO transmission lifecycle & audit log.
--
-- Tax documents do not post movements to stock, sales, cost or settlement
-- registers: they formalize already posted shipments, closed work orders and
-- S01 sales returns/corrections without duplicating revenue or debt.

-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));

-- Organization closing-document and EDO settings (1:1 extension of cat_organizations).
CREATE TABLE cat_organizations__trade (
    id UUID PRIMARY KEY REFERENCES cat_organizations(id) ON DELETE CASCADE,
    edo_account_id UUID REFERENCES cat_integration_accounts(id),
    edo_participant_id TEXT NOT NULL DEFAULT '',
    ogrnip_date DATE,
    default_closing_function TEXT NOT NULL DEFAULT ''
        CHECK (default_closing_function IN ('', 'sf', 'upd_1', 'upd_2')),
    auto_issue_on_work_order_close BOOLEAN NOT NULL DEFAULT FALSE
);
COMMENT ON TABLE cat_organizations__trade IS 'Настройки закрывающих документов и ЭДО организации (trade)';
CREATE INDEX idx_cat_organizations__trade_edo_account ON cat_organizations__trade (edo_account_id)
    WHERE edo_account_id IS NOT NULL;

-- Counterparty EDO and sole-trader requisites (1:1 extension of cat_counterparties).
CREATE TABLE cat_counterparties__trade (
    id UUID PRIMARY KEY REFERENCES cat_counterparties(id) ON DELETE CASCADE,
    edo_participant_id TEXT NOT NULL DEFAULT '',
    ogrnip_date DATE
);
COMMENT ON TABLE cat_counterparties__trade IS 'Реквизиты ЭДО и дата ОГРНИП контрагента (trade)';

-- Primary tax documents: Счёт-фактура (СЧФ), УПД статус 1 (СЧФДОП), УПД статус 2 (ДОП).
CREATE TABLE doc_tax_invoices (
    id UUID PRIMARY KEY,
    number TEXT NOT NULL DEFAULT '',
    date TIMESTAMPTZ NOT NULL,
    posted BOOLEAN NOT NULL DEFAULT FALSE,
    posted_version INT NOT NULL DEFAULT 0,
    description TEXT NOT NULL DEFAULT '',
    basis_type TEXT NOT NULL CHECK (basis_type IN ('GoodsIssue', 'WorkOrder')),
    basis_id UUID NOT NULL,
    doc_function TEXT NOT NULL CHECK (doc_function IN ('sf', 'upd_1', 'upd_2')),
    organization_id UUID NOT NULL REFERENCES cat_organizations(id),
    customer_id UUID NOT NULL REFERENCES cat_counterparties(id),
    payer_id UUID REFERENCES cat_counterparties(id),
    contract_id UUID REFERENCES cat_contracts(id),
    shipper_id UUID REFERENCES cat_counterparties(id),
    consignee_id UUID REFERENCES cat_counterparties(id),
    currency_id UUID NOT NULL REFERENCES cat_currencies(id),
    vat_mode TEXT NOT NULL CHECK (vat_mode IN ('included', 'on_top', 'none')),
    payment_doc_ref TEXT NOT NULL DEFAULT '',
    advance_invoice_ref TEXT NOT NULL DEFAULT '',
    state_contract_id TEXT NOT NULL DEFAULT '',
    revision_no INT NOT NULL DEFAULT 0 CHECK (revision_no >= 0),
    correction_date TIMESTAMPTZ,
    correction_reason TEXT NOT NULL DEFAULT '',
    source_hash TEXT NOT NULL DEFAULT '',
    amount_without_vat BIGINT NOT NULL DEFAULT 0 CHECK (amount_without_vat >= 0),
    vat_amount BIGINT NOT NULL DEFAULT 0 CHECK (vat_amount >= 0),
    total_amount BIGINT NOT NULL DEFAULT 0 CHECK (total_amount >= 0),
    edo_status TEXT NOT NULL DEFAULT 'draft'
        CHECK (edo_status IN ('draft', 'ready', 'prepared', 'signature_required', 'sending', 'unknown', 'sent', 'delivered', 'accepted', 'clarification_requested', 'rejected', 'error')),
    created_by UUID,
    updated_by UUID,
    deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
    version INT NOT NULL DEFAULT 1,
    attributes JSONB NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((revision_no = 0 AND correction_date IS NULL) OR (revision_no > 0 AND correction_date IS NOT NULL))
);
COMMENT ON TABLE doc_tax_invoices IS 'Счета-фактуры и универсальные передаточные документы (УПД) по отгрузкам и закрытым заказ-нарядам';
CREATE UNIQUE INDEX idx_doc_tax_invoices_number ON doc_tax_invoices (number)
    WHERE NOT deletion_mark AND number != '';
-- Guarantees at most one active closing set per source shipment or work order.
CREATE UNIQUE INDEX idx_doc_tax_invoices_unique_basis ON doc_tax_invoices (basis_type, basis_id)
    WHERE NOT deletion_mark;
CREATE INDEX idx_doc_tax_invoices_keyset ON doc_tax_invoices (date, id);
CREATE INDEX idx_doc_tax_invoices_organization ON doc_tax_invoices (organization_id);
CREATE INDEX idx_doc_tax_invoices_basis ON doc_tax_invoices (basis_type, basis_id);
CREATE TRIGGER trg_doc_tax_invoices_updated_at BEFORE UPDATE ON doc_tax_invoices
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TABLE doc_tax_invoices__lines (
    line_id UUID PRIMARY KEY,
    document_id UUID NOT NULL REFERENCES doc_tax_invoices(id) ON DELETE CASCADE,
    line_no INT NOT NULL,
    source_kind TEXT NOT NULL CHECK (source_kind IN ('goods', 'service', 'work')),
    source_line_no INT NOT NULL CHECK (source_line_no > 0),
    item_id UUID NOT NULL REFERENCES cat_items(id),
    item_name TEXT NOT NULL,
    unit TEXT NOT NULL DEFAULT '',
    okei_code TEXT NOT NULL DEFAULT '',
    quantity BIGINT NOT NULL CHECK (quantity > 0),
    price_without_vat BIGINT NOT NULL CHECK (price_without_vat >= 0),
    amount_without_vat BIGINT NOT NULL CHECK (amount_without_vat >= 0),
    vat_rate_id UUID REFERENCES cat_vat_rates(id),
    vat_rate_label TEXT NOT NULL DEFAULT '',
    vat_amount BIGINT NOT NULL CHECK (vat_amount >= 0),
    total BIGINT NOT NULL CHECK (total >= 0),
    country_code TEXT NOT NULL DEFAULT '',
    customs_decl_no TEXT NOT NULL DEFAULT '',
    marking_kind TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_doc_tax_invoices__lines_document ON doc_tax_invoices__lines (document_id, line_no);

-- Correction tax documents: КСФ (КСЧФ), УКД статус 1 (КСЧФДИС), УКД статус 2 (ДИС).
CREATE TABLE doc_tax_corrections (
    id UUID PRIMARY KEY,
    number TEXT NOT NULL DEFAULT '',
    date TIMESTAMPTZ NOT NULL,
    posted BOOLEAN NOT NULL DEFAULT FALSE,
    posted_version INT NOT NULL DEFAULT 0,
    description TEXT NOT NULL DEFAULT '',
    basis_type TEXT NOT NULL CHECK (basis_type IN ('SalesCorrection', 'SalesReturn')),
    basis_id UUID NOT NULL,
    tax_invoice_id UUID NOT NULL REFERENCES doc_tax_invoices(id),
    previous_correction_id UUID REFERENCES doc_tax_corrections(id),
    doc_function TEXT NOT NULL CHECK (doc_function IN ('ksf', 'ukd_1', 'ukd_2')),
    organization_id UUID NOT NULL REFERENCES cat_organizations(id),
    customer_id UUID NOT NULL REFERENCES cat_counterparties(id),
    payer_id UUID REFERENCES cat_counterparties(id),
    contract_id UUID REFERENCES cat_contracts(id),
    currency_id UUID NOT NULL REFERENCES cat_currencies(id),
    vat_mode TEXT NOT NULL CHECK (vat_mode IN ('included', 'on_top', 'none')),
    revision_no INT NOT NULL DEFAULT 0 CHECK (revision_no >= 0),
    correction_date TIMESTAMPTZ,
    correction_reason TEXT NOT NULL DEFAULT '',
    source_hash TEXT NOT NULL DEFAULT '',
    increase_without_vat BIGINT NOT NULL DEFAULT 0 CHECK (increase_without_vat >= 0),
    increase_vat BIGINT NOT NULL DEFAULT 0 CHECK (increase_vat >= 0),
    increase_total BIGINT NOT NULL DEFAULT 0 CHECK (increase_total >= 0),
    decrease_without_vat BIGINT NOT NULL DEFAULT 0 CHECK (decrease_without_vat >= 0),
    decrease_vat BIGINT NOT NULL DEFAULT 0 CHECK (decrease_vat >= 0),
    decrease_total BIGINT NOT NULL DEFAULT 0 CHECK (decrease_total >= 0),
    edo_status TEXT NOT NULL DEFAULT 'draft'
        CHECK (edo_status IN ('draft', 'ready', 'prepared', 'signature_required', 'sending', 'unknown', 'sent', 'delivered', 'accepted', 'clarification_requested', 'rejected', 'error')),
    created_by UUID,
    updated_by UUID,
    deletion_mark BOOLEAN NOT NULL DEFAULT FALSE,
    version INT NOT NULL DEFAULT 1,
    attributes JSONB NOT NULL DEFAULT '{}',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK ((revision_no = 0 AND correction_date IS NULL) OR (revision_no > 0 AND correction_date IS NOT NULL))
);
COMMENT ON TABLE doc_tax_corrections IS 'Корректировочные счета-фактуры (КСФ) и универсальные корректировочные документы (УКД) по возвратам и корректировкам реализации';
CREATE UNIQUE INDEX idx_doc_tax_corrections_number ON doc_tax_corrections (number)
    WHERE NOT deletion_mark AND number != '';
CREATE UNIQUE INDEX idx_doc_tax_corrections_unique_basis ON doc_tax_corrections (basis_type, basis_id)
    WHERE NOT deletion_mark;
CREATE INDEX idx_doc_tax_corrections_keyset ON doc_tax_corrections (date, id);
CREATE INDEX idx_doc_tax_corrections_organization ON doc_tax_corrections (organization_id);
CREATE INDEX idx_doc_tax_corrections_basis ON doc_tax_corrections (basis_type, basis_id);
CREATE INDEX idx_doc_tax_corrections_invoice ON doc_tax_corrections (tax_invoice_id);
CREATE TRIGGER trg_doc_tax_corrections_updated_at BEFORE UPDATE ON doc_tax_corrections
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TABLE doc_tax_corrections__lines (
    line_id UUID PRIMARY KEY,
    document_id UUID NOT NULL REFERENCES doc_tax_corrections(id) ON DELETE CASCADE,
    line_no INT NOT NULL,
    original_line_no INT NOT NULL CHECK (original_line_no > 0),
    item_id UUID NOT NULL REFERENCES cat_items(id),
    item_name TEXT NOT NULL,
    unit TEXT NOT NULL DEFAULT '',
    okei_code TEXT NOT NULL DEFAULT '',
    old_quantity BIGINT NOT NULL CHECK (old_quantity >= 0),
    new_quantity BIGINT NOT NULL CHECK (new_quantity >= 0),
    old_price_without_vat BIGINT NOT NULL CHECK (old_price_without_vat >= 0),
    new_price_without_vat BIGINT NOT NULL CHECK (new_price_without_vat >= 0),
    old_amount_without_vat BIGINT NOT NULL CHECK (old_amount_without_vat >= 0),
    new_amount_without_vat BIGINT NOT NULL CHECK (new_amount_without_vat >= 0),
    old_vat_rate_id UUID REFERENCES cat_vat_rates(id),
    old_vat_rate_label TEXT NOT NULL DEFAULT '',
    new_vat_rate_id UUID REFERENCES cat_vat_rates(id),
    new_vat_rate_label TEXT NOT NULL DEFAULT '',
    old_vat_amount BIGINT NOT NULL CHECK (old_vat_amount >= 0),
    new_vat_amount BIGINT NOT NULL CHECK (new_vat_amount >= 0),
    old_total BIGINT NOT NULL CHECK (old_total >= 0),
    new_total BIGINT NOT NULL CHECK (new_total >= 0),
    increase_without_vat BIGINT NOT NULL DEFAULT 0 CHECK (increase_without_vat >= 0),
    increase_vat BIGINT NOT NULL DEFAULT 0 CHECK (increase_vat >= 0),
    increase_total BIGINT NOT NULL DEFAULT 0 CHECK (increase_total >= 0),
    decrease_without_vat BIGINT NOT NULL DEFAULT 0 CHECK (decrease_without_vat >= 0),
    decrease_vat BIGINT NOT NULL DEFAULT 0 CHECK (decrease_vat >= 0),
    decrease_total BIGINT NOT NULL DEFAULT 0 CHECK (decrease_total >= 0)
);
CREATE INDEX idx_doc_tax_corrections__lines_document ON doc_tax_corrections__lines (document_id, line_no);

-- Immutable append-only issued revisions (original = 0, corrections = 1, 2, ...).
-- Keeps the exact legal snapshot and validated Windows-1251 FNS XML even after
-- organizations, counterparties, items or prices are later edited.
CREATE TABLE sys_trade_tax_revisions (
    id UUID PRIMARY KEY,
    doc_kind TEXT NOT NULL CHECK (doc_kind IN ('tax_invoice', 'tax_correction')),
    document_id UUID NOT NULL,
    revision_no INT NOT NULL CHECK (revision_no >= 0),
    revision_date TIMESTAMPTZ NOT NULL,
    doc_function TEXT NOT NULL CHECK (doc_function IN ('sf', 'upd_1', 'upd_2', 'ksf', 'ukd_1', 'ukd_2')),
    reason TEXT NOT NULL DEFAULT '',
    snapshot_json JSONB NOT NULL,
    snapshot_sha256 TEXT NOT NULL,
    xml_format TEXT NOT NULL CHECK (xml_format IN ('5.03', '5.02')),
    xml_file_id TEXT NOT NULL,
    xml_bytes BYTEA NOT NULL,
    xml_sha256 TEXT NOT NULL,
    issued_by UUID NOT NULL,
    issued_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (doc_kind, document_id, revision_no)
);
COMMENT ON TABLE sys_trade_tax_revisions IS 'Неизменяемые редакции выданных СФ/УПД/КСФ/УКД со снимком реквизитов и XML ФНС';
CREATE INDEX idx_sys_trade_tax_revisions_doc ON sys_trade_tax_revisions (doc_kind, document_id, revision_no);

CREATE FUNCTION trade_forbid_closing_mutation() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'immutable closing document record cannot be modified or deleted';
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_sys_trade_tax_revisions_immutable
    BEFORE UPDATE OR DELETE ON sys_trade_tax_revisions
    FOR EACH ROW EXECUTE FUNCTION trade_forbid_closing_mutation();

-- One EDO transmission per issued revision: prevents duplicate sends of the same revision.
CREATE TABLE sys_trade_edo_transmissions (
    id UUID PRIMARY KEY,
    revision_id UUID NOT NULL UNIQUE REFERENCES sys_trade_tax_revisions(id),
    doc_kind TEXT NOT NULL CHECK (doc_kind IN ('tax_invoice', 'tax_correction')),
    document_id UUID NOT NULL,
    revision_no INT NOT NULL CHECK (revision_no >= 0),
    organization_id UUID NOT NULL REFERENCES cat_organizations(id),
    account_id UUID NOT NULL REFERENCES cat_integration_accounts(id),
    provider TEXT NOT NULL,
    sender_edo_id TEXT NOT NULL,
    recipient_edo_id TEXT NOT NULL,
    client_message_id UUID NOT NULL UNIQUE,
    operator_message_id TEXT,
    operator_entity_id TEXT,
    state TEXT NOT NULL
        CHECK (state IN ('prepared', 'signature_required', 'sending', 'unknown', 'sent', 'delivered', 'accepted', 'clarification_requested', 'rejected', 'error')),
    signing_mode TEXT NOT NULL
        CHECK (signing_mode IN ('none', 'external_detached', 'staging_test_signature')),
    signature_sha256 TEXT NOT NULL DEFAULT '',
    signature_bytes BYTEA,
    last_error TEXT NOT NULL DEFAULT '',
    clarification_text TEXT NOT NULL DEFAULT '',
    attempt_count INT NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    version INT NOT NULL DEFAULT 1,
    created_by UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (doc_kind, document_id, revision_no)
);
COMMENT ON TABLE sys_trade_edo_transmissions IS 'Состояние передачи конкретной редакции закрывающего документа через оператора ЭДО';
CREATE INDEX idx_sys_trade_edo_transmissions_doc ON sys_trade_edo_transmissions (doc_kind, document_id, revision_no);
CREATE INDEX idx_sys_trade_edo_transmissions_org ON sys_trade_edo_transmissions (organization_id, state);
CREATE TRIGGER trg_sys_trade_edo_transmissions_updated_at BEFORE UPDATE ON sys_trade_edo_transmissions
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

-- Append-only EDO exchange event log with external event deduplication.
CREATE TABLE sys_trade_edo_events (
    id UUID PRIMARY KEY,
    transmission_id UUID NOT NULL REFERENCES sys_trade_edo_transmissions(id),
    event_type TEXT NOT NULL,
    external_event_id TEXT,
    state_before TEXT NOT NULL DEFAULT '',
    state_after TEXT NOT NULL DEFAULT '',
    message TEXT NOT NULL DEFAULT '',
    actor_id UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE sys_trade_edo_events IS 'Неизменяемая история событий ЭДО с дедупликацией по идентификатору события оператора';
CREATE INDEX idx_sys_trade_edo_events_tx ON sys_trade_edo_events (transmission_id, created_at, id);
CREATE UNIQUE INDEX idx_sys_trade_edo_events_dedup ON sys_trade_edo_events (transmission_id, external_event_id)
    WHERE external_event_id IS NOT NULL;
CREATE TRIGGER trg_sys_trade_edo_events_immutable
    BEFORE UPDATE OR DELETE ON sys_trade_edo_events
    FOR EACH ROW EXECUTE FUNCTION trade_forbid_closing_mutation();
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE sys_trade_edo_events;
DROP TABLE sys_trade_edo_transmissions;
DROP TABLE sys_trade_tax_revisions;
DROP FUNCTION trade_forbid_closing_mutation();
DROP TABLE doc_tax_corrections__lines;
DROP TABLE doc_tax_corrections;
DROP TABLE doc_tax_invoices__lines;
DROP TABLE doc_tax_invoices;
DROP TABLE cat_counterparties__trade;
DROP TABLE cat_organizations__trade;
-- +goose StatementEnd
