//go:build integration

package tenantdb_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/tenantdb"
)

func TestTenantHistoryNamesEveryChangeAndItsActor(t *testing.T) {
	ctx := t.Context()
	reader := tenantdb.NewPostgresRegistry(testsupport.NewMetaDatabase(t))
	registry := reader.WithActor("anna")
	entry := &tenant.Tenant{Slug: "own", DisplayName: "Own", Status: tenant.StatusActive, DBName: "own", Configuration: "store", SchemaVersion: 3}
	require.NoError(t, registry.Create(ctx, entry))

	other := reader.WithActor("boris")
	require.NoError(t, other.UpdateStatusByID(ctx, entry.ID, tenant.StatusSuspended))
	require.Error(t, other.UpdateStatusByID(ctx, entry.ID, tenant.StatusSuspended), "it is suspended already")
	require.NoError(t, registry.UpdateStatusByID(ctx, entry.ID, tenant.StatusActive))
	require.Error(t, registry.UpdateStatusByID(ctx, entry.ID, tenant.StatusProvisioning))
	require.NoError(t, registry.UpdateSchema(ctx, entry.ID, entry.Schema()), "nothing was migrated")
	migrated := entry.Schema()
	migrated.Version, migrated.AddOn, migrated.AddOnVersion = 4, "shop", 1
	require.NoError(t, registry.UpdateSchema(ctx, entry.ID, migrated))
	foreign := migrated
	foreign.Configuration = "other"
	require.ErrorIs(t, registry.UpdateSchema(ctx, entry.ID, foreign), tenant.ErrConfigurationMismatch)

	history, err := reader.History(ctx, entry.ID)
	require.NoError(t, err)
	type operation struct {
		action tenant.AuditAction
		actor  string
	}
	got := make([]operation, 0, len(history))
	for _, e := range history {
		require.False(t, e.CreatedAt.IsZero())
		got = append(got, operation{e.Action, e.Actor})
	}
	require.Equal(t, []operation{
		{tenant.AuditRegistered, "anna"}, {tenant.AuditSuspended, "boris"},
		{tenant.AuditActivated, "anna"}, {tenant.AuditMigrated, "anna"},
	}, got)
	require.JSONEq(t, `{"from":"platform 3, store 0","to":"platform 4, store 0, shop 1"}`, history[3].Details)
}

func TestARegistryWithoutAnActorChangesNothing(t *testing.T) {
	ctx := t.Context()
	registry := tenantdb.NewPostgresRegistry(testsupport.NewMetaDatabase(t))
	entry := &tenant.Tenant{Slug: "own", DisplayName: "Own", Status: tenant.StatusActive, DBName: "own", Configuration: "store"}
	require.ErrorContains(t, registry.Create(ctx, entry), "no actor")
	_, err := registry.GetBySlug(ctx, "own")
	require.ErrorIs(t, err, tenant.ErrTenantNotFound)
}
