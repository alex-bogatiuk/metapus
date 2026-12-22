//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
)

func TestFunctionalOptionSnapshotQueries(t *testing.T) {
	tenants := testsupport.NewSecurityTenants(t)
	trace := new(readTrace)
	principal := appctx.UserContext{UserID: id.New().String(), IsAdmin: true}
	cfg := tenants[0].Pool.Config()
	cfg.ConnConfig.Tracer = trace
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	require.NoError(t, err)
	defer pool.Close()
	manager := postgres.NewTxManagerFromRawPool(pool)
	ctx := tenant.WithTxManager(tenants[0].Context(principal), manager)
	repo := postgres.NewOptionsRepo()
	feature := options.NewOption("profile_feature", "Feature")
	svc := options.NewService([]options.Declared{{Option: feature}}, repo, nil)
	fields := options.NewFields(svc, []options.Field{{Entity: "entry", Name: "extra", Column: "extra", Option: "profile_feature"}})
	queries := func() int {
		count := 0
		for _, q := range trace.queries {
			if strings.Contains(q.SQL, "SELECT key, enabled FROM sys_functional_options") {
				count++
			}
		}
		return count
	}
	_, err = options.NewFields(svc, nil).Bind(ctx)
	require.NoError(t, err)
	require.Zero(t, queries())
	snapshot, err := fields.Bind(ctx)
	require.NoError(t, err)
	require.True(t, options.Hidden(snapshot, "entry", "", "extra"))
	require.Equal(t, 1, queries())
	_, err = fields.Bind(snapshot)
	require.NoError(t, err)
	_, err = svc.EnabledKeys(snapshot)
	require.NoError(t, err)
	require.Equal(t, 1, queries())
	_, err = tenants[0].Pool.Exec(ctx, "INSERT INTO sys_functional_options(key,enabled) VALUES('profile_feature',true)")
	require.NoError(t, err)
	next, err := fields.Bind(ctx)
	require.NoError(t, err)
	require.False(t, options.Hidden(next, "entry", "", "extra"))
	require.Equal(t, 2, queries())
	require.True(t, options.Hidden(snapshot, "entry", "", "extra"))
	// A rebind within a transaction sees its own values. Rollback must not
	// publish that snapshot to a different request or another tenant.
	rollback := errors.New("rollback")
	err = manager.RunInTransaction(ctx, func(tx context.Context) error {
		_, err := manager.GetQuerier(tx).Exec(tx, "UPDATE sys_functional_options SET enabled=false WHERE key='profile_feature'")
		require.NoError(t, err)
		rebound, err := fields.Rebind(tx)
		require.NoError(t, err)
		require.True(t, options.Hidden(rebound, "entry", "", "extra"))
		return rollback
	})
	require.ErrorIs(t, err, rollback)
	fresh, err := fields.Rebind(next)
	require.NoError(t, err)
	require.False(t, options.Hidden(fresh, "entry", "", "extra"))
	require.Equal(t, 4, queries())
	other, err := fields.Bind(tenants[1].Context(principal))
	require.NoError(t, err)
	require.True(t, options.Hidden(other, "entry", "", "extra"))
	t.Log("empty bindings: 0 SELECT; first bind: 1; reuse: 0; new request and each Rebind: 1")
}
