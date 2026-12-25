//go:build integration

package configuration_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/configuration"
	"github.com/alex-bogatiuk/metapus/internal/configuration/none"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/migration"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
)

func TestMigrationOptionsSyncPermissionsAndCheckRegisters(t *testing.T) {
	type record struct {
		information.RecordBase
		Scope string `db:"scope" json:"scope" register:"dimension"`
		Value bool   `db:"value" json:"value" register:"resource"`
	}
	register := information.New[record](information.Definition{
		Key: "migration_probe", Label: "Migration probe", Table: "reg_migration_probe",
		Periodicity: information.NonPeriodic, Mode: information.Independent,
	})
	const permission = "report:migration_probe:read"
	cfg := configuration.WithRegister(none.New(), func(reg *v1.FactoryRegistry) {
		reg.RegisterInformation(register)
		reg.RegisterDataset(&schema.Dataset{Key: "migration_probe", Name: "Migration probe", Permission: permission})
	})
	pool := testsupport.NewSecurityTenants(t)[0].Pool
	ctx := t.Context()
	dsn := pool.Config().ConnString()
	_, err := pool.Exec(ctx, migration.InformationDDL(register.Schema()))
	require.NoError(t, err)

	result, err := migration.Run(dsn, configuration.MigrationOptions(cfg)...)
	require.NoError(t, err, result.Output)
	require.Contains(t, result.Output, "[registers] 1 information registers match their tables")
	var granted bool
	require.NoError(t, pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM auth_permissions p
			JOIN auth_role_permissions rp ON rp.permission_id = p.id
			JOIN auth_roles r ON r.id = rp.role_id
			WHERE p.code = $1 AND r.code = 'admin'
		)
	`, permission).Scan(&granted))
	require.True(t, granted)

	_, err = pool.Exec(ctx, `ALTER TABLE reg_migration_probe DROP COLUMN value`)
	require.NoError(t, err)
	_, err = migration.Run(dsn, configuration.MigrationOptions(cfg)...)
	require.ErrorContains(t, err, "register migration_probe does not match its table")
}
