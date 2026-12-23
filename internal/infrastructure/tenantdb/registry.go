package tenantdb

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/georgysavva/scany/v2/pgxscan"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	tenantcore "github.com/alex-bogatiuk/metapus/internal/core/tenant"
)

// tenantColumns is the shared SELECT column list for all tenant queries.
// Update this constant when adding new columns to the tenants table.
const tenantColumns = `id, slug, display_name, db_name, db_host, db_port,
	       status, schema_version, configuration,
	       configuration_schema_version, addon, addon_schema_version, provisioning_stage,
	       provisioning_error, provisioned_at, created_at, updated_at`

// PostgresRegistry implements tenantcore.Registry using meta-database PostgreSQL.
type PostgresRegistry struct {
	pool  *pgxpool.Pool
	actor string
}

func NewPostgresRegistry(pool *pgxpool.Pool) *PostgresRegistry {
	return &PostgresRegistry{pool: pool}
}

// WithActor returns the registry that changes tenants on behalf of actor, the
// name recorded in their history. Without one a change is refused.
func (r *PostgresRegistry) WithActor(actor string) *PostgresRegistry {
	return &PostgresRegistry{pool: r.pool, actor: strings.TrimSpace(actor)}
}

// changeTenant runs change in a transaction and records the operation it
// returns in the tenant's history; an empty action records nothing.
func (r *PostgresRegistry) changeTenant(
	ctx context.Context,
	tenantID, what string,
	change func(pgx.Tx) (tenantcore.AuditAction, map[string]any, error),
) error {
	if r.actor == "" {
		return fmt.Errorf("%s: the registry was given no actor to record", what)
	}
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		action, details, err := change(tx)
		if err != nil || action == "" {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO tenant_audit (tenant_id, action, actor, details)
			VALUES ($1, $2, $3, $4)
		`, tenantID, action, r.actor, details); err != nil {
			return fmt.Errorf("audit %s: %w", what, err)
		}
		return nil
	})
}

// History returns the operations on the tenant, oldest first.
func (r *PostgresRegistry) History(ctx context.Context, tenantID string) ([]tenantcore.AuditEntry, error) {
	var entries []tenantcore.AuditEntry
	err := pgxscan.Select(ctx, r.pool, &entries, `
		SELECT action, actor, details::text AS details, created_at
		FROM tenant_audit
		WHERE tenant_id = $1
		ORDER BY id
	`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("list tenant history: %w", err)
	}
	return entries, nil
}

func (r *PostgresRegistry) GetByID(ctx context.Context, tenantID string) (*tenantcore.Tenant, error) {
	var t tenantcore.Tenant
	err := pgxscan.Get(ctx, r.pool, &t, `
		SELECT `+tenantColumns+`
		FROM tenants
		WHERE id = $1
	`, tenantID)
	if err != nil {
		if pgxscan.NotFound(err) {
			return nil, tenantcore.ErrTenantNotFound
		}
		return nil, fmt.Errorf("get tenant by id: %w", err)
	}
	return &t, nil
}

func (r *PostgresRegistry) GetBySlug(ctx context.Context, slug string) (*tenantcore.Tenant, error) {
	var t tenantcore.Tenant
	err := pgxscan.Get(ctx, r.pool, &t, `
		SELECT `+tenantColumns+`
		FROM tenants
		WHERE lower(slug) = lower($1)
	`, slug)
	if err != nil {
		if pgxscan.NotFound(err) {
			return nil, tenantcore.ErrTenantNotFound
		}
		return nil, fmt.Errorf("get tenant by slug: %w", err)
	}
	return &t, nil
}

func (r *PostgresRegistry) ListActive(ctx context.Context) ([]*tenantcore.Tenant, error) {
	var tenants []*tenantcore.Tenant
	err := pgxscan.Select(ctx, r.pool, &tenants, `
		SELECT `+tenantColumns+`
		FROM tenants
		WHERE status = $1
		ORDER BY slug
	`, tenantcore.StatusActive)
	if err != nil {
		return nil, fmt.Errorf("list active tenants: %w", err)
	}
	return tenants, nil
}

func (r *PostgresRegistry) ListAll(ctx context.Context) ([]*tenantcore.Tenant, error) {
	var tenants []*tenantcore.Tenant
	err := pgxscan.Select(ctx, r.pool, &tenants, `
		SELECT `+tenantColumns+`
		FROM tenants
		ORDER BY slug
	`)
	if err != nil {
		return nil, fmt.Errorf("list tenants: %w", err)
	}
	return tenants, nil
}

func (r *PostgresRegistry) Create(ctx context.Context, t *tenantcore.Tenant) error {
	if t == nil {
		return fmt.Errorf("tenant is nil")
	}
	if t.Status == "" {
		t.Status = tenantcore.StatusProvisioning
	}
	input := tenantcore.CreateTenantInput{
		Configuration: t.Configuration,
		AddOn:         t.AddOn,
		Slug:          t.Slug,
		DisplayName:   t.DisplayName,
		DBHost:        t.DBHost,
		DBPort:        t.DBPort,
	}
	if err := input.Validate(); err != nil {
		return fmt.Errorf("validate tenant: %w", err)
	}
	t.Slug = input.Slug
	t.DisplayName = input.DisplayName
	t.DBHost = input.DBHost
	t.DBPort = input.DBPort
	if t.DBName == "" || len(t.DBName) > 63 || strings.ContainsRune(t.DBName, 0) {
		return fmt.Errorf("validate tenant: database name must be 1-63 bytes without null characters")
	}

	if t.ID == "" {
		t.ID = id.New().String()
	}
	if t.Status == tenantcore.StatusProvisioning && t.ProvisioningStage == "" {
		t.ProvisioningStage = tenantcore.ProvisioningStageReserved
	}
	if t.Status == tenantcore.StatusActive && t.ProvisionedAt == nil {
		now := time.Now().UTC()
		t.ProvisionedAt = &now
	}

	return r.changeTenant(ctx, t.ID, "tenant creation", func(tx pgx.Tx) (tenantcore.AuditAction, map[string]any, error) {
		_, err := tx.Exec(ctx, `
			INSERT INTO tenants (
				id, slug, display_name, db_name, db_host, db_port, status,
				provisioning_stage, provisioning_error, provisioned_at, configuration, addon,
				schema_version, configuration_schema_version, addon_schema_version
			)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
		`, t.ID, t.Slug, t.DisplayName, t.DBName, t.DBHost, t.DBPort, t.Status,
			t.ProvisioningStage, t.ProvisioningError, t.ProvisionedAt, t.Configuration, t.AddOn,
			t.SchemaVersion, t.ConfigurationSchemaVersion, t.AddOnSchemaVersion)
		if err != nil {
			return "", nil, fmt.Errorf("create tenant: %w", err)
		}
		action := tenantcore.AuditRegistered
		if t.Status == tenantcore.StatusProvisioning {
			action = tenantcore.AuditProvisioningStarted
		}
		return action, map[string]any{"stage": t.ProvisioningStage}, nil
	})
}

func (r *PostgresRegistry) WithProvisioningLock(
	ctx context.Context,
	slug string,
	fn func(context.Context) error,
) (err error) {
	conn, err := r.pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("acquire provisioning lock connection: %w", err)
	}
	defer conn.Release()

	lockKey := "metapus:tenant-provision:" + slug
	if _, err = conn.Exec(ctx, `SELECT pg_advisory_lock(hashtextextended($1, 0))`, lockKey); err != nil {
		return fmt.Errorf("lock tenant provisioning: %w", err)
	}
	defer func() {
		_, unlockErr := conn.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock(hashtextextended($1, 0))`, lockKey)
		if unlockErr != nil {
			err = errors.Join(err, fmt.Errorf("unlock tenant provisioning: %w", unlockErr))
		}
	}()

	return fn(ctx)
}

func (r *PostgresRegistry) SetProvisioningStage(
	ctx context.Context,
	tenantID string,
	stage tenantcore.ProvisioningStage,
) error {
	tag, err := r.pool.Exec(ctx, `
		UPDATE tenants
		SET status = $2, provisioning_stage = $3, provisioning_error = ''
		WHERE id = $1 AND status IN ($2, $4, $5)
	`, tenantID, tenantcore.StatusProvisioning, stage, tenantcore.StatusProvisionFailed, tenantcore.StatusActive)
	if err != nil {
		return fmt.Errorf("set tenant provisioning stage: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return tenantcore.ErrTenantNotFound
	}
	return nil
}

func (r *PostgresRegistry) MarkProvisioningFailed(
	ctx context.Context,
	tenantID string,
	stage tenantcore.ProvisioningStage,
	message string,
) error {
	return r.changeTenant(ctx, tenantID, "tenant provisioning failure", func(tx pgx.Tx) (tenantcore.AuditAction, map[string]any, error) {
		tag, err := tx.Exec(ctx, `
			UPDATE tenants
			SET status = $2, provisioning_stage = $3, provisioning_error = $4
			WHERE id = $1 AND status IN ($5, $2)
		`, tenantID, tenantcore.StatusProvisionFailed, stage, message, tenantcore.StatusProvisioning)
		if err != nil {
			return "", nil, fmt.Errorf("mark tenant provisioning failed: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return "", nil, tenantcore.ErrTenantNotFound
		}
		return tenantcore.AuditProvisioningFailed, map[string]any{"stage": stage, "error": message}, nil
	})
}

func (r *PostgresRegistry) MarkProvisioned(ctx context.Context, tenantID string, schema tenantcore.Schema) error {
	return r.changeTenant(ctx, tenantID, "tenant provisioning completion", func(tx pgx.Tx) (tenantcore.AuditAction, map[string]any, error) {
		tag, err := tx.Exec(ctx, `
			UPDATE tenants
			SET status = $2,
			    schema_version = $3,
			    provisioning_stage = $4,
			    provisioning_error = '',
			    provisioned_at = NOW(),
			    configuration = $6,
			    configuration_schema_version = $7,
			    addon = $8,
			    addon_schema_version = $9
			WHERE id = $1 AND status = $5 AND configuration = $6 AND addon IN ('', $8)
		`, tenantID, tenantcore.StatusActive, schema.Version, tenantcore.ProvisioningStageComplete, tenantcore.StatusProvisioning,
			schema.Configuration, schema.ConfigurationVersion, schema.AddOn, schema.AddOnVersion)
		if err != nil {
			return "", nil, fmt.Errorf("mark tenant provisioned: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return "", nil, tenantcore.ErrTenantNotFound
		}
		return tenantcore.AuditProvisioned, map[string]any{"schema": schema.Versions()}, nil
	})
}

func (r *PostgresRegistry) UpdateStatusByID(ctx context.Context, tenantID string, status tenantcore.Status) error {
	var action tenantcore.AuditAction
	var from tenantcore.Status
	switch status {
	case tenantcore.StatusSuspended:
		action, from = tenantcore.AuditSuspended, tenantcore.StatusActive
	case tenantcore.StatusActive:
		action, from = tenantcore.AuditActivated, tenantcore.StatusSuspended
	default:
		return fmt.Errorf("update tenant status: %s is set by provisioning", status)
	}
	return r.changeTenant(ctx, tenantID, "tenant status", func(tx pgx.Tx) (tenantcore.AuditAction, map[string]any, error) {
		current, err := lockTenant(ctx, tx, tenantID)
		if err != nil {
			return "", nil, err
		}
		if current.Status != from {
			return "", nil, fmt.Errorf("tenant %s is %s, not %s", tenantID, current.Status, from)
		}
		if _, err := tx.Exec(ctx, `UPDATE tenants SET status = $2 WHERE id = $1`, tenantID, status); err != nil {
			return "", nil, fmt.Errorf("update tenant status: %w", err)
		}
		return action, map[string]any{}, nil
	})
}

func (r *PostgresRegistry) UpdateSchema(ctx context.Context, tenantID string, schema tenantcore.Schema) error {
	return r.changeTenant(ctx, tenantID, "tenant schema", func(tx pgx.Tx) (tenantcore.AuditAction, map[string]any, error) {
		current, err := lockTenant(ctx, tx, tenantID)
		if err != nil {
			return "", nil, err
		}
		before := current.Schema()
		if before.Configuration != schema.Configuration || before.AddOn != "" && before.AddOn != schema.AddOn {
			return "", nil, fmt.Errorf("%w: tenant %s is %q, not %q", tenantcore.ErrConfigurationMismatch, tenantID, before.Stack(), schema.Stack())
		}
		if before == schema {
			return "", nil, nil
		}
		_, err = tx.Exec(ctx, `
			UPDATE tenants
			SET schema_version = $2,
			    configuration_schema_version = $3,
			    addon = $4,
			    addon_schema_version = $5
			WHERE id = $1
		`, tenantID, schema.Version, schema.ConfigurationVersion, schema.AddOn, schema.AddOnVersion)
		if err != nil {
			return "", nil, fmt.Errorf("update schema version: %w", err)
		}
		return tenantcore.AuditMigrated, map[string]any{"from": before.Versions(), "to": schema.Versions()}, nil
	})
}

// lockTenant reads the tenant for a change in tx.
func lockTenant(ctx context.Context, tx pgx.Tx, tenantID string) (*tenantcore.Tenant, error) {
	var t tenantcore.Tenant
	if err := pgxscan.Get(ctx, tx, &t, `SELECT `+tenantColumns+` FROM tenants WHERE id = $1 FOR UPDATE`, tenantID); err != nil {
		if pgxscan.NotFound(err) {
			return nil, tenantcore.ErrTenantNotFound
		}
		return nil, fmt.Errorf("lock tenant: %w", err)
	}
	return &t, nil
}

var _ tenantcore.Registry = (*PostgresRegistry)(nil)
