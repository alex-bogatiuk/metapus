//go:build integration

package migration

import (
	"testing"

	"github.com/stretchr/testify/require"

	dbassets "github.com/alex-bogatiuk/metapus/db"
	"github.com/alex-bogatiuk/metapus/internal/domain/auth"
)

func TestEquipmentFreshStacks(t *testing.T) {
	for _, tt := range []struct{ base, addon string }{
		{"none", ""}, {"trade", ""}, {"trade", "automotive"}, {"crypto", ""},
	} {
		t.Run(tt.base+tt.addon, func(t *testing.T) {
			dsn := scratchDatabase(t)
			fs, err := dbassets.ConfigurationMigrations(tt.base)
			require.NoError(t, err)
			opts := []Option{WithConfiguration(tt.base, fs), WithPermissions(auth.SystemPermissions())}
			if tt.addon != "" {
				addon, err := dbassets.ConfigurationMigrations(tt.addon)
				require.NoError(t, err)
				opts = append(opts, WithAddOn(tt.addon, addon))
			}
			output, err := RunAll(dsn, opts...)
			require.NoError(t, err, output)
			db, err := openDB(dsn)
			require.NoError(t, err)
			t.Cleanup(func() { _ = db.Close() })
			var count int
			require.NoError(t, db.QueryRow(`SELECT count(*) FROM pg_tables WHERE schemaname='public' AND tablename LIKE 'sys_equipment_%'`).Scan(&count))
			require.Equal(t, 8, count)
			require.NoError(t, db.QueryRow(`SELECT count(*) FROM auth_permissions p
                JOIN auth_role_permissions rp ON rp.permission_id=p.id JOIN auth_roles r ON r.id=rp.role_id
                WHERE r.code='admin' AND p.resource='equipment'`).Scan(&count))
			require.Equal(t, 5, count)
			require.NoError(t, db.QueryRow(`SELECT count(*) FROM sys_functional_options WHERE key='equipment' AND enabled`).Scan(&count))
			require.Zero(t, count)
			require.NoError(t, db.QueryRow(`SELECT count(*) FROM sys_equipment_agents`).Scan(&count))
			require.Zero(t, count)
			output, err = RunAll(dsn, opts...)
			require.NoError(t, err, output)
		})
	}
}

func TestEquipmentUpgradeAndRollback(t *testing.T) {
	ctx := t.Context()
	db, err := openDB(scratchDatabase(t))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	sources, err := tenantSources(options{})
	require.NoError(t, err)
	provider, err := sources[0].provider(db)
	require.NoError(t, err)
	_, err = provider.UpTo(ctx, 13)
	require.NoError(t, err)
	check := func(want bool) {
		t.Helper()
		var installed, guard bool
		require.NoError(t, db.QueryRowContext(ctx, `SELECT to_regclass('sys_equipment_jobs') IS NOT NULL,
            to_regprocedure('fn_equipment_event_guard()') IS NOT NULL`).Scan(&installed, &guard))
		require.Equal(t, want, installed)
		require.Equal(t, want, guard)
	}
	check(false)
	_, err = provider.UpTo(ctx, 14)
	require.NoError(t, err)
	check(true)
	_, err = provider.Down(ctx)
	require.NoError(t, err)
	check(false)
	_, err = provider.UpTo(ctx, 14)
	require.NoError(t, err)
	check(true)
}
