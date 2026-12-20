//go:build integration

package migration

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestZeroBalancesAreRemoved(t *testing.T) {
	db, err := openTenantDB(scratchDatabase(t))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	sources, err := tenantSources(options{})
	require.NoError(t, err)
	provider, err := sources[0].provider(db)
	require.NoError(t, err)
	ctx := t.Context()
	for _, version := range []int64{5, 4, 5} {
		if version == 4 {
			_, err = provider.DownTo(ctx, version)
		} else {
			_, err = provider.UpTo(ctx, version)
		}
		require.NoError(t, err)
		var present bool
		require.NoError(t, db.QueryRowContext(ctx, "SELECT to_regprocedure('sys_accumulation_balances()') IS NOT NULL").Scan(&present))
		require.Equal(t, version == 5, present)
	}
}
