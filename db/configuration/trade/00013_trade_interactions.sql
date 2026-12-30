-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));

-- One communication profile for the customer itself, plus named people.
CREATE TABLE sys_customer_contacts (
 id uuid PRIMARY KEY,
 organization_id uuid NOT NULL REFERENCES cat_organizations(id),
 customer_id uuid NOT NULL REFERENCES cat_counterparties(id),
 principal boolean NOT NULL,
 name text NOT NULL,
 phone text NOT NULL,
 email text NOT NULL,
 preferred text NOT NULL CHECK (preferred IN ('','phone','email','sms')),
 phone_consent text NOT NULL CHECK (phone_consent IN ('','granted','denied','revoked')),
 email_consent text NOT NULL CHECK (email_consent IN ('','granted','denied','revoked')),
 sms_consent text NOT NULL CHECK (sms_consent IN ('','granted','denied','revoked')),
 version integer NOT NULL CHECK (version>0),
 CHECK (principal = (name='')),
 UNIQUE (organization_id, customer_id, id)
);
CREATE UNIQUE INDEX customer_principal ON sys_customer_contacts(organization_id,customer_id) WHERE principal;

CREATE TABLE sys_customer_events (
 id uuid PRIMARY KEY,
 organization_id uuid NOT NULL REFERENCES cat_organizations(id),
 created_at timestamptz NOT NULL,
 channel text NOT NULL CHECK (channel IN ('phone','meeting','email','sms','chat')),
 caller text NOT NULL,
 phone text NOT NULL,
 email text NOT NULL,
 subject text NOT NULL,
 customer_id uuid REFERENCES cat_counterparties(id),
 contact_id uuid,
 employee_id uuid REFERENCES cat_employees(id),
 goal text NOT NULL,
 due_at timestamptz,
 state text NOT NULL CHECK (state IN ('open','done','refused','cancelled')),
 result text NOT NULL,
 refusal text NOT NULL,
 version integer NOT NULL CHECK (version>0),
 CHECK (contact_id IS NULL OR customer_id IS NOT NULL),
 FOREIGN KEY (organization_id,customer_id,contact_id) REFERENCES sys_customer_contacts(organization_id,customer_id,id),
 CHECK ((state='refused') = (refusal<>'')),
 CHECK (state<>'done' OR result<>''),
 CHECK (state IN ('open','cancelled') OR employee_id IS NOT NULL)
);
CREATE INDEX customer_event_queue ON sys_customer_events(id DESC) WHERE employee_id IS NULL AND state='open';
CREATE INDEX customer_event_history ON sys_customer_events(customer_id,id DESC);

-- Reserve a message identity before writing the event in the same transaction.
CREATE TABLE sys_customer_messages (
 source varchar(120) NOT NULL CHECK (source<>''),
 message_id varchar(300) NOT NULL CHECK (message_id<>''),
 event_id uuid NOT NULL UNIQUE REFERENCES sys_customer_events(id) DEFERRABLE INITIALLY DEFERRED,
 PRIMARY KEY (source,message_id)
);

-- Factual state transitions of customer interactions recorded in the write transaction.
CREATE TABLE sys_customer_event_state_history (
 id uuid PRIMARY KEY,
 event_id uuid NOT NULL REFERENCES sys_customer_events(id) ON DELETE CASCADE,
 state text NOT NULL CHECK (state IN ('open','done','refused','cancelled')),
 previous_state text CHECK (previous_state IS NULL OR previous_state IN ('open','done','refused','cancelled')),
 changed_at timestamptz NOT NULL,
 changed_by uuid
);
CREATE INDEX idx_sys_customer_event_state_history_event ON sys_customer_event_state_history(event_id, changed_at, id);
CREATE INDEX idx_sys_customer_event_state_history_changed_at ON sys_customer_event_state_history(changed_at);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP TABLE sys_customer_event_state_history;
DROP TABLE sys_customer_messages;
DROP TABLE sys_customer_events;
DROP TABLE sys_customer_contacts;
-- +goose StatementEnd
