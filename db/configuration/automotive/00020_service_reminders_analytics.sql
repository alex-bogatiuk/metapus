-- +goose Up
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));

CREATE TABLE automotive_reminder_rules (
 id UUID PRIMARY KEY,
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 kind TEXT NOT NULL CHECK (kind IN ('visit', 'next_service', 'deferred_work')),
 name TEXT NOT NULL CHECK (name <> ''),
 enabled BOOLEAN NOT NULL DEFAULT TRUE,
 time_zone TEXT NOT NULL DEFAULT '',
 lead_hours INT NOT NULL DEFAULT 24 CHECK (lead_hours >= 0 AND lead_hours <= 720),
 min_lead_minutes INT NOT NULL DEFAULT 0 CHECK (min_lead_minutes >= 0 AND min_lead_minutes <= 1440),
 lead_days INT NOT NULL DEFAULT 14 CHECK (lead_days >= 0 AND lead_days <= 365),
 lead_mileage_km INT NOT NULL DEFAULT 500 CHECK (lead_mileage_km >= 0 AND lead_mileage_km <= 50000),
 trigger_mode TEXT NOT NULL DEFAULT 'either' CHECK (trigger_mode IN ('either', 'date_only', 'mileage_only', 'both')),
 defer_interval_days INT NOT NULL DEFAULT 30 CHECK (defer_interval_days >= 1 AND defer_interval_days <= 365),
 urgent_interval_days INT NOT NULL DEFAULT 7 CHECK (urgent_interval_days >= 1 AND urgent_interval_days <= 365),
 send_hour INT NOT NULL DEFAULT 10 CHECK (send_hour >= 0 AND send_hour <= 23),
 channel TEXT NOT NULL CHECK (channel IN ('email', 'phone', 'sms', 'internal')),
 delivery_mode TEXT NOT NULL CHECK (delivery_mode IN ('internal_task', 'client_email', 'client_email_and_internal')),
 email_account_id UUID,
 allow_fallback_channel BOOLEAN NOT NULL DEFAULT FALSE,
 fallback_channel TEXT NOT NULL DEFAULT '' CHECK (fallback_channel IN ('', 'email', 'phone', 'sms')),
 max_attempts INT NOT NULL DEFAULT 1 CHECK (max_attempts BETWEEN 1 AND 5),
 repeat_every_days INT NOT NULL DEFAULT 7 CHECK (repeat_every_days BETWEEN 0 AND 180),
 max_transport_retries INT NOT NULL DEFAULT 3 CHECK (max_transport_retries BETWEEN 0 AND 10),
 stop_on_booked BOOLEAN NOT NULL DEFAULT TRUE,
 responsible_mode TEXT NOT NULL DEFAULT 'document_advisor' CHECK (responsible_mode IN ('document_advisor', 'fixed_employee', 'organization_managers')),
 responsible_employee_id UUID REFERENCES cat_employees(id),
 responsible_user_id UUID,
 subject_template TEXT NOT NULL DEFAULT '',
 body_template TEXT NOT NULL DEFAULT '',
 version INT NOT NULL DEFAULT 1 CHECK (version > 0),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 created_by UUID,
 updated_by UUID,
 UNIQUE (organization_id, kind, name)
);
COMMENT ON TABLE automotive_reminder_rules IS 'Правила напоминаний автосервиса (визит, следующее ТО, отложенные работы)';
CREATE INDEX idx_automotive_reminder_rules_org ON automotive_reminder_rules (organization_id, kind, enabled);
CREATE TRIGGER trg_automotive_reminder_rules_updated_at BEFORE UPDATE ON automotive_reminder_rules FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TABLE automotive_reminder_tasks (
 id UUID PRIMARY KEY,
 rule_id UUID NOT NULL REFERENCES automotive_reminder_rules(id) ON DELETE CASCADE,
 rule_version INT NOT NULL CHECK (rule_version > 0),
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 kind TEXT NOT NULL CHECK (kind IN ('visit', 'next_service', 'deferred_work')),
 basis_type TEXT NOT NULL CHECK (basis_type IN ('resource_booking', 'vehicle', 'car_recommendation')),
 basis_id UUID NOT NULL,
 cycle_key TEXT NOT NULL CHECK (cycle_key <> ''),
 expected_basis_version INT NOT NULL DEFAULT 0,
 expected_event_at TIMESTAMPTZ,
 trigger_reason TEXT NOT NULL DEFAULT '',
 customer_id UUID REFERENCES cat_counterparties(id),
 contact_id UUID,
 vehicle_id UUID REFERENCES cat_vehicles(id),
 responsible_employee_id UUID REFERENCES cat_employees(id),
 channel TEXT NOT NULL CHECK (channel IN ('email', 'phone', 'sms', 'internal')),
 delivery_mode TEXT NOT NULL CHECK (delivery_mode IN ('internal_task', 'client_email', 'client_email_and_internal')),
 scheduled_for TIMESTAMPTZ NOT NULL,
 status TEXT NOT NULL CHECK (status IN (
  'scheduled', 'claimed', 'sending', 'retry_scheduled',
  'sent', 'task_created', 'completed',
  'blocked_consent', 'blocked_no_client', 'blocked_no_channel', 'blocked_transport',
  'superseded', 'cancelled', 'failed', 'outcome_unknown'
 )),
 reason_code TEXT NOT NULL DEFAULT '',
 reason_message TEXT NOT NULL DEFAULT '',
 recipient_mask TEXT NOT NULL DEFAULT '',
 snapshot_summary TEXT NOT NULL DEFAULT '',
 attempt_no INT NOT NULL DEFAULT 1 CHECK (attempt_no >= 1),
 transport_retries INT NOT NULL DEFAULT 0 CHECK (transport_retries >= 0),
 lease_token UUID,
 lease_until TIMESTAMPTZ,
 claimed_by TEXT NOT NULL DEFAULT '',
 dispatched_at TIMESTAMPTZ,
 sent_at TIMESTAMPTZ,
 resolved_at TIMESTAMPTZ,
 version INT NOT NULL DEFAULT 1 CHECK (version > 0),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE automotive_reminder_tasks IS 'Очередь и состояние задач напоминаний автосервиса';
CREATE UNIQUE INDEX ux_automotive_reminder_tasks_cycle
 ON automotive_reminder_tasks (rule_id, basis_type, basis_id, cycle_key, attempt_no)
 WHERE status NOT IN ('superseded', 'cancelled');
CREATE INDEX idx_automotive_reminder_tasks_due
 ON automotive_reminder_tasks (scheduled_for, id)
 WHERE status IN ('scheduled', 'retry_scheduled');
CREATE INDEX idx_automotive_reminder_tasks_lease
 ON automotive_reminder_tasks (lease_until)
 WHERE status IN ('claimed', 'sending');
CREATE INDEX idx_automotive_reminder_tasks_basis
 ON automotive_reminder_tasks (basis_type, basis_id, status);
CREATE INDEX idx_automotive_reminder_tasks_org_status
 ON automotive_reminder_tasks (organization_id, status, scheduled_for DESC, id DESC);
CREATE INDEX idx_automotive_reminder_tasks_customer
 ON automotive_reminder_tasks (customer_id, scheduled_for DESC)
 WHERE customer_id IS NOT NULL;
CREATE INDEX idx_automotive_reminder_tasks_vehicle
 ON automotive_reminder_tasks (vehicle_id, scheduled_for DESC)
 WHERE vehicle_id IS NOT NULL;
CREATE TRIGGER trg_automotive_reminder_tasks_updated_at BEFORE UPDATE ON automotive_reminder_tasks FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

CREATE TABLE automotive_reminder_attempts (
 id UUID PRIMARY KEY,
 task_id UUID NOT NULL REFERENCES automotive_reminder_tasks(id) ON DELETE CASCADE,
 organization_id UUID NOT NULL REFERENCES cat_organizations(id),
 attempt_seq INT NOT NULL CHECK (attempt_seq > 0),
 channel TEXT NOT NULL,
 transport TEXT NOT NULL CHECK (transport IN ('smtp_email', 'internal_notification', 'none')),
 status TEXT NOT NULL CHECK (status IN ('sending', 'sent', 'task_created', 'blocked', 'cancelled', 'failed_before_send', 'outcome_unknown', 'completed')),
 reason_code TEXT NOT NULL DEFAULT '',
 reason_message TEXT NOT NULL DEFAULT '',
 recipient_mask TEXT NOT NULL DEFAULT '',
 email_account_id UUID,
 started_at TIMESTAMPTZ NOT NULL,
 finished_at TIMESTAMPTZ,
 actor_id UUID,
 UNIQUE (task_id, attempt_seq)
);
COMMENT ON TABLE automotive_reminder_attempts IS 'Журнал попыток доставки и обработки напоминаний автосервиса';
CREATE INDEX idx_automotive_reminder_attempts_org_time
 ON automotive_reminder_attempts (organization_id, started_at DESC, id DESC);
CREATE INDEX idx_automotive_reminder_attempts_task
 ON automotive_reminder_attempts (task_id, attempt_seq DESC);

CREATE TABLE automotive_vehicle_service_cycles (
 id UUID PRIMARY KEY,
 vehicle_id UUID NOT NULL REFERENCES cat_vehicles(id) ON DELETE CASCADE,
 work_order_id UUID UNIQUE REFERENCES doc_work_orders(id) ON DELETE SET NULL,
 completed_at TIMESTAMPTZ NOT NULL,
 completed_mileage_km INT NOT NULL DEFAULT 0 CHECK (completed_mileage_km >= 0),
 closed_target_date DATE,
 closed_target_mileage_km INT NOT NULL DEFAULT 0 CHECK (closed_target_mileage_km >= 0),
 note TEXT NOT NULL DEFAULT '',
 completed_by UUID,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE automotive_vehicle_service_cycles IS 'Подтверждённые прохождения планового ТО автомобиля';
CREATE INDEX idx_automotive_vehicle_service_cycles_vehicle
 ON automotive_vehicle_service_cycles (vehicle_id, completed_at DESC, id DESC);

CREATE TABLE automotive_recommendation_reminders (
 recommendation_id UUID PRIMARY KEY,
 remind_on DATE,
 note TEXT NOT NULL DEFAULT '',
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 updated_by UUID
);
COMMENT ON TABLE automotive_recommendation_reminders IS 'Дата повторного контакта по отложенной рекомендации автомобиля';

CREATE TABLE automotive_repair_request_state_history (
 id UUID PRIMARY KEY,
 request_id UUID NOT NULL REFERENCES doc_repair_requests(id) ON DELETE CASCADE,
 stage TEXT NOT NULL CHECK (stage IN ('draft', 'estimated', 'agreed', 'deferred', 'declined', 'received')),
 previous_stage TEXT CHECK (previous_stage IS NULL OR previous_stage IN ('draft', 'estimated', 'agreed', 'deferred', 'declined', 'received')),
 changed_at TIMESTAMPTZ NOT NULL,
 changed_by UUID
);
COMMENT ON TABLE automotive_repair_request_state_history IS 'История этапов заявки на ремонт';
CREATE INDEX idx_automotive_rr_state_history_req
 ON automotive_repair_request_state_history (request_id, changed_at, id);
CREATE INDEX idx_automotive_rr_state_history_at
 ON automotive_repair_request_state_history (changed_at);

CREATE TABLE automotive_reminder_runtime (
 singleton BOOLEAN PRIMARY KEY DEFAULT TRUE CHECK (singleton),
 auto_service_enabled BOOLEAN NOT NULL DEFAULT FALSE,
 auto_service_enabled_at TIMESTAMPTZ,
 scheduling_enabled BOOLEAN NOT NULL DEFAULT FALSE,
 scheduling_enabled_at TIMESTAMPTZ,
 updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
COMMENT ON TABLE automotive_reminder_runtime IS 'Границы повторного включения функциональных опций для защиты от залповой отправки устаревших напоминаний';
INSERT INTO automotive_reminder_runtime (singleton) VALUES (TRUE);

-- Analytical query indexes on automotive-owned tables.
CREATE INDEX idx_automotive_rr_lines_declined
 ON doc_repair_requests__lines (decision, decided_at)
 WHERE decision = 'declined';
CREATE INDEX idx_automotive_rec_events_declined_manual
 ON automotive_recommendation_events (state, at)
 WHERE state = 'declined' AND manual = TRUE;
CREATE INDEX idx_automotive_receptions_work_order
 ON automotive_receptions (work_order_id, request_id);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'));
DROP INDEX idx_automotive_receptions_work_order;
DROP INDEX idx_automotive_rec_events_declined_manual;
DROP INDEX idx_automotive_rr_lines_declined;
DROP TABLE automotive_reminder_runtime;
DROP TABLE automotive_repair_request_state_history;
DROP TABLE automotive_recommendation_reminders;
DROP TABLE automotive_vehicle_service_cycles;
DROP TABLE automotive_reminder_attempts;
DROP TABLE automotive_reminder_tasks;
DROP TABLE automotive_reminder_rules;
-- +goose StatementEnd
