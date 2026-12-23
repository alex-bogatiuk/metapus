//go:build integration

package auth_repo

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

// The migration run syncs declared permissions without a description. The access
// matrix reads the whole list and each role's own, so both must accept them.
func TestPermissionsWithoutDescriptionAreRead(t *testing.T) {
	dsn := os.Getenv("METAPUS_TEST_DATABASE_DSN")
	require.NotEmpty(t, dsn, "explicit disposable PostgreSQL database is required")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, dsn)
	require.NoError(t, err)
	defer pool.Close()

	var code string
	var roleID id.ID
	require.NoError(t, pool.QueryRow(ctx, `
		SELECT p.code, rp.role_id FROM auth_permissions p
		JOIN auth_role_permissions rp ON rp.permission_id = p.id
		WHERE p.description IS NULL ORDER BY p.code LIMIT 1`).Scan(&code, &roleID),
		"the migrated schema must have a granted permission without a description")
	var total, granted int
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM auth_permissions`).Scan(&total))
	require.NoError(t, pool.QueryRow(ctx, `SELECT count(*) FROM auth_role_permissions WHERE role_id = $1`, roleID).Scan(&granted))
	ctx = tenant.WithTxManager(ctx, postgres.NewTxManagerFromRawPool(pool))

	t.Run("all", func(t *testing.T) {
		permissions, err := NewPermissionRepo().List(ctx)
		require.NoError(t, err)
		require.Len(t, permissions, total)
	})
	t.Run("of a role", func(t *testing.T) {
		permissions, err := NewRoleRepo().LoadPermissions(ctx, roleID)
		require.NoError(t, err)
		require.Len(t, permissions, granted)
	})
	t.Run("by code", func(t *testing.T) {
		permission, err := NewPermissionRepo().GetByCode(ctx, code)
		require.NoError(t, err)
		require.Equal(t, code, permission.Code)
		require.Empty(t, permission.Description)
	})
}
