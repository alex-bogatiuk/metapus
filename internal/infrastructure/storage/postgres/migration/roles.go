package migration

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"

	"github.com/alex-bogatiuk/metapus/internal/domain/auth"
)

// WithRoles makes Run bring the tenant's declared roles in line with roles
// after the permission sync (see SyncRoles). Pass the registry's roles,
// v1.FactoryRegistry.Roles, from the composition root, an empty list included:
// it takes back what the application no longer declares.
func WithRoles(roles []auth.DeclaredRole) Option {
	return func(o *options) { o.roles, o.syncRoles = roles, true }
}

// RoleSync reports what SyncRoles changed.
type RoleSync struct {
	Created, Granted, Revoked int64
}

// SyncRoles makes the tenant's declared roles equal to roles. A missing role
// is created as a system one. Its declared grants (auth_role_permissions.declared)
// become exactly those of the declaration; grants from the migrations or the
// administrator stay. A role that is no longer declared keeps its users and
// loses its declared grants. A changed grant makes the issued tokens stale.
func SyncRoles(ctx context.Context, db *sql.DB, roles []auth.DeclaredRole) (RoleSync, error) {
	var result RoleSync
	var codes, names, descriptions, grantRoles, grantCodes []string
	for _, role := range roles {
		if role.Name != "" {
			codes, names, descriptions = append(codes, role.Code), append(names, role.Name), append(descriptions, role.Description)
		}
		for _, code := range role.Grants {
			grantRoles, grantCodes = append(grantRoles, role.Code), append(grantCodes, code)
		}
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return result, err
	}
	defer func() { _ = tx.Rollback() }()
	// The same lock as the migrations: concurrent runs sync one at a time.
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext('metapus_migrations'))`); err != nil {
		return result, err
	}
	affected := func(what, query string, args ...any) (int64, error) {
		r, err := tx.ExecContext(ctx, query, args...)
		if err != nil {
			return 0, fmt.Errorf("sync roles: %s: %w", what, err)
		}
		return r.RowsAffected()
	}

	// A role the administrator created must not gain permissions because a new
	// version of the application took its code.
	var taken sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT string_agg(code, ', ' ORDER BY code) FROM auth_roles
		WHERE NOT is_system AND code = ANY($1::text[])`, codes).Scan(&taken); err != nil {
		return result, fmt.Errorf("sync roles: %w", err)
	}
	if taken.Valid {
		return result, fmt.Errorf("sync roles: the tenant has roles of its own with the declared codes %s: change their codes", taken.String)
	}
	if result.Created, err = affected("create", `
		INSERT INTO auth_roles (code, name, description, is_system)
		SELECT code, name, description, TRUE FROM unnest($1::text[], $2::text[], $3::text[]) AS d(code, name, description)
		ON CONFLICT (code) DO NOTHING`, codes, names, descriptions); err != nil {
		return result, err
	}
	if _, err = affected("rename", `
		UPDATE auth_roles r SET name = d.name, description = d.description
		FROM unnest($1::text[], $2::text[], $3::text[]) AS d(code, name, description)
		WHERE r.code = d.code AND (r.name, r.description) IS DISTINCT FROM (d.name, d.description)`, codes, names, descriptions); err != nil {
		return result, err
	}
	if err := checkGrants(ctx, tx, grantRoles, grantCodes); err != nil {
		return result, err
	}
	if result.Revoked, err = affected("revoke", `
		DELETE FROM auth_role_permissions rp USING auth_roles r, auth_permissions p
		WHERE rp.declared AND r.id = rp.role_id AND p.id = rp.permission_id
		  AND NOT EXISTS (SELECT 1 FROM unnest($1::text[], $2::text[]) AS d(role, code) WHERE d.role = r.code AND d.code = p.code)`,
		grantRoles, grantCodes); err != nil {
		return result, err
	}
	if result.Granted, err = affected("grant", `
		INSERT INTO auth_role_permissions (role_id, permission_id, declared)
		SELECT r.id, p.id, TRUE
		FROM unnest($1::text[], $2::text[]) AS d(role, code)
		JOIN auth_roles r ON r.code = d.role
		JOIN auth_permissions p ON p.code = d.code
		ON CONFLICT DO NOTHING`, grantRoles, grantCodes); err != nil {
		return result, err
	}
	if result.Granted+result.Revoked > 0 {
		if _, err := affected("policy version", `UPDATE auth_policy_state SET version = version + 1, updated_at = now()`); err != nil {
			return result, err
		}
	}
	return result, tx.Commit()
}

// checkGrants refuses a grant to a role or of a permission the tenant lacks:
// the join of SyncRoles would drop it silently.
func checkGrants(ctx context.Context, tx *sql.Tx, roles, codes []string) error {
	rows, err := tx.QueryContext(ctx, `
		SELECT d.role || ' ' || d.code FROM unnest($1::text[], $2::text[]) AS d(role, code)
		WHERE NOT EXISTS (SELECT 1 FROM auth_roles r WHERE r.code = d.role)
		   OR NOT EXISTS (SELECT 1 FROM auth_permissions p WHERE p.code = d.code)`, roles, codes)
	if err != nil {
		return fmt.Errorf("sync roles: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var missing []string
	for rows.Next() {
		var grant string
		if err := rows.Scan(&grant); err != nil {
			return err
		}
		missing = append(missing, grant)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(missing) > 0 {
		slices.Sort(missing)
		return fmt.Errorf("sync roles: no such role or permission: %s", strings.Join(missing, ", "))
	}
	return nil
}
