//go:build integration

package content_test

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/configuration/crypto/infrastructure/storage/postgres/cryptoschema"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/migration"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
)

func TestIntegrationDatabaseCarriesPlatformAndCrypto(t *testing.T) {
	dsn := os.Getenv("METAPUS_TEST_DATABASE_DSN")
	require.NotEmpty(t, dsn)
	ctx, closeDB, err := postgres.ConnectTenant(t.Context(), dsn, 1)
	require.NoError(t, err)
	t.Cleanup(closeDB)

	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	var platformVersion, cryptoVersion int
	require.NoError(t, q.QueryRow(ctx, cryptoschema.VersionQuery).Scan(&platformVersion, &cryptoVersion))
	require.Equal(t, migration.PlatformSchemaVersion, platformVersion)
	require.Equal(t, cryptoschema.ExpectedVersion, cryptoVersion)
}
