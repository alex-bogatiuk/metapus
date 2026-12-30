// Package equipment_repo stores equipment in the current tenant transaction.
// Only Contacts uses the separate metadata database.
package equipment_repo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/equipment"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/secretbox"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/platform/envconfig"
)

type Store struct {
	clock   equipment.Clock
	options *options.Service
}

var _ equipment.Repository = (*Store)(nil)

type wallClock struct{}

func (wallClock) Now() time.Time { return time.Now().UTC() }

func New(opts *options.Service, clock equipment.Clock) *Store {
	if clock == nil {
		clock = wallClock{}
	}
	return &Store{clock: clock, options: opts}
}

// Hold the tenant switch through commit. The deployment switch stops new
// work, but never blocks an outstanding result or a reconciliation.
func (s *Store) allowDispatch(ctx context.Context) error {
	env := envconfig.New()
	allowed := env.Bool("EQUIPMENT_DISPATCH_ENABLED", false)
	if env.Err() != nil || !allowed || s.options == nil {
		return apperror.NewConflict("Выдача заданий оборудования отключена на сервере")
	}
	enabled, err := s.options.Hold(ctx, equipment.OptionKey)
	if err != nil {
		return err
	}
	if !enabled {
		return apperror.NewOptionDisabled(equipment.OptionKey, "Подключаемое оборудование", "Оборудование")
	}
	return secretbox.Ready()
}

func dbError(op string, err error) error {
	if err == nil {
		return nil
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		switch pg.Code {
		case "23505", "23503":
			return apperror.NewConflict("Запись оборудования уже существует или связана с другим объектом").WithCause(err)
		case "23514", "23502":
			return apperror.NewValidation("Проверьте параметры оборудования").WithCause(err)
		}
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return apperror.NewConflict("Запись оборудования недоступна или изменилась")
	}
	return fmt.Errorf("%s: %w", op, err)
}

func query(ctx context.Context) postgres.Querier {
	return postgres.MustGetTxManager(ctx).GetQuerier(ctx)
}

func (*Store) CreateWorkplace(ctx context.Context, w equipment.Workplace) error {
	tag, err := query(ctx).Exec(ctx, `INSERT INTO sys_equipment_workplaces (id,organization_id,code,name)
        SELECT $1,id,$3,$4 FROM cat_organizations WHERE id=$2 AND NOT deletion_mark AND NOT is_folder FOR SHARE`,
		w.ID, w.OrganizationID, w.Code, w.Name)
	if err == nil && tag.RowsAffected() != 1 {
		return apperror.NewValidation("Выберите действующую организацию")
	}
	return dbError("create equipment workplace", err)
}

func (*Store) Assign(ctx context.Context, workplace, user id.ID) error {
	_, err := query(ctx).Exec(ctx, `INSERT INTO sys_equipment_assignments (equipment_workplace_id,user_id) VALUES ($1,$2)`, workplace, user)
	return dbError("assign equipment workplace", err)
}

func (s *Store) IssuePairing(ctx context.Context, p equipment.Pairing) error {
	if !s.clock.Now().Before(p.ExpiresAt) || p.CodeDigest == [32]byte{} {
		return apperror.NewValidation("Проверьте параметры привязки")
	}
	// Do not hand a replacement installation an unresolved device.
	var blocked bool
	if err := query(ctx).QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM sys_equipment_jobs
        WHERE equipment_workplace_id=$1 AND status IN ('running','uncertain'))`, p.WorkplaceID).Scan(&blocked); err != nil {
		return dbError("check replacement", err)
	}
	if blocked {
		return apperror.NewConflict("Сначала завершите сверку заданий рабочего места")
	}
	_, err := query(ctx).Exec(ctx, `INSERT INTO sys_equipment_pairings
        (id,equipment_workplace_id,initiator_user_id,code_digest,expires_at) VALUES ($1,$2,$3,$4,$5)`,
		p.ID, p.WorkplaceID, p.InitiatorID, p.CodeDigest[:], p.ExpiresAt)
	return dbError("issue equipment pairing", err)
}

func (*Store) RegisterAgent(ctx context.Context, a equipment.Agent) error {
	if a.SecretDigest == [32]byte{} {
		return apperror.NewValidation("Не задано проверочное значение установки")
	}
	_, err := query(ctx).Exec(ctx, `INSERT INTO sys_equipment_agents
        (id,equipment_workplace_id,secret_digest) VALUES ($1,$2,$3)`, a.ID, a.WorkplaceID, a.SecretDigest[:])
	return dbError("register equipment agent", err)
}

func (*Store) RegisterDevice(ctx context.Context, d equipment.Device) error {
	_, err := query(ctx).Exec(ctx, `INSERT INTO sys_equipment_devices
        (id,equipment_workplace_id,physical_key,adapter,capabilities,status) VALUES ($1,$2,$3,$4,$5,$6)`,
		d.ID, d.WorkplaceID, d.PhysicalKey, d.Adapter, d.Capabilities, d.State)
	return dbError("register equipment device", err)
}

// Contacts accepts only the control-plane querier. Heartbeats never open
// a tenant pool, and delayed batches cannot roll version or time back.
type Contacts struct{ Meta postgres.Querier }

var _ equipment.Contacts = Contacts{}

func (c Contacts) Observe(ctx context.Context, v equipment.Contact) error {
	if v.LastSeen.IsZero() || id.IsNil(v.AgentID) {
		return apperror.NewValidation("Не задан контакт агента")
	}
	_, err := c.Meta.Exec(ctx, `INSERT INTO equipment_contacts(tenant_id,agent_id,last_seen_at,agent_version)
        VALUES ($1,$2,$3,$4) ON CONFLICT (tenant_id,agent_id) DO UPDATE
        SET last_seen_at=excluded.last_seen_at, agent_version=excluded.agent_version
        WHERE equipment_contacts.last_seen_at < excluded.last_seen_at`, v.TenantID, v.AgentID, v.LastSeen, v.Version)
	return dbError("observe equipment agent", err)
}

func (c Contacts) LastContact(ctx context.Context, tenantID, agentID id.ID) (equipment.Contact, error) {
	v := equipment.Contact{TenantID: tenantID, AgentID: agentID}
	err := c.Meta.QueryRow(ctx, `SELECT last_seen_at,agent_version FROM equipment_contacts
        WHERE tenant_id=$1 AND agent_id=$2`, tenantID, agentID).Scan(&v.LastSeen, &v.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return v, nil
	}
	return v, dbError("read equipment contact", err)
}

func (c Contacts) Latest(ctx context.Context, tenantID id.ID, agents []id.ID) (map[id.ID]equipment.Contact, error) {
	rows, err := c.Meta.Query(ctx, `SELECT agent_id,last_seen_at,agent_version FROM equipment_contacts WHERE tenant_id=$1 AND agent_id=ANY($2::uuid[])`, tenantID, agents)
	if err != nil {
		return nil, dbError("read equipment contacts", err)
	}
	defer rows.Close()
	contacts := make(map[id.ID]equipment.Contact, len(agents))
	for rows.Next() {
		v := equipment.Contact{TenantID: tenantID}
		if err = rows.Scan(&v.AgentID, &v.LastSeen, &v.Version); err != nil {
			return nil, err
		}
		contacts[v.AgentID] = v
	}
	return contacts, rows.Err()
}
