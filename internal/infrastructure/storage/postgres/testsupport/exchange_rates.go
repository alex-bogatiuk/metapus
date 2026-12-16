//go:build integration

// Package testsupport provisions isolated fixtures; it never resets the supplied database.
package testsupport

import (
	"context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"net/url"
	"os"
	"testing"
)

// ExchangeRateDSN creates a fresh database in the explicitly configured test cluster.
// A failed test keeps its database for inspection; a passing one drops it.
func ExchangeRateDSN(t *testing.T) string {
	t.Helper()
	dsn := os.Getenv("METAPUS_TEST_ADMIN_DSN")
	require.NotEmpty(t, dsn, "METAPUS_TEST_ADMIN_DSN must identify the disposable test cluster")
	target, err := url.Parse(dsn)
	require.NoError(t, err)
	require.Contains(t, []string{"postgres", "postgresql"}, target.Scheme)
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	require.NoError(t, err)
	defer pool.Close()
	name := "exchange_rates_" + id.Compact(id.New())
	_, err = pool.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize())
	require.NoError(t, err)
	DropUnlessFailed(t, dsn, name)
	target.Path = "/" + name
	return target.String()
}
