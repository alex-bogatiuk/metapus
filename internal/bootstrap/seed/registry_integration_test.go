//go:build integration

package seed

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/configuration"
	"github.com/alex-bogatiuk/metapus/internal/configuration/none"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/tenantdb"
	"github.com/alex-bogatiuk/metapus/pkg/logger"
)

// The worker serves only tenants recorded at the schema it expects, so a
// seeded tenant is registered at the schema its database has.
func TestTheSeededTenantIsRegisteredAtItsSchema(t *testing.T) {
	app := none.New()
	meta := testsupport.NewMetaDatabase(t)
	t.Setenv("META_DATABASE_URL", meta.Config().ConnString())
	t.Setenv("TENANT_SLUG", "seeded")
	dsn := testsupport.NewSecurityTenants(t, configuration.MigrationOptions(app)...)[0].Pool.Config().ConnString()
	pool, err := postgres.NewPool(t.Context(), postgres.DefaultPoolConfig(dsn))
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	require.NoError(t, seedTenantRegistry(t.Context(), pool, dsn, app, logger.Default()))
	entry, err := tenantdb.NewPostgresRegistry(meta).GetBySlug(t.Context(), "seeded")
	require.NoError(t, err)
	expected, err := configuration.ExpectedSchema(app)
	require.NoError(t, err)
	require.Equal(t, expected, entry.Schema())
	require.True(t, entry.IsActive())
}
