package migration

import (
	"context"
	"database/sql"
	"os"
	"os/exec"
	"testing"
	"testing/fstest"

	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"
)

func TestRunAllProvidersUseOnlyTheirSQLSources(t *testing.T) {
	const child = "METAPUS_TEST_GLOBAL_GOOSE_REGISTRY"
	if os.Getenv(child) != "1" {
		// Goose's registration is process-wide. The parent keeps its registry clean.
		binary, err := os.Executable()
		require.NoError(t, err)
		cmd := exec.CommandContext(t.Context(), binary, "-test.run=^TestRunAllProvidersUseOnlyTheirSQLSources$")
		cmd.Env = append(os.Environ(), child+"=1")
		output, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", output)
		return
	}

	const unrelated = "00003_unrelated.go"
	goose.AddNamedMigrationNoTxContext(unrelated, func(context.Context, *sql.DB) error {
		return nil
	}, nil)
	const sql = "-- +goose Up\nSELECT 1;\n-- +goose Down\nSELECT 1;\n"
	source := tenantSource{
		name: "probe", table: ConfigurationVersionTable("probe"),
		files: fstest.MapFS{
			"00001_first.sql":  {Data: []byte(sql)},
			"00002_second.sql": {Data: []byte(sql)},
		},
	}
	db, err := openDB("postgres:///unused")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })

	defaultProvider, err := goose.NewProvider(goose.DialectPostgres, db, source.files)
	require.NoError(t, err)
	require.Contains(t, defaultProvider.ListSources(), &goose.Source{Type: goose.TypeGo, Path: unrelated, Version: 3})

	provider, err := source.provider(db)
	require.NoError(t, err)
	require.Equal(t, []*goose.Source{
		{Type: goose.TypeSQL, Path: "00001_first.sql", Version: 1},
		{Type: goose.TypeSQL, Path: "00002_second.sql", Version: 2},
	}, provider.ListSources())

	meta, err := metaProvider(db)
	require.NoError(t, err)
	require.Equal(t, []*goose.Source{
		{Type: goose.TypeSQL, Path: "00001_tenants.sql", Version: 1},
	}, meta.ListSources())
}
