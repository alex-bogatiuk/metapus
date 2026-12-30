package equipment_repo

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	e "github.com/alex-bogatiuk/metapus/internal/domain/equipment"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/secretbox"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

// The caller holds the workplace row. Select only platform reads, skipping
// occupied devices even when a different replica owns the active attempt.
func (s *Store) NextProbe(ctx context.Context, place id.ID, busy []id.ID) (e.State, error) {
	var uid id.ID
	err := query(ctx).QueryRow(ctx, `SELECT j.id FROM sys_equipment_jobs j
 JOIN sys_equipment_workplaces w ON w.id=j.equipment_workplace_id
 JOIN sys_equipment_devices d ON d.id=j.equipment_device_id
 WHERE w.id=$1 AND w.enabled AND w.binding_version=j.binding_version AND d.status='active'
 AND d.settings_version=j.settings_version AND j.owner='platform' AND j.operation IN ('device.status','marking.check')
 AND j.schema_version=1 AND j.effect_class='read' AND j.status='queued' AND j.start_before>$2
 AND NOT (d.id=ANY($3::uuid[]))
 AND NOT EXISTS (SELECT 1 FROM sys_equipment_jobs b WHERE b.equipment_device_id=d.id AND
 (b.status IN ('claimed','running') OR b.status='uncertain' AND b.effect_class='irreversible'))
 ORDER BY j.created_at,j.id LIMIT 1`, place, s.clock.Now(), busy).Scan(&uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return e.State{}, nil
	}
	if err != nil {
		return e.State{}, dbError("select equipment probe", err)
	}
	return s.State(ctx, uid)
}

func (*Store) ProbePayload(ctx context.Context, job id.ID) ([]byte, error) {
	var sealed []byte
	if err := query(ctx).QueryRow(ctx, `SELECT payload_sealed FROM sys_equipment_jobs WHERE id=$1 AND owner='platform' AND operation IN ('device.status','marking.check')`, job).Scan(&sealed); err != nil {
		return nil, dbError("load probe", err)
	}
	return secretbox.Open(sealed)
}

// Lock the job first, then its attempt. All HTTP mutations and maintenance
// serialize on the same workplace before reaching this point.
func (*Store) Attempt(ctx context.Context, job, attempt id.ID) (e.Attempt, error) {
	q := query(ctx)
	var a e.Attempt
	var digest []byte
	var locked id.ID
	if err := q.QueryRow(ctx, `SELECT id FROM sys_equipment_jobs WHERE id=$1 FOR UPDATE`, job).Scan(&locked); err != nil {
		return a, dbError("lock job", err)
	}
	err := q.QueryRow(ctx, `SELECT id,equipment_agent_id,generation,lease_digest,lease_until,closed_at IS NOT NULL,
 COALESCE(result_fingerprint,'') FROM sys_equipment_attempts WHERE equipment_job_id=$1
 AND (($2::uuid IS NULL AND closed_at IS NULL) OR id=$2) FOR UPDATE`, job, optional(attempt)).Scan(
		&a.ID, &a.AgentID, &a.Generation, &digest, &a.Until, &a.Closed, &a.ResultFingerprint)
	copy(a.LeaseDigest[:], digest)
	return a, dbError("lock probe attempt", err)
}

func (s *Store) Renew(ctx context.Context, c e.Change) error {
	now := s.clock.Now()
	if !c.LeaseUntil.After(now) {
		return apperror.NewConflict("Аренда истекла")
	}
	if err := checkLease(ctx, query(ctx), c, now); err != nil {
		return err
	}
	_, err := query(ctx).Exec(ctx, `UPDATE sys_equipment_attempts SET lease_until=GREATEST(lease_until,$2) WHERE id=$1`, c.AttemptID, c.LeaseUntil)
	return dbError("renew probe", err)
}

func publishFinal(ctx context.Context, c e.Change, status e.Status, version int64, now time.Time) error {
	body, err := json.Marshal(struct {
		JobID   id.ID    `json:"jobId"`
		Status  e.Status `json:"status"`
		Version int64    `json:"version"`
	}{c.JobID, status, version})
	if err != nil {
		return err
	}
	return postgres.EnqueueOutbox(ctx, postgres.OutboxRecord{AggregateType: "equipment_job", AggregateID: c.JobID,
		EventType: "equipment.job.finished", Payload: body, CreatedAt: now, CorrelationID: c.CorrelationID.String()})
}
