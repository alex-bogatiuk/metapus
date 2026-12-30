package equipment_repo

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	e "github.com/alex-bogatiuk/metapus/internal/domain/equipment"
)

// Both queries use exactly the same predicate. Work that lost its
// binding can never follow a replacement device.
const invalidProbe = `j.owner='platform' AND j.operation IN ('device.status','marking.check')
 AND j.status IN ('queued','claimed') AND (NOT w.enabled OR w.binding_version<>j.binding_version
 OR d.status<>'active' OR d.settings_version<>j.settings_version)`

// Select candidate places without taking job locks. The transaction for
// each place re-reads deadlines after acquiring the binding lock.
func (s *Store) Due(ctx context.Context) ([]id.ID, error) {
	rows, err := query(ctx).Query(ctx, `SELECT equipment_workplace_id FROM sys_equipment_pairings
 WHERE expires_at<=$1 AND status IN ('issued','pending')
 UNION SELECT equipment_workplace_id FROM sys_equipment_jobs
 WHERE status='queued' AND (start_before<=$1 OR created_at<=$2)
 UNION SELECT equipment_workplace_id FROM sys_equipment_attempts
 WHERE closed_at IS NULL AND lease_until<=$1
 UNION SELECT equipment_workplace_id FROM sys_equipment_jobs WHERE status='claimed' AND start_before<=$1
 UNION SELECT j.equipment_workplace_id FROM sys_equipment_jobs j
 JOIN sys_equipment_workplaces w ON w.id=j.equipment_workplace_id
 JOIN sys_equipment_devices d ON d.id=j.equipment_device_id
 WHERE `+invalidProbe+`
 ORDER BY 1`, s.clock.Now(), s.clock.Now().Add(-5*time.Second))
	if err != nil {
		return nil, dbError("find equipment work", err)
	}
	return pgx.CollectRows(rows, pgx.RowTo[id.ID])
}

func (s *Store) Maintain(ctx context.Context, place id.ID) (bool, error) {
	q := query(ctx)
	var locked bool
	if err := q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM sys_equipment_workplaces WHERE id=$1 FOR UPDATE SKIP LOCKED)`, place).Scan(&locked); err != nil || !locked {
		return false, err
	}
	now := s.clock.Now()
	_, err := q.Exec(ctx, `WITH expired AS (
 UPDATE sys_equipment_pairings SET status='expired' WHERE equipment_workplace_id=$1
 AND status IN ('issued','pending') AND expires_at<=$2 RETURNING equipment_agent_id)
 UPDATE sys_equipment_agents SET status='revoked',generation=generation+1 WHERE status='pending' AND id IN(SELECT equipment_agent_id FROM expired)`, place, now)
	if err != nil {
		return false, dbError("expire equipment pairings", err)
	}
	rows, err := q.Query(ctx, `SELECT j.id,j.version,a.id,j.status IN ('queued','claimed') AND j.start_before<=$2,(`+invalidProbe+`)
 FROM sys_equipment_jobs j
 JOIN sys_equipment_workplaces w ON w.id=j.equipment_workplace_id
 JOIN sys_equipment_devices d ON d.id=j.equipment_device_id
 LEFT JOIN sys_equipment_attempts a ON a.equipment_job_id=j.id AND a.closed_at IS NULL
 WHERE j.equipment_workplace_id=$1 AND ((j.status IN ('queued','claimed') AND j.start_before<=$2) OR a.lease_until<=$2 OR (`+invalidProbe+`))
 ORDER BY j.id LIMIT 100 FOR UPDATE OF j`, place, now)
	if err != nil {
		return false, dbError("find due attempts", err)
	}
	changes, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (e.Change, error) {
		var deadline, invalid bool
		var attempt *id.ID
		c := e.Change{Action: e.LeaseExpired, CorrelationID: id.New()}
		err := row.Scan(&c.JobID, &c.Version, &attempt, &deadline, &invalid)
		if attempt != nil {
			c.AttemptID = *attempt
		}
		if invalid {
			c.Action = e.TargetChanged
		} else if deadline {
			c.Action = e.Deadline
		}
		return c, err
	})
	if err != nil {
		return false, err
	}
	for _, c := range changes {
		if err = s.Apply(ctx, c); err != nil {
			return false, err
		}
	}
	var wake bool
	err = q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM sys_equipment_jobs j
 JOIN sys_equipment_workplaces w ON w.id=j.equipment_workplace_id
 JOIN sys_equipment_devices d ON d.id=j.equipment_device_id
 WHERE w.id=$1 AND w.enabled AND w.binding_version=j.binding_version AND d.status='active'
 AND d.settings_version=j.settings_version AND j.owner='platform' AND j.operation IN ('device.status','marking.check')
 AND j.status='queued' AND j.start_before>$2 AND (j.created_at<=$3 OR $4))`, place, now, now.Add(-5*time.Second), len(changes) > 0).Scan(&wake)
	return wake, dbError("check equipment backlog", err)
}
