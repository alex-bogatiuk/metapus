//go:build integration

package migration

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/auth"
)

func roleGrants(t *testing.T, db *sql.DB, role string) (codes []string) {
	t.Helper()
	rows, err := db.Query(`SELECT p.code FROM auth_role_permissions rp
		JOIN auth_roles r ON r.id = rp.role_id JOIN auth_permissions p ON p.id = rp.permission_id
		WHERE r.code = $1 ORDER BY p.code`, role)
	require.NoError(t, err)
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var code string
		require.NoError(t, rows.Scan(&code))
		codes = append(codes, code)
	}
	require.NoError(t, rows.Err())
	return codes
}

func policyVersion(t *testing.T, db *sql.DB) (version int) {
	t.Helper()
	require.NoError(t, db.QueryRow(`SELECT version FROM auth_policy_state`).Scan(&version))
	return version
}

func TestDeclaredRolesFollowTheirDeclaration(t *testing.T) {
	db := migratedPermissionDB(t)
	ctx := t.Context()
	code := "role_" + strings.ToLower(id.Compact(id.New()))[:12]
	const (
		read, write = "catalog:contract:read", "catalog:contract:update"
		seeded      = "catalog:counterparty:read" // the accountant has it from the migration
	)
	declared := func(grants ...string) []auth.DeclaredRole {
		return []auth.DeclaredRole{
			{Code: auth.RoleAccountant, Grants: []string{auth.PermissionEventLogRead, seeded}},
			{Code: code, Name: "Кладовщик", Description: "Склад", Grants: grants},
		}
	}
	// Permissions of the system administration come from the permission sync.
	_, err := SyncPermissions(ctx, db, auth.SystemPermissions())
	require.NoError(t, err)
	before, accountant := policyVersion(t, db), roleGrants(t, db, auth.RoleAccountant)
	t.Cleanup(func() {
		_, _ = SyncRoles(t.Context(), db, nil)
		_, _ = db.Exec(`DELETE FROM auth_roles WHERE code LIKE 'role\_%'`)
	})

	synced, err := SyncRoles(ctx, db, declared(read, write))
	require.NoError(t, err)
	require.Equal(t, RoleSync{Created: 1, Granted: 3}, synced)
	require.Equal(t, []string{read, write}, roleGrants(t, db, code))
	require.Subset(t, roleGrants(t, db, auth.RoleAccountant), append(accountant, auth.PermissionEventLogRead))
	require.Equal(t, before+1, policyVersion(t, db), "issued tokens carry the old permissions")

	synced, err = SyncRoles(ctx, db, declared(read, write))
	require.NoError(t, err)
	require.Zero(t, synced)
	require.Equal(t, before+1, policyVersion(t, db), "nothing changed")

	// The declaration dropped a permission; the administrator's own grant stays.
	_, err = db.Exec(`INSERT INTO auth_role_permissions (role_id, permission_id)
		SELECT r.id, p.id FROM auth_roles r, auth_permissions p WHERE r.code = $1 AND p.code = 'catalog:currency:read'`, code)
	require.NoError(t, err)
	synced, err = SyncRoles(ctx, db, declared(read))
	require.NoError(t, err)
	require.Equal(t, RoleSync{Revoked: 1}, synced)
	require.Equal(t, []string{read, "catalog:currency:read"}, roleGrants(t, db, code))

	_, err = SyncRoles(ctx, db, declared("catalog:missing:read"))
	require.ErrorContains(t, err, code+" catalog:missing:read")

	// Without declarations only the declared grants go.
	_, err = SyncRoles(ctx, db, nil)
	require.NoError(t, err)
	require.Equal(t, []string{"catalog:currency:read"}, roleGrants(t, db, code))
	require.Equal(t, accountant, roleGrants(t, db, auth.RoleAccountant), "the seeded grants stay")

	// A tenant's own role does not gain permissions by its code.
	_, err = db.Exec(`UPDATE auth_roles SET is_system = FALSE WHERE code = $1`, code)
	require.NoError(t, err)
	_, err = SyncRoles(ctx, db, declared(read))
	require.ErrorContains(t, err, "roles of its own")
}
