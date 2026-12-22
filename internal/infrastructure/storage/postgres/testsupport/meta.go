//go:build integration

package testsupport

import (
	"context"
	"net/url"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/migration"
)

// NewMetaDatabase creates a fresh metadata database migrated with the
// platform's migrations and those of configurations.
func NewMetaDatabase(t *testing.T, configurations ...migration.MetaSource) *pgxpool.Pool {
	t.Helper()
	adminDSN := os.Getenv("METAPUS_TEST_ADMIN_DSN")
	require.NotEmpty(t, adminDSN, "METAPUS_TEST_ADMIN_DSN must identify the disposable test cluster")
	admin, err := pgx.Connect(t.Context(), adminDSN)
	require.NoError(t, err)
	defer func() { _ = admin.Close(context.Background()) }()
	name := "metapus_meta_" + id.Compact(id.New())
	_, err = admin.Exec(t.Context(), "CREATE DATABASE "+pgx.Identifier{name}.Sanitize())
	require.NoError(t, err)
	DropUnlessFailed(t, adminDSN, name)
	target, err := url.Parse(adminDSN)
	require.NoError(t, err)
	target.Path = "/" + name
	output, err := migration.RunMeta(target.String(), configurations...)
	require.NoError(t, err, output)
	pool, err := pgxpool.New(t.Context(), target.String())
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	return pool
}
