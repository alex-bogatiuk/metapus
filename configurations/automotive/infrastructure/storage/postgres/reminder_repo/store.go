// Package reminder_repo persists automotive reminder rules, durable task queue,
// immutable attempt audit log, confirmed ТО cycles, recommendation follow-up
// dates and repair-request stage history inside the tenant PostgreSQL database.
package reminder_repo

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/reminder"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

const (
	// _reconcileLockNamespace serializes reconciliation per organization/rule across workers.
	_reconcileLockNamespace int32 = 161601
	// _maintenanceRepairKindID is seeded RK-3 «Техническое обслуживание» (00008_auto_service.sql).
	_maintenanceRepairKindID = "01960000-0000-7000-8000-000000000203"
)

func querier(ctx context.Context) postgres.Querier {
	return postgres.MustGetTxManager(ctx).GetQuerier(ctx)
}

// LockRule takes a transaction-scoped advisory lock for one rule to prevent
// concurrent reconcile workers from racing on the same rule's tasks.
func LockRule(ctx context.Context, ruleID id.ID) error {
	_, err := querier(ctx).Exec(ctx, `SELECT pg_advisory_xact_lock($1, hashtext($2))`, _reconcileLockNamespace, ruleID.String())
	return err
}

// LockBasis takes a transaction-scoped advisory lock for one (basisType, basisID)
// so concurrent document hooks and worker reconciliations serialize cleanly.
func LockBasis(ctx context.Context, basisType reminder.BasisType, basisID id.ID) error {
	_, err := querier(ctx).Exec(ctx, `SELECT pg_advisory_xact_lock($1, hashtext($2))`, _reconcileLockNamespace+1, string(basisType)+":"+basisID.String())
	return err
}

// --- Rules ---

const _ruleCols = `id, organization_id, kind, name, enabled, time_zone,
 lead_hours, min_lead_minutes, lead_days, lead_mileage_km, trigger_mode,
 defer_interval_days, urgent_interval_days, send_hour,
 channel, delivery_mode, email_account_id, allow_fallback_channel, fallback_channel,
 max_attempts, repeat_every_days, max_transport_retries, stop_on_booked,
 responsible_mode, responsible_employee_id, responsible_user_id,
 subject_template, body_template, version, created_at, updated_at, created_by, updated_by`

func ListRules(ctx context.Context, orgID *id.ID, kind *reminder.Kind) ([]reminder.Rule, error) {
	rows, err := querier(ctx).Query(ctx, `SELECT `+_ruleCols+`
		FROM automotive_reminder_rules
		WHERE ($1::uuid IS NULL OR organization_id = $1)
		  AND ($2::text = '' OR kind = $2)
		ORDER BY organization_id, kind, name, id`,
		orgID, stringOrEmpty(kind),
	)
	if err != nil {
		return nil, fmt.Errorf("list reminder rules: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowToStructByName[reminder.Rule])
}

func ListEnabledRules(ctx context.Context, orgID *id.ID, kind *reminder.Kind) ([]reminder.Rule, error) {
	rows, err := querier(ctx).Query(ctx, `SELECT `+_ruleCols+`
		FROM automotive_reminder_rules
		WHERE enabled = TRUE
		  AND ($1::uuid IS NULL OR organization_id = $1)
		  AND ($2::text = '' OR kind = $2)
		ORDER BY organization_id, kind, id`,
		orgID, stringOrEmpty(kind),
	)
	if err != nil {
		return nil, fmt.Errorf("list enabled reminder rules: %w", err)
	}
	return pgx.CollectRows(rows, pgx.RowToStructByName[reminder.Rule])
}

func GetRule(ctx context.Context, ruleID id.ID) (*reminder.Rule, error) {
	rows, err := querier(ctx).Query(ctx, `SELECT `+_ruleCols+` FROM automotive_reminder_rules WHERE id = $1`, ruleID)
	if err != nil {
		return nil, fmt.Errorf("get reminder rule: %w", err)
	}
	r, err := pgx.CollectOneRow(rows, pgx.RowToStructByName[reminder.Rule])
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperror.NewNotFound("Правило напоминания", ruleID.String())
	}
	if err != nil {
		return nil, fmt.Errorf("scan reminder rule: %w", err)
	}
	return &r, nil
}

func SaveRule(ctx context.Context, r reminder.Rule, isNew bool) (*reminder.Rule, error) {
	q := querier(ctx)
	var (
		rows pgx.Rows
		err  error
	)
	if isNew {
		rows, err = q.Query(ctx, `
			INSERT INTO automotive_reminder_rules (
				id, organization_id, kind, name, enabled, time_zone,
				lead_hours, min_lead_minutes, lead_days, lead_mileage_km, trigger_mode,
				defer_interval_days, urgent_interval_days, send_hour,
				channel, delivery_mode, email_account_id, allow_fallback_channel, fallback_channel,
				max_attempts, repeat_every_days, max_transport_retries, stop_on_booked,
				responsible_mode, responsible_employee_id, responsible_user_id,
				subject_template, body_template, version, created_by, updated_by
			) VALUES (
				$1,$2,$3,$4,$5,$6,
				$7,$8,$9,$10,$11,
				$12,$13,$14,
				$15,$16,$17,$18,$19,
				$20,$21,$22,$23,
				$24,$25,$26,
				$27,$28,1,$29,$30
			) RETURNING `+_ruleCols,
			r.ID, r.OrganizationID, r.Kind, r.Name, r.Enabled, r.TimeZone,
			r.LeadHours, r.MinLeadMinutes, r.LeadDays, r.LeadMileageKm, r.TriggerMode,
			r.DeferIntervalDays, r.UrgentIntervalDays, r.SendHour,
			r.Channel, r.DeliveryMode, r.EmailAccountID, r.AllowFallbackChannel, r.FallbackChannel,
			r.MaxAttempts, r.RepeatEveryDays, r.MaxTransportRetries, r.StopOnBooked,
			r.ResponsibleMode, r.ResponsibleEmployeeID, r.ResponsibleUserID,
			r.SubjectTemplate, r.BodyTemplate, r.CreatedBy, r.UpdatedBy,
		)
	} else {
		rows, err = q.Query(ctx, `
			UPDATE automotive_reminder_rules SET
				name = $2, enabled = $3, time_zone = $4,
				lead_hours = $5, min_lead_minutes = $6, lead_days = $7, lead_mileage_km = $8, trigger_mode = $9,
				defer_interval_days = $10, urgent_interval_days = $11, send_hour = $12,
				channel = $13, delivery_mode = $14, email_account_id = $15, allow_fallback_channel = $16, fallback_channel = $17,
				max_attempts = $18, repeat_every_days = $19, max_transport_retries = $20, stop_on_booked = $21,
				responsible_mode = $22, responsible_employee_id = $23, responsible_user_id = $24,
				subject_template = $25, body_template = $26, updated_by = $27,
				version = version + 1
			WHERE id = $1 AND version = $28
			RETURNING `+_ruleCols,
			r.ID, r.Name, r.Enabled, r.TimeZone,
			r.LeadHours, r.MinLeadMinutes, r.LeadDays, r.LeadMileageKm, r.TriggerMode,
			r.DeferIntervalDays, r.UrgentIntervalDays, r.SendHour,
			r.Channel, r.DeliveryMode, r.EmailAccountID, r.AllowFallbackChannel, r.FallbackChannel,
			r.MaxAttempts, r.RepeatEveryDays, r.MaxTransportRetries, r.StopOnBooked,
			r.ResponsibleMode, r.ResponsibleEmployeeID, r.ResponsibleUserID,
			r.SubjectTemplate, r.BodyTemplate, r.UpdatedBy, r.Version,
		)
	}
	if err != nil {
		if postgres.IsUniqueViolation(err) {
			return nil, apperror.NewValidation("Правило с таким названием для этой организации и вида уже существует").WithDetail("field", "name")
		}
		return nil, fmt.Errorf("save reminder rule: %w", err)
	}
	saved, err := pgx.CollectOneRow(rows, pgx.RowToStructByName[reminder.Rule])
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperror.NewConcurrentModification("Правило напоминания", r.ID)
	}
	if err != nil {
		if postgres.IsUniqueViolation(err) {
			return nil, apperror.NewValidation("Правило с таким названием для этой организации и вида уже существует").WithDetail("field", "name")
		}
		return nil, fmt.Errorf("scan saved reminder rule: %w", err)
	}
	return &saved, nil
}

// --- Tasks ---

const _taskCols = `id, rule_id, rule_version, organization_id, kind, basis_type, basis_id,
 cycle_key, expected_basis_version, expected_event_at, trigger_reason,
 customer_id, contact_id, vehicle_id, responsible_employee_id,
 channel, delivery_mode, scheduled_for, status, reason_code, reason_message,
 recipient_mask, snapshot_summary, attempt_no, transport_retries,
 lease_token, lease_until, claimed_by, dispatched_at, sent_at, resolved_at,
 version, created_at, updated_at`

type TaskFilter struct {
	OrganizationID        *id.ID
	Kind                  reminder.Kind
	Status                reminder.TaskStatus
	CustomerID            *id.ID
	VehicleID             *id.ID
	BasisType             reminder.BasisType
	BasisID               *id.ID
	ResponsibleEmployeeID *id.ID
	From                  *time.Time
	To                    *time.Time
	OverdueOnly           bool
	Now                   time.Time
	Limit                 int
	Offset                int
}

func ListTasks(ctx context.Context, f TaskFilter) ([]reminder.Task, int, error) {
	limit := f.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	offset := max(f.Offset, 0)
	now := f.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}

	var total int
	err := querier(ctx).QueryRow(ctx, `
		SELECT COUNT(*)
		FROM automotive_reminder_tasks
		WHERE ($1::uuid IS NULL OR organization_id = $1)
		  AND ($2::text = '' OR kind = $2)
		  AND ($3::text = '' OR status = $3)
		  AND ($4::uuid IS NULL OR customer_id = $4)
		  AND ($5::uuid IS NULL OR vehicle_id = $5)
		  AND ($6::text = '' OR basis_type = $6)
		  AND ($7::uuid IS NULL OR basis_id = $7)
		  AND ($8::uuid IS NULL OR responsible_employee_id = $8)
		  AND ($9::timestamptz IS NULL OR scheduled_for >= $9)
		  AND ($10::timestamptz IS NULL OR scheduled_for < $10)
		  AND (NOT $11::bool OR (status IN ('scheduled', 'retry_scheduled', 'task_created') AND scheduled_for < $12))`,
		f.OrganizationID, string(f.Kind), string(f.Status),
		f.CustomerID, f.VehicleID, string(f.BasisType), f.BasisID, f.ResponsibleEmployeeID,
		f.From, f.To, f.OverdueOnly, now,
	).Scan(&total)
	if err != nil {
		return nil, 0, fmt.Errorf("count reminder tasks: %w", err)
	}

	rows, err := querier(ctx).Query(ctx, `SELECT `+_taskCols+`
		FROM automotive_reminder_tasks
		WHERE ($1::uuid IS NULL OR organization_id = $1)
		  AND ($2::text = '' OR kind = $2)
		  AND ($3::text = '' OR status = $3)
		  AND ($4::uuid IS NULL OR customer_id = $4)
		  AND ($5::uuid IS NULL OR vehicle_id = $5)
		  AND ($6::text = '' OR basis_type = $6)
		  AND ($7::uuid IS NULL OR basis_id = $7)
		  AND ($8::uuid IS NULL OR responsible_employee_id = $8)
		  AND ($9::timestamptz IS NULL OR scheduled_for >= $9)
		  AND ($10::timestamptz IS NULL OR scheduled_for < $10)
		  AND (NOT $11::bool OR (status IN ('scheduled', 'retry_scheduled', 'task_created') AND scheduled_for < $12))
		ORDER BY scheduled_for DESC, id DESC
		LIMIT $13 OFFSET $14`,
		f.OrganizationID, string(f.Kind), string(f.Status),
		f.CustomerID, f.VehicleID, string(f.BasisType), f.BasisID, f.ResponsibleEmployeeID,
		f.From, f.To, f.OverdueOnly, now, limit, offset,
	)
	if err != nil {
		return nil, 0, fmt.Errorf("list reminder tasks: %w", err)
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByName[reminder.Task])
	if err != nil {
		return nil, 0, fmt.Errorf("scan reminder tasks: %w", err)
	}
	return items, total, nil
}

func GetTask(ctx context.Context, taskID id.ID) (*reminder.Task, error) {
	rows, err := querier(ctx).Query(ctx, `SELECT `+_taskCols+` FROM automotive_reminder_tasks WHERE id = $1`, taskID)
	if err != nil {
		return nil, fmt.Errorf("get reminder task: %w", err)
	}
	t, err := pgx.CollectOneRow(rows, pgx.RowToStructByName[reminder.Task])
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperror.NewNotFound("Задача напоминания", taskID.String())
	}
	if err != nil {
		return nil, fmt.Errorf("scan reminder task: %w", err)
	}
	return &t, nil
}

// CancelPendingForBasis transitions all pending (scheduled/retry_scheduled)
// tasks for a basis (optionally scoped to one rule or excluding one cycleKey)
// to cancelled or superseded.
func CancelPendingForBasis(ctx context.Context, basisType reminder.BasisType, basisID id.ID, ruleID *id.ID, keepCycleKey string, targetStatus reminder.TaskStatus, reasonCode, reasonMsg string, now time.Time) (int64, error) {
	tag, err := querier(ctx).Exec(ctx, `
		UPDATE automotive_reminder_tasks
		SET status = $5,
		    reason_code = $6,
		    reason_message = $7,
		    resolved_at = $8,
		    lease_token = NULL,
		    lease_until = NULL,
		    version = version + 1
		WHERE basis_type = $1
		  AND basis_id = $2
		  AND ($3::uuid IS NULL OR rule_id = $3)
		  AND ($4::text = '' OR cycle_key <> $4)
		  AND status IN ('scheduled', 'retry_scheduled', 'blocked_consent', 'blocked_no_client', 'blocked_no_channel')`,
		basisType, basisID, ruleID, keepCycleKey, targetStatus, reasonCode, reasonMsg, now.UTC(),
	)
	if err != nil {
		return 0, fmt.Errorf("cancel pending tasks for basis: %w", err)
	}
	return tag.RowsAffected(), nil
}

// CancelPendingForRule cancels or supersedes all pending tasks of a rule when
// the rule is disabled or modified.
func CancelPendingForRule(ctx context.Context, ruleID id.ID, targetStatus reminder.TaskStatus, reasonCode, reasonMsg string, now time.Time) (int64, error) {
	tag, err := querier(ctx).Exec(ctx, `
		UPDATE automotive_reminder_tasks
		SET status = $2,
		    reason_code = $3,
		    reason_message = $4,
		    resolved_at = $5,
		    lease_token = NULL,
		    lease_until = NULL,
		    version = version + 1
		WHERE rule_id = $1
		  AND status IN ('scheduled', 'retry_scheduled', 'blocked_consent', 'blocked_no_client', 'blocked_no_channel')`,
		ruleID, targetStatus, reasonCode, reasonMsg, now.UTC(),
	)
	if err != nil {
		return 0, fmt.Errorf("cancel pending tasks for rule: %w", err)
	}
	return tag.RowsAffected(), nil
}

// CancelPendingForVehicleOwnerChange cancels pending tasks of a vehicle whose
// customer_id does not match newOwnerID (or all pending tasks if newOwnerID is nil).
func CancelPendingForVehicleOwnerChange(ctx context.Context, vehicleID id.ID, newOwnerID *id.ID, now time.Time) (int64, error) {
	tag, err := querier(ctx).Exec(ctx, `
		UPDATE automotive_reminder_tasks
		SET status = 'cancelled',
		    reason_code = 'owner_changed',
		    reason_message = 'Сменился владелец автомобиля',
		    resolved_at = $3,
		    lease_token = NULL,
		    lease_until = NULL,
		    version = version + 1
		WHERE vehicle_id = $1
		  AND status IN ('scheduled', 'retry_scheduled', 'blocked_consent', 'blocked_no_client', 'blocked_no_channel')
		  AND ($2::uuid IS NULL OR customer_id IS DISTINCT FROM $2)`,
		vehicleID, newOwnerID, now.UTC(),
	)
	if err != nil {
		return 0, fmt.Errorf("cancel tasks on owner change: %w", err)
	}
	return tag.RowsAffected(), nil
}

// CancelPendingForOption cancels pending tasks of kinds governed by a disabled
// functional option (e.g. auto_service or resource_scheduling).
func CancelPendingForOption(ctx context.Context, kinds []reminder.Kind, reasonCode, reasonMsg string, now time.Time) (int64, error) {
	if len(kinds) == 0 {
		return 0, nil
	}
	raw := make([]string, len(kinds))
	for i, k := range kinds {
		raw[i] = string(k)
	}
	tag, err := querier(ctx).Exec(ctx, `
		UPDATE automotive_reminder_tasks
		SET status = 'cancelled',
		    reason_code = $2,
		    reason_message = $3,
		    resolved_at = $4,
		    lease_token = NULL,
		    lease_until = NULL,
		    version = version + 1
		WHERE kind = ANY($1)
		  AND status IN ('scheduled', 'retry_scheduled', 'blocked_consent', 'blocked_no_client', 'blocked_no_channel')`,
		raw, reasonCode, reasonMsg, now.UTC(),
	)
	if err != nil {
		return 0, fmt.Errorf("cancel tasks for disabled option: %w", err)
	}
	return tag.RowsAffected(), nil
}

// UpsertPlannedTask ensures at most one active task exists for (rule, basis,
// cycle_key, attempt_no), superseding stale pending tasks of other cycles for
// the same (rule, basis) and keeping already-sent/completed/blocked cycles
// untouched (idempotent across replays and concurrent workers).
func UpsertPlannedTask(ctx context.Context, t reminder.Task, now time.Time) (created bool, err error) {
	if err := LockBasis(ctx, t.BasisType, t.BasisID); err != nil {
		return false, err
	}
	q := querier(ctx)

	// Supersede pending tasks for the same rule+basis that belong to a different cycle/version/time.
	_, err = q.Exec(ctx, `
		UPDATE automotive_reminder_tasks
		SET status = 'superseded',
		    reason_code = 'basis_updated',
		    reason_message = 'Заменено актуальным расчётом напоминания',
		    resolved_at = $5,
		    lease_token = NULL,
		    lease_until = NULL,
		    version = version + 1
		WHERE rule_id = $1
		  AND basis_type = $2
		  AND basis_id = $3
		  AND cycle_key <> $4
		  AND status IN ('scheduled', 'retry_scheduled', 'blocked_consent', 'blocked_no_client', 'blocked_no_channel')`,
		t.RuleID, t.BasisType, t.BasisID, t.CycleKey, now.UTC(),
	)
	if err != nil {
		return false, fmt.Errorf("supersede old cycle tasks: %w", err)
	}

	// Check if a non-cancelled/non-superseded task already exists for this exact cycle & attempt.
	var existingID id.ID
	var existingStatus reminder.TaskStatus
	err = q.QueryRow(ctx, `
		SELECT id, status
		FROM automotive_reminder_tasks
		WHERE rule_id = $1 AND basis_type = $2 AND basis_id = $3 AND cycle_key = $4 AND attempt_no = $5
		  AND status NOT IN ('superseded', 'cancelled')`,
		t.RuleID, t.BasisType, t.BasisID, t.CycleKey, t.AttemptNo,
	).Scan(&existingID, &existingStatus)
	if err == nil {
		// If still pending or blocked before dispatch, refresh metadata and live consent status.
		if existingStatus == reminder.StatusScheduled ||
			existingStatus == reminder.StatusBlockedConsent ||
			existingStatus == reminder.StatusBlockedNoClient ||
			existingStatus == reminder.StatusBlockedNoChannel {
			_, err = q.Exec(ctx, `
				UPDATE automotive_reminder_tasks
				SET rule_version = $2,
				    expected_basis_version = $3,
				    expected_event_at = $4,
				    trigger_reason = $5,
				    customer_id = $6,
				    contact_id = $7,
				    vehicle_id = $8,
				    responsible_employee_id = $9,
				    channel = $10,
				    delivery_mode = $11,
				    scheduled_for = $12,
				    status = $13,
				    reason_code = $14,
				    reason_message = $15,
				    recipient_mask = $16,
				    snapshot_summary = $17,
				    version = version + 1
				WHERE id = $1 AND status IN ('scheduled', 'blocked_consent', 'blocked_no_client', 'blocked_no_channel')`,
				existingID, t.RuleVersion, t.ExpectedBasisVersion, t.ExpectedEventAt,
				t.TriggerReason, t.CustomerID, t.ContactID, t.VehicleID,
				t.ResponsibleEmployeeID, t.Channel, t.DeliveryMode, t.ScheduledFor.UTC(),
				t.Status, t.ReasonCode, t.ReasonMessage, t.RecipientMask, t.SnapshotSummary,
			)
			return false, err
		}
		return false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return false, fmt.Errorf("check existing reminder task: %w", err)
	}

	if id.IsNil(t.ID) {
		t.ID = id.New()
	}
	_, err = q.Exec(ctx, `
		INSERT INTO automotive_reminder_tasks (
			id, rule_id, rule_version, organization_id, kind, basis_type, basis_id,
			cycle_key, expected_basis_version, expected_event_at, trigger_reason,
			customer_id, contact_id, vehicle_id, responsible_employee_id,
			channel, delivery_mode, scheduled_for, status, reason_code, reason_message,
			recipient_mask, snapshot_summary, attempt_no, transport_retries, version
		) VALUES (
			$1,$2,$3,$4,$5,$6,$7,
			$8,$9,$10,$11,
			$12,$13,$14,$15,
			$16,$17,$18,$19,$20,$21,
			$22,$23,$24,0,1
		) ON CONFLICT DO NOTHING`,
		t.ID, t.RuleID, t.RuleVersion, t.OrganizationID, t.Kind, t.BasisType, t.BasisID,
		t.CycleKey, t.ExpectedBasisVersion, t.ExpectedEventAt, t.TriggerReason,
		t.CustomerID, t.ContactID, t.VehicleID, t.ResponsibleEmployeeID,
		t.Channel, t.DeliveryMode, t.ScheduledFor.UTC(), t.Status, t.ReasonCode, t.ReasonMessage,
		t.RecipientMask, t.SnapshotSummary, t.AttemptNo,
	)
	if err != nil {
		return false, fmt.Errorf("insert reminder task: %w", err)
	}
	return true, nil
}

// --- Two-phase worker claim / sending / finalize / lease recovery ---

// ClaimNextDueTask atomically claims one due task using FOR UPDATE SKIP LOCKED
// with a fresh fencing lease_token.
func ClaimNextDueTask(ctx context.Context, now time.Time, leaseTTL time.Duration, workerID string) (*reminder.Task, error) {
	leaseToken := id.New()
	leaseUntil := now.UTC().Add(leaseTTL)
	rows, err := querier(ctx).Query(ctx, `
		WITH candidate AS (
			SELECT id
			FROM automotive_reminder_tasks
			WHERE status IN ('scheduled', 'retry_scheduled')
			  AND scheduled_for <= $1
			ORDER BY scheduled_for ASC, id ASC
			FOR UPDATE SKIP LOCKED
			LIMIT 1
		)
		UPDATE automotive_reminder_tasks t
		SET status = 'claimed',
		    lease_token = $2,
		    lease_until = $3,
		    claimed_by = $4,
		    version = version + 1
		FROM candidate
		WHERE t.id = candidate.id
		RETURNING `+prefixCols("t.", _taskCols),
		now.UTC(), leaseToken, leaseUntil, workerID,
	)
	if err != nil {
		return nil, fmt.Errorf("claim due reminder task: %w", err)
	}
	task, err := pgx.CollectOneRow(rows, pgx.RowToStructByName[reminder.Task])
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("scan claimed reminder task: %w", err)
	}
	return &task, nil
}

// TransitionClaimedToSending atomically moves a claimed task to 'sending'
// (fenced by leaseToken) and creates an immutable attempt record BEFORE the
// database transaction is committed and the external SMTP call begins.
func TransitionClaimedToSending(ctx context.Context, taskID, leaseToken id.ID, orgID id.ID, channel reminder.Channel, emailAccountID *id.ID, recipientMask string, now time.Time) (attemptID id.ID, ok bool, err error) {
	q := querier(ctx)
	tag, err := q.Exec(ctx, `
		UPDATE automotive_reminder_tasks
		SET status = 'sending',
		    dispatched_at = $3,
		    recipient_mask = $4,
		    version = version + 1
		WHERE id = $1 AND status = 'claimed' AND lease_token = $2 AND lease_until > $3`,
		taskID, leaseToken, now.UTC(), recipientMask,
	)
	if err != nil {
		return id.Nil(), false, fmt.Errorf("transition reminder task to sending: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return id.Nil(), false, nil
	}
	attemptID, err = AppendAttempt(ctx, reminder.Attempt{
		TaskID:         taskID,
		OrganizationID: orgID,
		Channel:        channel,
		Transport:      "smtp_email",
		Status:         "sending",
		RecipientMask:  recipientMask,
		EmailAccountID: emailAccountID,
		StartedAt:      now.UTC(),
	})
	if err != nil {
		return id.Nil(), false, err
	}
	return attemptID, true, nil
}

// FinalizeTask completes a claimed or sending task fenced by leaseToken and
// records or updates the attempt journal.
type FinalizeParams struct {
	TaskID           id.ID
	LeaseToken       id.ID
	ExpectedStatus   reminder.TaskStatus
	NewStatus        reminder.TaskStatus
	ReasonCode       string
	ReasonMessage    string
	RecipientMask    string
	NextScheduledFor *time.Time
	TransportRetries int
	SentAt           *time.Time
	ResolvedAt       *time.Time
	AttemptID        *id.ID // when non-nil, updates existing 'sending' attempt; otherwise inserts a new attempt
	AttemptStatus    string
	Transport        string
	EmailAccountID   *id.ID
	Channel          reminder.Channel
	OrganizationID   id.ID
	Now              time.Time
}

func FinalizeTask(ctx context.Context, p FinalizeParams) (bool, error) {
	q := querier(ctx)
	nextSched := p.NextScheduledFor
	tag, err := q.Exec(ctx, `
		UPDATE automotive_reminder_tasks
		SET status = $4,
		    reason_code = $5,
		    reason_message = $6,
		    recipient_mask = CASE WHEN $7 <> '' THEN $7 ELSE recipient_mask END,
		    scheduled_for = COALESCE($8, scheduled_for),
		    transport_retries = $9,
		    sent_at = COALESCE($10, sent_at),
		    resolved_at = COALESCE($11, resolved_at),
		    lease_token = NULL,
		    lease_until = NULL,
		    claimed_by = '',
		    version = version + 1
		WHERE id = $1 AND status = $2 AND lease_token = $3`,
		p.TaskID, p.ExpectedStatus, p.LeaseToken, p.NewStatus,
		p.ReasonCode, p.ReasonMessage, p.RecipientMask,
		nextSched, p.TransportRetries, p.SentAt, p.ResolvedAt,
	)
	if err != nil {
		return false, fmt.Errorf("finalize reminder task: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return false, nil
	}
	finishedAt := p.Now.UTC()
	if p.AttemptID != nil && !id.IsNil(*p.AttemptID) {
		_, err = q.Exec(ctx, `
			UPDATE automotive_reminder_attempts
			SET status = $2,
			    reason_code = $3,
			    reason_message = $4,
			    recipient_mask = CASE WHEN $5 <> '' THEN $5 ELSE recipient_mask END,
			    finished_at = $6
			WHERE id = $1`,
			*p.AttemptID, p.AttemptStatus, p.ReasonCode, p.ReasonMessage, p.RecipientMask, finishedAt,
		)
		if err != nil {
			return false, fmt.Errorf("update reminder attempt: %w", err)
		}
		return true, nil
	}
	_, err = AppendAttempt(ctx, reminder.Attempt{
		TaskID:         p.TaskID,
		OrganizationID: p.OrganizationID,
		Channel:        p.Channel,
		Transport:      p.Transport,
		Status:         p.AttemptStatus,
		ReasonCode:     p.ReasonCode,
		ReasonMessage:  p.ReasonMessage,
		RecipientMask:  p.RecipientMask,
		EmailAccountID: p.EmailAccountID,
		StartedAt:      finishedAt,
		FinishedAt:     &finishedAt,
	})
	return err == nil, err
}

// RecoverExpiredLeases recovers stuck leases:
//   - 'claimed' (before external I/O) -> returned safely to 'scheduled'
//   - 'sending' (during external I/O) -> moved to 'outcome_unknown' (NEVER auto-retried!)
func RecoverExpiredLeases(ctx context.Context, now time.Time) (reclaimed, markedUnknown int64, err error) {
	q := querier(ctx)
	tag1, err := q.Exec(ctx, `
		UPDATE automotive_reminder_tasks
		SET status = 'scheduled',
		    lease_token = NULL,
		    lease_until = NULL,
		    claimed_by = '',
		    reason_code = 'lease_recovered',
		    reason_message = 'Аренда обработчика истекла до отправки; задача возвращена в очередь',
		    version = version + 1
		WHERE status = 'claimed' AND lease_until <= $1`, now.UTC())
	if err != nil {
		return 0, 0, fmt.Errorf("recover expired claimed reminders: %w", err)
	}
	reclaimed = tag1.RowsAffected()

	rows, err := q.Query(ctx, `
		UPDATE automotive_reminder_tasks
		SET status = 'outcome_unknown',
		    lease_token = NULL,
		    lease_until = NULL,
		    claimed_by = '',
		    reason_code = 'worker_crash_during_send',
		    reason_message = 'Процесс прерван во время передачи транспорту; требуется сверка перед повтором',
		    resolved_at = $1,
		    version = version + 1
		WHERE status = 'sending' AND lease_until <= $1
		RETURNING id`, now.UTC())
	if err != nil {
		return reclaimed, 0, fmt.Errorf("mark expired sending reminders unknown: %w", err)
	}
	var ids []id.ID
	for rows.Next() {
		var tid id.ID
		if err := rows.Scan(&tid); err != nil {
			rows.Close()
			return reclaimed, 0, err
		}
		ids = append(ids, tid)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return reclaimed, 0, err
	}
	markedUnknown = int64(len(ids))
	if len(ids) > 0 {
		_, err = q.Exec(ctx, `
			UPDATE automotive_reminder_attempts
			SET status = 'outcome_unknown',
			    reason_code = 'worker_crash_during_send',
			    reason_message = 'Процесс прерван во время передачи транспорту; требуется сверка',
			    finished_at = $2
			WHERE task_id = ANY($1) AND status = 'sending'`, ids, now.UTC())
		if err != nil {
			return reclaimed, markedUnknown, fmt.Errorf("finalize expired sending attempts: %w", err)
		}
	}
	return reclaimed, markedUnknown, nil
}

// ResolveTaskManually applies an explicit user resolution with optimistic version locking.
func ResolveTaskManually(ctx context.Context, taskID id.ID, expectedVersion int, allowedFrom []reminder.TaskStatus, newStatus reminder.TaskStatus, reasonCode, reasonMsg string, nextSched *time.Time, actorID *id.ID, now time.Time) (*reminder.Task, error) {
	q := querier(ctx)
	allowed := make([]string, len(allowedFrom))
	for i, s := range allowedFrom {
		allowed[i] = string(s)
	}
	var sentAt, resolvedAt *time.Time
	nowUTC := now.UTC()
	if newStatus == reminder.StatusSent {
		sentAt = &nowUTC
		resolvedAt = &nowUTC
	} else if newStatus.Terminal() {
		resolvedAt = &nowUTC
	}
	rows, err := q.Query(ctx, `
		UPDATE automotive_reminder_tasks
		SET status = $4,
		    reason_code = $5,
		    reason_message = $6,
		    scheduled_for = COALESCE($7, scheduled_for),
		    sent_at = COALESCE($8, sent_at),
		    resolved_at = $9,
		    transport_retries = CASE WHEN $4 = 'scheduled' THEN 0 ELSE transport_retries END,
		    lease_token = NULL,
		    lease_until = NULL,
		    claimed_by = '',
		    version = version + 1
		WHERE id = $1 AND version = $2 AND status = ANY($3)
		RETURNING `+_taskCols,
		taskID, expectedVersion, allowed, newStatus, reasonCode, reasonMsg, nextSched, sentAt, resolvedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("manual update reminder task: %w", err)
	}
	updated, err := pgx.CollectOneRow(rows, pgx.RowToStructByName[reminder.Task])
	if errors.Is(err, pgx.ErrNoRows) {
		cur, getErr := GetTask(ctx, taskID)
		if getErr != nil {
			return nil, getErr
		}
		if cur.Version != expectedVersion {
			return nil, apperror.NewConcurrentModification("Задача напоминания", taskID)
		}
		return nil, apperror.NewValidation("Действие недоступно для текущего статуса задачи")
	}
	if err != nil {
		return nil, fmt.Errorf("scan updated reminder task: %w", err)
	}

	attStatus := "completed"
	switch newStatus {
	case reminder.StatusCancelled:
		attStatus = "cancelled"
	case reminder.StatusSent:
		attStatus = "sent"
	}
	_, err = AppendAttempt(ctx, reminder.Attempt{
		TaskID:         updated.ID,
		OrganizationID: updated.OrganizationID,
		Channel:        updated.Channel,
		Transport:      "none",
		Status:         attStatus,
		ReasonCode:     reasonCode,
		ReasonMessage:  reasonMsg,
		RecipientMask:  updated.RecipientMask,
		StartedAt:      nowUTC,
		FinishedAt:     &nowUTC,
		ActorID:        actorID,
	})
	if err != nil {
		return nil, err
	}
	return &updated, nil
}

// --- Attempts ---

func AppendAttempt(ctx context.Context, a reminder.Attempt) (id.ID, error) {
	if id.IsNil(a.ID) {
		a.ID = id.New()
	}
	err := querier(ctx).QueryRow(ctx, `
		INSERT INTO automotive_reminder_attempts (
			id, task_id, organization_id, attempt_seq, channel, transport, status,
			reason_code, reason_message, recipient_mask, email_account_id,
			started_at, finished_at, actor_id
		) VALUES (
			$1, $2, $3,
			COALESCE((SELECT MAX(attempt_seq) FROM automotive_reminder_attempts WHERE task_id = $2), 0) + 1,
			$4, $5, $6, $7, $8, $9, $10, $11, $12, $13
		) RETURNING id`,
		a.ID, a.TaskID, a.OrganizationID, a.Channel, a.Transport, a.Status,
		a.ReasonCode, a.ReasonMessage, a.RecipientMask, a.EmailAccountID,
		a.StartedAt.UTC(), a.FinishedAt, a.ActorID,
	).Scan(&a.ID)
	if err != nil {
		return id.Nil(), fmt.Errorf("append reminder attempt: %w", err)
	}
	return a.ID, nil
}

type AttemptFilter struct {
	OrganizationID *id.ID
	TaskID         *id.ID
	Status         string
	Limit          int
	Offset         int
}

func ListAttempts(ctx context.Context, f AttemptFilter) ([]reminder.Attempt, int, error) {
	limit := f.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	offset := max(f.Offset, 0)
	var total int
	err := querier(ctx).QueryRow(ctx, `
		SELECT COUNT(*)
		FROM automotive_reminder_attempts
		WHERE ($1::uuid IS NULL OR organization_id = $1)
		  AND ($2::uuid IS NULL OR task_id = $2)
		  AND ($3::text = '' OR status = $3)`,
		f.OrganizationID, f.TaskID, f.Status,
	).Scan(&total)
	if err != nil {
		return nil, 0, fmt.Errorf("count reminder attempts: %w", err)
	}
	rows, err := querier(ctx).Query(ctx, `
		SELECT id, task_id, organization_id, attempt_seq, channel, transport, status,
		       reason_code, reason_message, recipient_mask, email_account_id,
		       started_at, finished_at, actor_id
		FROM automotive_reminder_attempts
		WHERE ($1::uuid IS NULL OR organization_id = $1)
		  AND ($2::uuid IS NULL OR task_id = $2)
		  AND ($3::text = '' OR status = $3)
		ORDER BY started_at DESC, id DESC
		LIMIT $4 OFFSET $5`,
		f.OrganizationID, f.TaskID, f.Status, limit, offset,
	)
	if err != nil {
		return nil, 0, fmt.Errorf("list reminder attempts: %w", err)
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByName[reminder.Attempt])
	if err != nil {
		return nil, 0, fmt.Errorf("scan reminder attempts: %w", err)
	}
	return items, total, nil
}

// --- Live Basis Readers ---

// VisitRecord enriches reminder.VisitBasis with safe rendering fields.
type VisitRecord struct {
	reminder.VisitBasis
	Number       string
	Organization string
	ClientName   string
	Subject      string
	VehicleName  string
	VehiclePlate string
	ContactID    *id.ID
	CreatedBy    *id.ID
}

func ReadVisitBasis(ctx context.Context, bookingID id.ID) (*VisitRecord, error) {
	rows, err := querier(ctx).Query(ctx, `
		SELECT b.id, b.number, b.version, b.posted, b.deletion_mark, b.status,
		       COALESCE((SELECT MIN(al.starts_at) FROM doc_resource_bookings__allocations al WHERE al.document_id = b.id), b.starts_at) AS visit_start,
		       COALESCE(b.time_zone, ''), b.organization_id, COALESCE(org.name, ''),
		       b.customer_id, COALESCE(NULLIF(a.client_name, ''), cp.name, ''),
		       COALESCE(b.subject, ''), a.vehicle_id, COALESCE(v.name, a.model, ''), COALESCE(v.plate, ''),
		       a.advisor_id,
		       (SELECT ev.contact_id
		        FROM automotive_event_requests er
		        JOIN sys_customer_events ev ON ev.id = er.event_id
		        WHERE er.repair_request_id = a.repair_request_id AND ev.customer_id = b.customer_id AND ev.organization_id = b.organization_id
		        LIMIT 1) AS contact_id,
		       b.created_by
		FROM doc_resource_bookings b
		JOIN doc_resource_bookings__automotive a ON a.id = b.id
		LEFT JOIN cat_organizations org ON org.id = b.organization_id
		LEFT JOIN cat_counterparties cp ON cp.id = b.customer_id
		LEFT JOIN cat_vehicles v ON v.id = a.vehicle_id
		WHERE b.id = $1`, bookingID)
	if err != nil {
		return nil, fmt.Errorf("read visit basis: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, rows.Err()
	}
	var rec VisitRecord
	if err := rows.Scan(
		&rec.BookingID, &rec.Number, &rec.Version, &rec.Posted, &rec.DeletionMark, &rec.Status,
		&rec.VisitStart, &rec.BookingTZ, &rec.OrganizationID, &rec.Organization,
		&rec.CustomerID, &rec.ClientName, &rec.Subject,
		&rec.VehicleID, &rec.VehicleName, &rec.VehiclePlate,
		&rec.AdvisorID, &rec.ContactID, &rec.CreatedBy,
	); err != nil {
		return nil, fmt.Errorf("scan visit basis: %w", err)
	}
	return &rec, rows.Err()
}

func ListActiveVisitBases(ctx context.Context, orgID id.ID, from time.Time) ([]VisitRecord, error) {
	rows, err := querier(ctx).Query(ctx, `
		SELECT b.id, b.number, b.version, b.posted, b.deletion_mark, b.status,
		       COALESCE((SELECT MIN(al.starts_at) FROM doc_resource_bookings__allocations al WHERE al.document_id = b.id), b.starts_at) AS visit_start,
		       COALESCE(b.time_zone, ''), b.organization_id, COALESCE(org.name, ''),
		       b.customer_id, COALESCE(NULLIF(a.client_name, ''), cp.name, ''),
		       COALESCE(b.subject, ''), a.vehicle_id, COALESCE(v.name, a.model, ''), COALESCE(v.plate, ''),
		       a.advisor_id,
		       (SELECT ev.contact_id
		        FROM automotive_event_requests er
		        JOIN sys_customer_events ev ON ev.id = er.event_id
		        WHERE er.repair_request_id = a.repair_request_id AND ev.customer_id = b.customer_id AND ev.organization_id = b.organization_id
		        LIMIT 1) AS contact_id,
		       b.created_by
		FROM doc_resource_bookings b
		JOIN doc_resource_bookings__automotive a ON a.id = b.id
		LEFT JOIN cat_organizations org ON org.id = b.organization_id
		LEFT JOIN cat_counterparties cp ON cp.id = b.customer_id
		LEFT JOIN cat_vehicles v ON v.id = a.vehicle_id
		WHERE b.organization_id = $1
		  AND b.posted = TRUE AND NOT b.deletion_mark AND b.status = 'confirmed'
		  AND COALESCE((SELECT MIN(al.starts_at) FROM doc_resource_bookings__allocations al WHERE al.document_id = b.id), b.starts_at) > $2
		ORDER BY visit_start ASC, b.id ASC`, orgID, from.UTC())
	if err != nil {
		return nil, fmt.Errorf("list active visit bases: %w", err)
	}
	defer rows.Close()
	out := make([]VisitRecord, 0, 32)
	for rows.Next() {
		var rec VisitRecord
		if err := rows.Scan(
			&rec.BookingID, &rec.Number, &rec.Version, &rec.Posted, &rec.DeletionMark, &rec.Status,
			&rec.VisitStart, &rec.BookingTZ, &rec.OrganizationID, &rec.Organization,
			&rec.CustomerID, &rec.ClientName, &rec.Subject,
			&rec.VehicleID, &rec.VehicleName, &rec.VehiclePlate,
			&rec.AdvisorID, &rec.ContactID, &rec.CreatedBy,
		); err != nil {
			return nil, fmt.Errorf("scan active visit basis: %w", err)
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// NextServiceRecord enriches reminder.NextServiceBasis with safe rendering data.
type NextServiceRecord struct {
	reminder.NextServiceBasis
	VehicleName   string
	VehiclePlate  string
	ClientName    string
	LastAdvisorID *id.ID
}

func ReadNextServiceBasis(ctx context.Context, vehicleID id.ID, orgID *id.ID) (*NextServiceRecord, error) {
	rows, err := querier(ctx).Query(ctx, `
		SELECT v.id, v.version, v.deletion_mark, v.proprietor_id,
		       v.next_service_date, v.next_service_mileage, v.next_service_note, v.mileage,
		       v.name, COALESCE(v.plate, ''), COALESCE(cp.name, ''),
		       COALESCE((SELECT COUNT(*) FROM automotive_vehicle_service_cycles c WHERE c.vehicle_id = v.id), 0),
		       (SELECT c.closed_target_date FROM automotive_vehicle_service_cycles c WHERE c.vehicle_id = v.id ORDER BY c.completed_at DESC, c.id DESC LIMIT 1),
		       COALESCE((SELECT c.closed_target_mileage_km FROM automotive_vehicle_service_cycles c WHERE c.vehicle_id = v.id ORDER BY c.completed_at DESC, c.id DESC LIMIT 1), 0),
		       EXISTS (
		           SELECT 1 FROM doc_resource_bookings b
		           JOIN doc_resource_bookings__automotive ba ON ba.id = b.id
		           WHERE ba.vehicle_id = v.id AND b.posted AND NOT b.deletion_mark AND b.status IN ('confirmed', 'in_progress')
		             AND ($2::uuid IS NULL OR b.organization_id = $2)
		       ),
		       (SELECT wa.advisor_id
		        FROM doc_work_orders w JOIN doc_work_orders__automotive wa ON wa.id = w.id
		        WHERE wa.vehicle_id = v.id AND NOT w.deletion_mark AND wa.advisor_id IS NOT NULL
		          AND ($2::uuid IS NULL OR w.organization_id = $2)
		        ORDER BY w.date DESC, w.id DESC LIMIT 1)
		FROM cat_vehicles v
		LEFT JOIN cat_counterparties cp ON cp.id = v.proprietor_id
		WHERE v.id = $1`, vehicleID, orgID)
	if err != nil {
		return nil, fmt.Errorf("read next service basis: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, rows.Err()
	}
	var (
		rec    NextServiceRecord
		cardKm int
	)
	if err := rows.Scan(
		&rec.VehicleID, &rec.Version, &rec.DeletionMark, &rec.ProprietorID,
		&rec.NextServiceDate, &rec.NextServiceMileage, &rec.NextServiceNote, &cardKm,
		&rec.VehicleName, &rec.VehiclePlate, &rec.ClientName,
		&rec.CompletedCycles, &rec.LastCompletedDate, &rec.LastCompletedTarget,
		&rec.HasActiveBooking, &rec.LastAdvisorID,
	); err != nil {
		return nil, fmt.Errorf("scan next service basis: %w", err)
	}
	rows.Close()
	readings, err := readVehicleMileageReadings(ctx, vehicleID)
	if err != nil {
		return nil, err
	}
	rec.ActualMileageKm = reminder.ResolveActualMileageKm(cardKm, readings)
	return &rec, nil
}

func ListNextServiceVehicleIDs(ctx context.Context) ([]id.ID, error) {
	rows, err := querier(ctx).Query(ctx, `
		SELECT id FROM cat_vehicles
		WHERE NOT deletion_mark
		  AND (next_service_date IS NOT NULL OR next_service_mileage > 0)
		ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("list next service vehicles: %w", err)
	}
	defer rows.Close()
	var ids []id.ID
	for rows.Next() {
		var vid id.ID
		if err := rows.Scan(&vid); err != nil {
			return nil, err
		}
		ids = append(ids, vid)
	}
	return ids, rows.Err()
}

func readVehicleMileageReadings(ctx context.Context, vehicleID id.ID) ([]reminder.MileageReading, error) {
	rows, err := querier(ctx).Query(ctx, `
		SELECT period, (mileage / $2)::int AS km FROM reg_vehicle_history WHERE vehicle_id = $1 AND mileage > 0
		UNION ALL
		SELECT w.date, wa.mileage FROM doc_work_orders w JOIN doc_work_orders__automotive wa ON wa.id = w.id
		 WHERE wa.vehicle_id = $1 AND w.posted AND NOT w.deletion_mark AND w.status <> 'cancelled' AND wa.mileage > 0
		UNION ALL
		SELECT i.date, i.mileage FROM doc_vehicle_inspections i
		 WHERE i.vehicle_id = $1 AND i.posted AND NOT i.deletion_mark AND i.mileage > 0
		ORDER BY 1 DESC LIMIT 20`,
		vehicleID, types.QuantityScale,
	)
	if err != nil {
		return nil, fmt.Errorf("read vehicle mileage readings: %w", err)
	}
	defer rows.Close()
	out := make([]reminder.MileageReading, 0, 8)
	for rows.Next() {
		var r reminder.MileageReading
		if err := rows.Scan(&r.At, &r.MileageKm); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// DeferredWorkRecord enriches reminder.DeferredWorkBasis with safe rendering data.
type DeferredWorkRecord struct {
	reminder.DeferredWorkBasis
	SourceType      string
	SourceID        id.ID
	OrganizationID  *id.ID
	WorkDescription string
	VehicleName     string
	VehiclePlate    string
	ClientName      string
	AdvisorID       *id.ID
}

func ReadDeferredWorkBasis(ctx context.Context, recID id.ID, orgID *id.ID) (*DeferredWorkRecord, error) {
	rows, err := querier(ctx).Query(ctx, `
		SELECT r.recommendation::uuid, r.state, r.quantity, r.done_quantity, r.urgent, r.since,
		       rem.remind_on,
		       COALESCE((SELECT MAX(e.at) FROM automotive_recommendation_events e WHERE e.recommendation_id = r.recommendation::uuid AND e.state = 'actual'), r.since::timestamptz),
		       r.source_type, r.source_id,
		       NULLIF(r.vehicle_id, '00000000-0000-0000-0000-000000000000'::uuid),
		       v.proprietor_id,
		       COALESCE(v.name, ''), COALESCE(v.plate, ''), COALESCE(cp.name, ''),
		       COALESCE(NULLIF(r.description, ''), it.name, rr.name, 'Отложенная работа'),
		       CASE r.source_type
		           WHEN 'RepairRequest' THEN (SELECT d.organization_id FROM doc_repair_requests d WHERE d.id = r.source_id)
		           WHEN 'WorkOrder' THEN (SELECT d.organization_id FROM doc_work_orders d WHERE d.id = r.source_id)
		           WHEN 'CustomerOrder' THEN (SELECT d.organization_id FROM doc_customer_orders d WHERE d.id = r.source_id)
		           WHEN 'VehicleInspection' THEN (SELECT d.organization_id FROM doc_vehicle_inspections d WHERE d.id = r.source_id)
		       END AS source_org_id,
		       CASE r.source_type
		           WHEN 'RepairRequest' THEN (SELECT d.advisor_id FROM doc_repair_requests d WHERE d.id = r.source_id)
		           WHEN 'WorkOrder' THEN (SELECT a.advisor_id FROM doc_work_orders__automotive a WHERE a.id = r.source_id)
		       END AS advisor_id,
		       EXISTS (
		           SELECT 1 FROM doc_resource_bookings b
		           JOIN doc_resource_bookings__automotive ba ON ba.id = b.id
		           WHERE ba.vehicle_id = NULLIF(r.vehicle_id, '00000000-0000-0000-0000-000000000000'::uuid)
		             AND b.posted AND NOT b.deletion_mark AND b.status IN ('confirmed', 'in_progress')
		             AND ($2::uuid IS NULL OR b.organization_id = $2)
		       )
		FROM reg_car_recommendations r
		LEFT JOIN automotive_recommendation_reminders rem ON rem.recommendation_id = r.recommendation::uuid
		LEFT JOIN cat_vehicles v ON v.id = NULLIF(r.vehicle_id, '00000000-0000-0000-0000-000000000000'::uuid)
		LEFT JOIN cat_counterparties cp ON cp.id = v.proprietor_id
		LEFT JOIN cat_items it ON it.id = NULLIF(r.item_id, '00000000-0000-0000-0000-000000000000'::uuid)
		LEFT JOIN cat_repair_reasons rr ON rr.id = NULLIF(r.reason_id, '00000000-0000-0000-0000-000000000000'::uuid)
		WHERE r.recommendation = $1`, recID.String(), orgID)
	if err != nil {
		return nil, fmt.Errorf("read deferred work basis: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, rows.Err()
	}
	var rec DeferredWorkRecord
	if err := rows.Scan(
		&rec.RecommendationID, &rec.State, &rec.Quantity, &rec.DoneQuantity, &rec.Urgent, &rec.Since,
		&rec.RemindOn, &rec.LastActualAt,
		&rec.SourceType, &rec.SourceID,
		&rec.VehicleID, &rec.ProprietorID,
		&rec.VehicleName, &rec.VehiclePlate, &rec.ClientName, &rec.WorkDescription,
		&rec.OrganizationID, &rec.AdvisorID, &rec.HasActiveBooking,
	); err != nil {
		return nil, fmt.Errorf("scan deferred work basis: %w", err)
	}
	return &rec, rows.Err()
}

func ListActualRecommendationIDs(ctx context.Context) ([]id.ID, error) {
	rows, err := querier(ctx).Query(ctx, `
		SELECT recommendation::uuid
		FROM reg_car_recommendations
		WHERE state = 'actual'
		ORDER BY since ASC, recommendation ASC`)
	if err != nil {
		return nil, fmt.Errorf("list actual recommendations: %w", err)
	}
	defer rows.Close()
	var ids []id.ID
	for rows.Next() {
		var rid id.ID
		if err := rows.Scan(&rid); err != nil {
			return nil, err
		}
		ids = append(ids, rid)
	}
	return ids, rows.Err()
}

// ListRecommendationIDsForDocument returns all recommendation IDs referenced by
// or sourced from a document (including previously active pending reminder tasks
// for that vehicle when a recommendation gets withdrawn).
func ListRecommendationIDsForDocument(ctx context.Context, docID id.ID) ([]id.ID, error) {
	rows, err := querier(ctx).Query(ctx, `
		SELECT DISTINCT rid FROM (
			SELECT recommendation_id AS rid FROM automotive_recommendation_sources WHERE document_id = $1
			UNION
			SELECT recommendation::uuid AS rid FROM reg_car_recommendations WHERE source_id = $1 OR document_id = $1
			UNION
			SELECT recommendation_id AS rid FROM doc_repair_requests__lines WHERE document_id = $1 AND recommendation_id IS NOT NULL
			UNION
			SELECT recommendation_id AS rid FROM doc_repair_requests__reasons WHERE document_id = $1 AND recommendation_id IS NOT NULL
			UNION
			SELECT l.recommendation_id AS rid
			FROM automotive_receptions rec
			JOIN doc_repair_requests__lines l ON l.document_id = rec.request_id
			WHERE rec.work_order_id = $1 AND l.recommendation_id IS NOT NULL
			UNION
			SELECT basis_id AS rid FROM automotive_reminder_tasks
			WHERE basis_type = 'car_recommendation' AND status IN ('scheduled', 'retry_scheduled')
		) t WHERE rid IS NOT NULL`, docID)
	if err != nil {
		return nil, fmt.Errorf("list recommendations for document: %w", err)
	}
	defer rows.Close()
	var ids []id.ID
	for rows.Next() {
		var rid id.ID
		if err := rows.Scan(&rid); err != nil {
			return nil, err
		}
		ids = append(ids, rid)
	}
	return ids, rows.Err()
}

// --- Scheduled maintenance (ТО) completion tracking ---

// IsWorkOrderScheduledMaintenance returns true ONLY when the work order is
// explicitly a scheduled maintenance (ТО) visit:
//   - repair_kind_id == RK-3 («Техническое обслуживание»), OR
//   - linked repair_request has an agreed transferred line with a ТО package (package_id IS NOT NULL), OR
//   - linked repair_request has a reason with code 'RR-1' («Плановое ТО»).
// Arbitrary commercial / express / warranty / body work orders return false.
func IsWorkOrderScheduledMaintenance(ctx context.Context, workOrderID id.ID) (bool, error) {
	var ok bool
	err := querier(ctx).QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM doc_work_orders w
			JOIN doc_work_orders__automotive wa ON wa.id = w.id
			WHERE w.id = $1
			  AND w.posted = TRUE AND NOT w.deletion_mark AND w.status = 'closed'
			  AND wa.vehicle_id IS NOT NULL
			  AND (
				wa.repair_kind_id = $2::uuid
				OR EXISTS (
					SELECT 1
					FROM automotive_receptions rec
					JOIN doc_repair_requests__lines l ON l.document_id = rec.request_id
					JOIN automotive_reception_lines m ON m.source_line_id = l.line_id
					WHERE rec.work_order_id = w.id AND l.decision = 'agreed' AND l.package_id IS NOT NULL
				)
				OR EXISTS (
					SELECT 1
					FROM automotive_receptions rec
					JOIN doc_repair_requests__reasons r ON r.document_id = rec.request_id
					JOIN cat_repair_reasons cr ON cr.id = r.reason_id
					WHERE rec.work_order_id = w.id AND cr.code = 'RR-1'
				)
			  )
		)`, workOrderID, _maintenanceRepairKindID).Scan(&ok)
	return ok, err
}

// RecordServiceCycleCompletion inserts a confirmed ТО completion row idempotently
// (unique on work_order_id when workOrderID != nil).
func RecordServiceCycleCompletion(ctx context.Context, vehicleID id.ID, workOrderID *id.ID, completedAt time.Time, completedMileageKm int, closedDate *types.Date, closedMileageKm int, note string, actorID *id.ID) error {
	_, err := querier(ctx).Exec(ctx, `
		INSERT INTO automotive_vehicle_service_cycles (
			id, vehicle_id, work_order_id, completed_at, completed_mileage_km,
			closed_target_date, closed_target_mileage_km, note, completed_by
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		ON CONFLICT (work_order_id) DO NOTHING`,
		id.New(), vehicleID, workOrderID, completedAt.UTC(), max(completedMileageKm, 0),
		closedDate, max(closedMileageKm, 0), strings.TrimSpace(note), actorID,
	)
	if err != nil {
		return fmt.Errorf("record service cycle completion: %w", err)
	}
	return nil
}

// RemoveWorkOrderServiceCompletion deletes a completion tied to a reopened/unposted work order.
func RemoveWorkOrderServiceCompletion(ctx context.Context, workOrderID id.ID) error {
	_, err := querier(ctx).Exec(ctx, `DELETE FROM automotive_vehicle_service_cycles WHERE work_order_id = $1`, workOrderID)
	return err
}

// --- Recommendation explicit follow-up date ---

func SetRecommendationRemindOn(ctx context.Context, recID id.ID, remindOn *types.Date, note string, actorID *id.ID) error {
	_, err := querier(ctx).Exec(ctx, `
		INSERT INTO automotive_recommendation_reminders (recommendation_id, remind_on, note, updated_at, updated_by)
		VALUES ($1, $2, $3, now(), $4)
		ON CONFLICT (recommendation_id) DO UPDATE
		SET remind_on = EXCLUDED.remind_on,
		    note = EXCLUDED.note,
		    updated_at = now(),
		    updated_by = EXCLUDED.updated_by`,
		recID, remindOn, strings.TrimSpace(note), actorID,
	)
	if err != nil {
		return fmt.Errorf("save recommendation remind_on: %w", err)
	}
	return nil
}

func RecommendationRemindDates(ctx context.Context, recIDs []id.ID) (map[id.ID]*types.Date, error) {
	out := make(map[id.ID]*types.Date, len(recIDs))
	if len(recIDs) == 0 {
		return out, nil
	}
	rows, err := querier(ctx).Query(ctx, `
		SELECT recommendation_id, remind_on
		FROM automotive_recommendation_reminders
		WHERE recommendation_id = ANY($1) AND remind_on IS NOT NULL`, recIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var rid id.ID
		var d types.Date
		if err := rows.Scan(&rid, &d); err != nil {
			return nil, err
		}
		dd := d
		out[rid] = &dd
	}
	return out, rows.Err()
}

// --- Repair Request stage history (factual transitions for analytics §5.5) ---

func RecordRepairRequestStage(ctx context.Context, requestID id.ID, stage string, at time.Time, actorID *id.ID) error {
	q := querier(ctx)
	var prev *string
	err := q.QueryRow(ctx, `
		SELECT stage FROM automotive_repair_request_state_history
		WHERE request_id = $1
		ORDER BY changed_at DESC, id DESC
		LIMIT 1`, requestID).Scan(&prev)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("read last repair request stage: %w", err)
	}
	if prev != nil && *prev == stage {
		return nil
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	_, err = q.Exec(ctx, `
		INSERT INTO automotive_repair_request_state_history (id, request_id, stage, previous_stage, changed_at, changed_by)
		VALUES ($1, $2, $3, $4, $5, $6)`,
		id.New(), requestID, stage, prev, at.UTC(), actorID,
	)
	if err != nil {
		return fmt.Errorf("insert repair request stage history: %w", err)
	}
	return nil
}

// --- Runtime option re-enablement tracking ---

type RuntimeState struct {
	AutoServiceEnabledAt *time.Time
	SchedulingEnabledAt  *time.Time
}

// SyncRuntimeOptions records transitions of auto_service and resource_scheduling
// so re-enabling an option never blasts stale historical reminders.
func SyncRuntimeOptions(ctx context.Context, autoServiceOn, schedulingOn bool, now time.Time) (RuntimeState, error) {
	q := querier(ctx)
	var (
		prevAuto, prevSched bool
		autoAt, schedAt     *time.Time
	)
	err := q.QueryRow(ctx, `
		SELECT auto_service_enabled, auto_service_enabled_at, scheduling_enabled, scheduling_enabled_at
		FROM automotive_reminder_runtime WHERE singleton = TRUE FOR UPDATE`).
		Scan(&prevAuto, &autoAt, &prevSched, &schedAt)
	if err != nil {
		return RuntimeState{}, fmt.Errorf("lock reminder runtime state: %w", err)
	}
	nowUTC := now.UTC()
	changed := false
	if autoServiceOn != prevAuto {
		changed = true
		if autoServiceOn {
			// Only set re-enablement guard when transitioning false -> true after having been seen off.
			if autoAt != nil || !prevAuto {
				t := nowUTC
				autoAt = &t
			}
		}
	}
	if schedulingOn != prevSched {
		changed = true
		if schedulingOn {
			if schedAt != nil || !prevSched {
				t := nowUTC
				schedAt = &t
			}
		}
	}
	if changed {
		_, err = q.Exec(ctx, `
			UPDATE automotive_reminder_runtime
			SET auto_service_enabled = $1,
			    auto_service_enabled_at = $2,
			    scheduling_enabled = $3,
			    scheduling_enabled_at = $4,
			    updated_at = $5
			WHERE singleton = TRUE`,
			autoServiceOn, autoAt, schedulingOn, schedAt, nowUTC,
		)
		if err != nil {
			return RuntimeState{}, fmt.Errorf("update reminder runtime state: %w", err)
		}
	}
	return RuntimeState{AutoServiceEnabledAt: autoAt, SchedulingEnabledAt: schedAt}, nil
}

// ClearReEnableGuard resets option re-enable timestamps for fresh test initialization if needed.
func OrganizationName(ctx context.Context, orgID id.ID) string {
	var name string
	_ = querier(ctx).QueryRow(ctx, `SELECT name FROM cat_organizations WHERE id = $1`, orgID).Scan(&name)
	return name
}

// SummaryCounts returns task counts per status bucket for authorized organizations.
type SummaryCounts struct {
	Scheduled       int `json:"scheduled"`
	Overdue         int `json:"overdue"`
	TaskCreated     int `json:"taskCreated"`
	Sent            int `json:"sent"`
	Completed       int `json:"completed"`
	BlockedConsent  int `json:"blockedConsent"`
	BlockedOther    int `json:"blockedOther"`
	Failed          int `json:"failed"`
	OutcomeUnknown  int `json:"outcomeUnknown"`
	Cancelled       int `json:"cancelled"`
}

func TaskSummaryCounts(ctx context.Context, orgIDs []id.ID, now time.Time) (SummaryCounts, error) {
	var c SummaryCounts
	err := querier(ctx).QueryRow(ctx, `
		SELECT
			COUNT(*) FILTER (WHERE status IN ('scheduled', 'retry_scheduled') AND scheduled_for >= $2),
			COUNT(*) FILTER (WHERE status IN ('scheduled', 'retry_scheduled', 'task_created') AND scheduled_for < $2),
			COUNT(*) FILTER (WHERE status = 'task_created'),
			COUNT(*) FILTER (WHERE status = 'sent'),
			COUNT(*) FILTER (WHERE status = 'completed'),
			COUNT(*) FILTER (WHERE status = 'blocked_consent'),
			COUNT(*) FILTER (WHERE status IN ('blocked_no_client', 'blocked_no_channel', 'blocked_transport')),
			COUNT(*) FILTER (WHERE status = 'failed'),
			COUNT(*) FILTER (WHERE status = 'outcome_unknown'),
			COUNT(*) FILTER (WHERE status IN ('cancelled', 'superseded'))
		FROM automotive_reminder_tasks
		WHERE ($1::uuid[] IS NULL OR organization_id = ANY($1))`,
		nullableUUIDSlice(orgIDs), now.UTC(),
	).Scan(
		&c.Scheduled, &c.Overdue, &c.TaskCreated, &c.Sent, &c.Completed,
		&c.BlockedConsent, &c.BlockedOther, &c.Failed, &c.OutcomeUnknown, &c.Cancelled,
	)
	if err != nil {
		return c, fmt.Errorf("count reminder summary: %w", err)
	}
	return c, nil
}

func stringOrEmpty(k *reminder.Kind) string {
	if k == nil {
		return ""
	}
	return string(*k)
}

func nullableUUIDSlice(ids []id.ID) []id.ID {
	if ids == nil {
		return nil
	}
	return ids
}

func prefixCols(prefix, cols string) string {
	parts := strings.Split(cols, ",")
	for i, p := range parts {
		parts[i] = prefix + strings.TrimSpace(p)
	}
	return strings.Join(parts, ", ")
}
