package equipment_repo

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	e "github.com/alex-bogatiuk/metapus/internal/domain/equipment"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/secretbox"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

// Enqueue stores an already validated command. The surrounding use case
// authorizes the intent (including replays) before entering this method.
func (s *Store) Enqueue(ctx context.Context, j e.Job, payload []byte) (id.ID, error) {
	txm := postgres.MustGetTxManager(ctx)
	if txm.GetTx(ctx) == nil || len(payload) == 0 || id.IsNil(j.ID) {
		return id.Nil(), apperror.NewValidation("Для задания нужны транзакция и данные команды")
	}
	var result id.ID
	err := txm.RunInSavepoint(ctx, func(ctx context.Context) error {
		if err := s.allowDispatch(ctx); err != nil {
			return err
		}
		sealed, err := secretbox.Seal(payload)
		if err != nil {
			return err
		}
		q := query(ctx)
		if err = lockTarget(ctx, q, j); err != nil {
			return err
		}
		now := s.clock.Now()
		err = q.QueryRow(ctx, `INSERT INTO sys_equipment_jobs (id,owner,business_key,initiator_user_id,
            equipment_workplace_id,equipment_device_id,binding_version,settings_version,operation,
            schema_version,fingerprint,effect_class,payload_sealed,created_at,start_before)
            VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)
            ON CONFLICT(owner,business_key) DO NOTHING RETURNING id`,
			j.ID, j.Owner, j.BusinessKey, j.InitiatorID, j.WorkplaceID, j.DeviceID, j.BindingVersion, j.SettingsVersion,
			j.Operation, j.SchemaVersion, j.Fingerprint, j.Effect, sealed, now, j.StartBefore).Scan(&result)
		if errors.Is(err, pgx.ErrNoRows) {
			err = q.QueryRow(ctx, `SELECT id FROM sys_equipment_jobs WHERE owner=$1 AND business_key=$2 AND fingerprint=$3
                AND equipment_device_id=$4 AND settings_version=$5 AND binding_version=$6 AND operation=$7
                AND schema_version=$8 AND effect_class=$9`, j.Owner, j.BusinessKey, j.Fingerprint, j.DeviceID,
				j.SettingsVersion, j.BindingVersion, j.Operation, j.SchemaVersion, j.Effect).Scan(&result)
			return dbError("match equipment job", err)
		}
		if err != nil {
			return dbError("enqueue equipment job", err)
		}
		return appendEvent(ctx, q, e.Change{JobID: j.ID, UserID: j.InitiatorID, Action: "enqueue", CorrelationID: j.ID}, e.Queued, 1, now)
	})
	if err != nil {
		return id.Nil(), err
	}
	return result, nil
}

// Workplace before device, device before job. Protect the current destination against reassignment
// and serialize competing claims, including those from other API replicas.
func lockTarget(ctx context.Context, q postgres.Querier, j e.Job) error {
	var ok bool
	if err := q.QueryRow(ctx, `SELECT true FROM sys_equipment_workplaces WHERE id=$1 AND enabled FOR SHARE`, j.WorkplaceID).Scan(&ok); err != nil {
		return dbError("lock equipment workplace", err)
	}
	err := q.QueryRow(ctx, `SELECT true FROM sys_equipment_workplaces w
        JOIN sys_equipment_devices d ON d.equipment_workplace_id=w.id
        JOIN cat_organizations o ON o.id=w.organization_id
        WHERE w.id=$1 AND d.id=$2 AND w.enabled AND NOT o.deletion_mark AND NOT o.is_folder
        AND d.status='active' AND w.binding_version=$3 AND d.settings_version=$4
        AND ($5::text || '@' || $6::integer::text)=ANY(d.capabilities)
        FOR UPDATE OF d FOR SHARE OF w,o`, j.WorkplaceID, j.DeviceID, j.BindingVersion, j.SettingsVersion, j.Operation, j.SchemaVersion).Scan(&ok)
	return dbError("lock equipment target", err)
}

func (*Store) State(ctx context.Context, job id.ID) (e.State, error) {
	var s e.State
	err := query(ctx).QueryRow(ctx, `SELECT id,initiator_user_id,equipment_workplace_id,equipment_device_id,
        owner,business_key,operation,fingerprint,binding_version,settings_version,schema_version,effect_class,
        start_before,created_at,status,version,cancel_requested_at IS NOT NULL,
        COALESCE((SELECT max(attempt_no) FROM sys_equipment_attempts WHERE equipment_job_id=j.id),0)
        FROM sys_equipment_jobs j WHERE id=$1`, job).Scan(&s.ID, &s.InitiatorID, &s.WorkplaceID, &s.DeviceID,
		&s.Owner, &s.BusinessKey, &s.Operation, &s.Fingerprint, &s.BindingVersion, &s.SettingsVersion, &s.SchemaVersion,
		&s.Effect, &s.StartBefore, &s.CreatedAt, &s.Status, &s.Version, &s.CancelRequested, &s.Attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, apperror.NewNotFound("equipment job", job)
	}
	return s, dbError("read equipment job", err)
}

func optional(v id.ID) *id.ID {
	if id.IsNil(v) {
		return nil
	}
	return &v
}

func appendEvent(ctx context.Context, q postgres.Querier, c e.Change, next e.Status, version int64, now time.Time) error {
	_, err := q.Exec(ctx, `INSERT INTO sys_equipment_events (id,equipment_job_id,equipment_attempt_id,
        actor_user_id,actor_agent_id,happened_at,reason,status,version,correlation_id,evidence_id)
        VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, id.New(), c.JobID, optional(c.AttemptID),
		optional(c.UserID), optional(c.AgentID), now, c.Action, next, version, c.CorrelationID, optional(c.EvidenceID))
	return dbError("append equipment event", err)
}

func (s *Store) Apply(ctx context.Context, c e.Change) error {
	if id.IsNil(c.CorrelationID) {
		return apperror.NewValidation("Не указан идентификатор операции")
	}
	txm := postgres.MustGetTxManager(ctx)
	return txm.RunInSavepoint(ctx, func(ctx context.Context) error {
		dispatch := c.Action == e.Claim || c.Action == e.Start
		if dispatch {
			if err := s.allowDispatch(ctx); err != nil {
				return err
			}
		}
		q := query(ctx)
		state, err := s.State(ctx, c.JobID)
		if err != nil {
			return err
		}
		if dispatch {
			if err = lockTarget(ctx, q, state.Job); err != nil {
				return err
			}
		}
		var version int64
		if err = q.QueryRow(ctx, `SELECT version FROM sys_equipment_jobs WHERE id=$1 FOR UPDATE`, c.JobID).Scan(&version); err != nil {
			return dbError("lock equipment job", err)
		}
		if version != c.Version || version != state.Version {
			return apperror.NewConcurrentModification("equipment", c.JobID)
		}
		now := s.clock.Now()
		next, err := state.Next(c.Action, now)
		if err != nil {
			return err
		}
		sealed, err := updateAttempt(ctx, q, state, c, next, now)
		if err != nil {
			return err
		}
		_, err = q.Exec(ctx, `UPDATE sys_equipment_jobs SET status=$2,version=version+1,
            cancel_requested_at=CASE WHEN $3 THEN $4 ELSE cancel_requested_at END,
            result_sealed=$5 WHERE id=$1`, c.JobID, next,
			c.Action == e.Cancel && next == e.Running, now, sealed)
		if err != nil {
			return dbError("move equipment job", err)
		}
		if err = appendEvent(ctx, q, c, next, version+1, now); err != nil {
			return err
		}
		if state.Owner == "platform" && (state.Operation == "device.status" || state.Operation == "marking.check") && (next == e.Succeeded || next == e.Failed || next == e.Expired || next == e.Cancelled) {
			return publishFinal(ctx, c, next, version+1, now)
		}
		return nil
	})
}

func updateAttempt(ctx context.Context, q postgres.Querier, state e.State, c e.Change, next e.Status, now time.Time) ([]byte, error) {
	if c.Action == e.Cancel && id.IsNil(c.UserID) {
		return nil, apperror.NewValidation("Не указан инициатор отмены")
	}
	if c.Action == e.Claim {
		return nil, claimAttempt(ctx, q, state, c, now)
	}
	if state.Status == e.Queued {
		if !id.IsNil(c.AttemptID) {
			return nil, apperror.NewConflict("У задания нет активной попытки")
		}
		return nil, nil
	}
	if state.Status == e.Uncertain {
		return reconcileAttempt(ctx, q, state, c, next)
	}
	if err := checkLease(ctx, q, c, now); err != nil {
		return nil, err
	}
	if c.Action == e.Start {
		return nil, startAttempt(ctx, q, state, c, now)
	}
	if c.Action == e.Cancel && next == e.Running {
		return nil, nil
	}
	return closeAttempt(ctx, q, c, next, now)
}

func claimAttempt(ctx context.Context, q postgres.Querier, state e.State, c e.Change, now time.Time) error {
	if id.IsNil(c.AttemptID) || !c.LeaseUntil.After(now) || c.LeaseDigest == [32]byte{} {
		return apperror.NewValidation("Проверьте параметры аренды")
	}
	tag, err := q.Exec(ctx, `INSERT INTO sys_equipment_attempts (id,equipment_workplace_id,equipment_job_id,
            attempt_no,equipment_agent_id,generation,lease_digest,lease_until)
            SELECT $1,$2,$3,$4,id,generation,$7,$8 FROM sys_equipment_agents
            WHERE id=$5 AND generation=$6 AND status='active' AND equipment_workplace_id=$2 FOR SHARE`,
		c.AttemptID, state.WorkplaceID, c.JobID, state.Attempts+1, c.AgentID, c.Generation, c.LeaseDigest[:], c.LeaseUntil)
	if err == nil && tag.RowsAffected() != 1 {
		return apperror.NewConflict("Привязка агента изменилась")
	}
	return dbError("claim equipment attempt", err)
}

// Reconciliation is a separate server decision based on verified evidence.
// A late agent response cannot authorize itself after the lease has ended.
func reconcileAttempt(ctx context.Context, q postgres.Querier, state e.State, c e.Change, next e.Status) ([]byte, error) {
	if !id.IsNil(c.AgentID) || id.IsNil(c.EvidenceID) {
		return nil, apperror.NewValidation("Для сверки нужно подтверждение")
	}
	var ok bool
	err := q.QueryRow(ctx, `SELECT true FROM sys_equipment_attempts WHERE equipment_job_id=$1
            AND id=$2 AND attempt_no=$3 AND closed_at IS NOT NULL`, c.JobID, c.AttemptID, state.Attempts).Scan(&ok)
	if err != nil {
		return nil, dbError("match equipment evidence", err)
	}
	if next == e.Queued {
		return nil, nil
	}
	if len(c.Result) == 0 {
		return nil, apperror.NewValidation("Не указан итог сверки")
	}
	return secretbox.Seal(c.Result)
}

func checkLease(ctx context.Context, q postgres.Querier, c e.Change, now time.Time) error {
	var until time.Time
	err := q.QueryRow(ctx, `SELECT lease_until FROM sys_equipment_attempts WHERE equipment_job_id=$1
        AND id=$2 AND closed_at IS NULL FOR UPDATE`, c.JobID, c.AttemptID).Scan(&until)
	if err != nil {
		return dbError("match equipment attempt", err)
	}
	switch c.Action {
	case e.Cancel, e.Deadline, e.AgentRevoked, e.TargetChanged:
		// These are server decisions, independent of the lease.
	case e.LeaseExpired:
		if now.Before(until) {
			return apperror.NewConflict("Аренда ещё действует")
		}
	default:
		if !now.Before(until) {
			return apperror.NewConflict("Аренда истекла")
		}
		var ok bool
		err = q.QueryRow(ctx, `SELECT true FROM sys_equipment_attempts t JOIN sys_equipment_agents a
            ON a.id=t.equipment_agent_id AND a.generation=t.generation WHERE t.id=$1 AND a.id=$2
            AND a.generation=$3 AND t.lease_digest=$4 AND a.status='active' FOR SHARE OF a`,
			c.AttemptID, c.AgentID, c.Generation, c.LeaseDigest[:]).Scan(&ok)
		if err != nil {
			return dbError("verify equipment lease", err)
		}
	}
	return nil
}

func startAttempt(ctx context.Context, q postgres.Querier, state e.State, c e.Change, now time.Time) error {
	var snapshot []byte
	var err error
	if len(c.Snapshot) > 0 {
		snapshot, err = secretbox.Seal(c.Snapshot)
		if err != nil {
			return err
		}
	} else if state.Effect == e.Irreversible {
		return apperror.NewValidation("Нужен снимок состояния устройства")
	}
	_, err = q.Exec(ctx, `UPDATE sys_equipment_attempts SET started_at=$2,snapshot_sealed=$3 WHERE id=$1`, c.AttemptID, now, snapshot)
	return dbError("start equipment attempt", err)
}

func closeAttempt(ctx context.Context, q postgres.Querier, c e.Change, next e.Status, now time.Time) ([]byte, error) {
	var err error
	var accepted *time.Time
	var fingerprint *string
	var sealed []byte
	if c.Action == e.Complete || c.Action == e.Refused || c.Action == e.MissingReply || c.Action == e.VerifiedNoCall {
		if len(c.Result) == 0 || (c.Action == e.VerifiedNoCall && id.IsNil(c.EvidenceID)) {
			return nil, apperror.NewValidation("Нужно подтверждение результата")
		}
		sum := sha256.Sum256(c.Result)
		fp := hex.EncodeToString(sum[:])
		fingerprint, accepted = &fp, &now
		if next != e.Queued {
			sealed, err = secretbox.Seal(c.Result)
			if err != nil {
				return nil, err
			}
		}
	}
	_, err = q.Exec(ctx, `UPDATE sys_equipment_attempts SET closed_at=$2,result_at=$3,result_fingerprint=$4 WHERE id=$1`,
		c.AttemptID, now, accepted, fingerprint)
	return sealed, dbError("close equipment attempt", err)
}
