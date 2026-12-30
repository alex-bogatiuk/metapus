package equipment_repo

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	e "github.com/alex-bogatiuk/metapus/internal/domain/equipment"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/secretbox"
)

var _ e.Bindings = (*Store)(nil)

// A nil user means the application has granted management access. Lock
// separately so a waiter sees the preceding transaction's new assignments.
func (s *Store) Places(ctx context.Context, user, place id.ID, lock bool) ([]e.Place, error) {
	q := query(ctx)
	if lock {
		var uid id.ID
		err := q.QueryRow(ctx, `SELECT id FROM sys_equipment_workplaces WHERE id=$1 FOR UPDATE`, place).Scan(&uid)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, dbError("lock workplace", err)
		}
	}
	rows, err := q.Query(ctx, `SELECT w.id,w.organization_id,w.code,w.name,w.enabled,w.binding_version,
    ARRAY(SELECT user_id FROM sys_equipment_assignments WHERE equipment_workplace_id=w.id ORDER BY user_id),
    a.id,p.id,p.equipment_agent_id
    FROM sys_equipment_workplaces w
    JOIN cat_organizations o ON o.id=w.organization_id AND NOT o.is_folder AND NOT o.deletion_mark
    LEFT JOIN sys_equipment_agents a ON a.equipment_workplace_id=w.id AND a.status='active'
    LEFT JOIN sys_equipment_pairings p ON p.equipment_workplace_id=w.id AND p.status='pending' AND p.expires_at>$3
    WHERE ($1::uuid IS NULL OR w.id=$1) AND ($2::uuid IS NULL OR
       (w.enabled AND EXISTS (SELECT 1 FROM sys_equipment_assignments WHERE equipment_workplace_id=w.id AND user_id=$2)))
    ORDER BY w.code,w.id`, optional(place), optional(user), s.clock.Now())
	if err != nil {
		return nil, dbError("list workplaces", err)
	}
	defer rows.Close()
	var out []e.Place
	for rows.Next() {
		var p e.Place
		var agent, pair, pending *id.ID
		if err := rows.Scan(&p.ID, &p.OrganizationID, &p.Code, &p.Name, &p.Enabled, &p.Version, &p.Users, &agent, &pair, &pending); err != nil {
			return nil, err
		}
		if agent != nil {
			p.ActiveAgent = *agent
		}
		if pair != nil {
			p.PendingPairing = *pair
			p.PendingAgent = *pending
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (*Store) SavePlace(ctx context.Context, p e.Place) error {
	q := query(ctx)
	if p.Version > 0 {
		tag, err := q.Exec(ctx, `UPDATE sys_equipment_workplaces SET code=$2,name=$3,enabled=$4,binding_version=binding_version+1
        WHERE id=$1 AND binding_version=$5`, p.ID, p.Code, p.Name, p.Enabled, p.Version)
		if err != nil {
			return dbError("update workplace", err)
		}
		if tag.RowsAffected() != 1 {
			return apperror.NewConcurrentModification("equipment", p.ID)
		}
		if _, err = q.Exec(ctx, `DELETE FROM sys_equipment_assignments WHERE equipment_workplace_id=$1`, p.ID); err != nil {
			return dbError("replace assignments", err)
		}
	}
	if len(p.Users) == 0 {
		return nil
	}
	tag, err := q.Exec(ctx, `INSERT INTO sys_equipment_assignments(equipment_workplace_id,user_id)
    SELECT $1,id FROM auth_users WHERE id=ANY($2::uuid[]) AND is_active AND NOT deletion_mark ORDER BY id FOR SHARE`, p.ID, p.Users)
	if err != nil {
		return dbError("assign users", err)
	}
	if tag.RowsAffected() != int64(len(p.Users)) {
		return apperror.NewValidation("Проверьте список пользователей рабочего места")
	}
	return nil
}

func (*Store) Enrollment(ctx context.Context, pair id.ID, lock bool) (e.Enrollment, error) {
	sql := `SELECT equipment_workplace_id,initiator_user_id,code_digest,expires_at,status,equipment_agent_id,tries
    FROM sys_equipment_pairings WHERE id=$1`
	if lock {
		sql += " FOR UPDATE"
	}
	var p e.Enrollment
	var agent *id.ID
	p.ID = pair
	var digest []byte
	err := query(ctx).QueryRow(ctx, sql, pair).Scan(&p.WorkplaceID, &p.InitiatorID, &digest, &p.ExpiresAt, &p.Status, &agent, &p.Tries)
	if errors.Is(err, pgx.ErrNoRows) {
		return e.Enrollment{}, nil
	}
	if agent != nil {
		p.AgentID = *agent
	}
	copy(p.CodeDigest[:], digest)
	return p, dbError("read enrollment", err)
}

func (*Store) InvalidatePairings(ctx context.Context, place id.ID) error {
	_, err := query(ctx).Exec(ctx, `WITH removed AS (
    UPDATE sys_equipment_pairings SET status='revoked' WHERE equipment_workplace_id=$1 AND status IN ('issued','pending')
    RETURNING equipment_agent_id)
    UPDATE sys_equipment_agents SET status='revoked',generation=generation+1 WHERE id IN (SELECT equipment_agent_id FROM removed) AND status='pending'`, place)
	return dbError("invalidate equipment pairings", err)
}

func (*Store) SetPairing(ctx context.Context, pair id.ID, status string, agent id.ID, tries int) error {
	_, err := query(ctx).Exec(ctx, `UPDATE sys_equipment_pairings SET status=$2,equipment_agent_id=$3,tries=$4 WHERE id=$1`, pair, status, optional(agent), tries)
	return dbError("update pairing", err)
}

func (*Store) Installation(ctx context.Context, agent id.ID, lock bool) (e.Installation, error) {
	sql := `SELECT equipment_workplace_id,secret_digest,generation,status FROM sys_equipment_agents WHERE id=$1`
	if lock {
		sql += " FOR UPDATE"
	}
	var a e.Installation
	a.ID = agent
	var digest []byte
	err := query(ctx).QueryRow(ctx, sql, agent).Scan(&a.WorkplaceID, &digest, &a.Generation, &a.Status)
	if errors.Is(err, pgx.ErrNoRows) {
		return e.Installation{}, nil
	}
	copy(a.SecretDigest[:], digest)
	return a, dbError("read equipment agent", err)
}

func (*Store) Activate(ctx context.Context, agent id.ID) error {
	tag, err := query(ctx).Exec(ctx, `UPDATE sys_equipment_agents SET status='active' WHERE id=$1 AND status='pending'`, agent)
	if err != nil {
		return dbError("activate installation", err)
	}
	if tag.RowsAffected() != 1 {
		return apperror.NewConflict("Заявка недействительна")
	}
	return nil
}

func (*Store) Rotate(ctx context.Context, agent id.ID, digest [32]byte) error {
	tag, err := query(ctx).Exec(ctx, `UPDATE sys_equipment_agents SET secret_digest=$2,generation=generation+1
    WHERE id=$1 AND status='active' AND NOT EXISTS(SELECT 1 FROM sys_equipment_attempts WHERE equipment_agent_id=$1 AND closed_at IS NULL)`, agent, digest[:])
	if err != nil {
		return dbError("rotate installation", err)
	}
	if tag.RowsAffected() != 1 {
		return apperror.NewConflict("Завершите текущие попытки перед ротацией")
	}
	return nil
}

// The workplace is exclusively locked before job rows. Finishers lock a job
// before its agent, so revocation must also take the agent lock last.
func (s *Store) Revoke(ctx context.Context, agent, actor id.ID) error {
	q := query(ctx)
	rows, err := q.Query(ctx, `SELECT j.id,t.id,j.version FROM sys_equipment_jobs j
    JOIN sys_equipment_attempts t ON t.equipment_job_id=j.id
    WHERE t.equipment_agent_id=$1 AND t.closed_at IS NULL ORDER BY j.id FOR UPDATE OF j,t`, agent)
	if err != nil {
		return dbError("lock active attempts", err)
	}
	changes, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (e.Change, error) {
		c := e.Change{Action: e.AgentRevoked, UserID: actor, CorrelationID: id.New()}
		err := row.Scan(&c.JobID, &c.AttemptID, &c.Version)
		return c, err
	})
	if err != nil {
		return err
	}
	for _, c := range changes {
		if err = s.Apply(ctx, c); err != nil {
			return err
		}
	}
	// Fence queued commands for the previous binding, even if a new
	// installation later advertises exactly the same physical device.
	var place id.ID
	if _, err = q.Exec(ctx, `UPDATE sys_equipment_devices SET status='disabled',settings_version=settings_version+1
        WHERE status<>'disabled' AND equipment_workplace_id=(SELECT equipment_workplace_id FROM sys_equipment_agents WHERE id=$1 AND status='active')`, agent); err != nil {
		return dbError("retire installation devices", err)
	}
	err = q.QueryRow(ctx, `UPDATE sys_equipment_agents SET status='revoked',generation=generation+1
        WHERE id=$1 AND status IN ('active','pending') RETURNING equipment_workplace_id`, agent).Scan(&place)
	if errors.Is(err, pgx.ErrNoRows) {
		return apperror.NewConflict("Установка уже отозвана")
	}
	if err != nil {
		return dbError("revoke installation", err)
	}
	if _, err = q.Exec(ctx, `UPDATE sys_equipment_workplaces SET binding_version=binding_version+1 WHERE id=$1`, place); err != nil {
		return dbError("invalidate equipment binding", err)
	}
	_, err = q.Exec(ctx, `UPDATE sys_equipment_pairings SET status='revoked' WHERE equipment_agent_id=$1`, agent)
	return dbError("revoke pairing", err)
}

func (*Store) Users(ctx context.Context, search string, ids []id.ID) ([]e.UserCard, error) {
	q := query(ctx)
	pattern := ""
	if search != "" {
		pattern = "%" + search + "%"
	}
	rows, err := q.Query(ctx, `SELECT id, email,
    COALESCE(NULLIF(BTRIM(CONCAT_WS(' ', first_name, last_name)), ''), email) AS display_name,
    is_active
    FROM (
        (SELECT id, email, first_name, last_name, is_active FROM auth_users
         WHERE NOT deletion_mark AND is_active
         AND ($1 = '' OR email ILIKE $1 OR first_name ILIKE $1 OR last_name ILIKE $1 OR CONCAT_WS(' ', first_name, last_name) ILIKE $1)
         ORDER BY email, id LIMIT 100)
        UNION
        (SELECT id, email, first_name, last_name, is_active FROM auth_users
         WHERE NOT deletion_mark AND id = ANY($2::uuid[]))
    ) u
    ORDER BY display_name, email, id`, pattern, ids)
	if err != nil {
		return nil, dbError("list equipment users", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (e.UserCard, error) {
		var u e.UserCard
		err := row.Scan(&u.ID, &u.Email, &u.DisplayName, &u.Active)
		return u, err
	})
}

func (*Store) Diagnostics(ctx context.Context, place, after id.ID) ([]e.State, error) {
	rows, err := query(ctx).Query(ctx, `SELECT id,operation,status,version,created_at,cancel_requested_at IS NOT NULL FROM sys_equipment_jobs
    WHERE equipment_workplace_id=$1 AND owner='platform' AND operation IN ('device.status','label.print','marking.check')
    AND ($2::uuid IS NULL OR id<$2) ORDER BY id DESC LIMIT 51`, place, optional(after))
	if err != nil {
		return nil, dbError("list equipment diagnostics", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (e.State, error) {
		var s e.State
		s.WorkplaceID = place
		err := row.Scan(&s.ID, &s.Operation, &s.Status, &s.Version, &s.CreatedAt, &s.CancelRequested)
		return s, err
	})
}

func (*Store) DiagnosticResult(ctx context.Context, job id.ID, version int64) ([]byte, error) {
	var sealed []byte
	err := query(ctx).QueryRow(ctx, `SELECT result_sealed FROM sys_equipment_jobs
    WHERE id=$1 AND version=$2 AND owner='platform' AND operation IN ('device.status','label.print','marking.check')`, job, version).Scan(&sealed)
	if err != nil {
		return nil, dbError("read diagnostic result", err)
	}
	if len(sealed) == 0 {
		return nil, nil
	}
	return secretbox.Open(sealed)
}

// Devices returns the current inventory, including unconfirmed candidates.
// Historical rows remain referenced by their jobs after removal.
func (*Store) Devices(ctx context.Context, place id.ID, lock bool) ([]e.Device, error) {
	sql := `SELECT id,physical_key,adapter,capabilities,status,settings_version
    FROM sys_equipment_devices WHERE equipment_workplace_id=$1 AND status<>'disabled' ORDER BY id`
	if lock {
		sql += " FOR UPDATE"
	}
	rows, err := query(ctx).Query(ctx, sql, place)
	if err != nil {
		return nil, dbError("read inventory", err)
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (e.Device, error) {
		d := e.Device{WorkplaceID: place}
		err := row.Scan(&d.ID, &d.PhysicalKey, &d.Adapter, &d.Capabilities, &d.State, &d.SettingsVersion)
		return d, err
	})
}

func (*Store) SetDeviceState(ctx context.Context, d e.Device, next e.DeviceState) error {
	tag, err := query(ctx).Exec(ctx, `UPDATE sys_equipment_devices SET status=$4,settings_version=settings_version+1
    WHERE equipment_workplace_id=$1 AND id=$2 AND settings_version=$3`, d.WorkplaceID, d.ID, d.SettingsVersion, next)
	if err != nil {
		return dbError("update equipment device", err)
	}
	if tag.RowsAffected() != 1 {
		return apperror.NewConcurrentModification("equipment_device", d.ID)
	}
	return nil
}
