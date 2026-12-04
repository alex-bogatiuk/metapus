package configurationtest

import (
	"io/fs"
	"os"
	"os/exec"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/configuration"
	"github.com/alex-bogatiuk/metapus/internal/configuration/none"
)

type externalConfiguration struct {
	configuration.Configuration
	migrations fs.FS
}

func (externalConfiguration) Name() string        { return "external" }
func (c externalConfiguration) Migrations() fs.FS { return c.migrations }

func TestCheckExternalMigrationVersions(t *testing.T) {
	// Check reports invalid configurations through testing.T. Run it in a
	// child test process so the parent can assert both outcomes.
	const env = "METAPUS_TEST_EXTERNAL_MIGRATION_VERSION"
	if version := os.Getenv(env); version != "" {
		const sql = "-- +goose Up\n-- +goose StatementBegin\nSELECT 1;\n-- +goose StatementEnd\n" +
			"-- +goose Down\n-- +goose StatementBegin\nSELECT 1;\n-- +goose StatementEnd\n"
		Check(t, externalConfiguration{Configuration: none.New(), migrations: fstest.MapFS{
			"00001_first.sql":     {Data: []byte(sql)},
			version + "_next.sql": {Data: []byte(sql)},
		}})
		return
	}

	binary, err := os.Executable()
	require.NoError(t, err)
	tests := []struct {
		name, give, want string
	}{
		{name: "consecutive", give: "00002"},
		{name: "gap", give: "00003", want: "migration history external: expected version 00002"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := exec.CommandContext(t.Context(), binary, "-test.run=^TestCheckExternalMigrationVersions$")
			cmd.Env = append(os.Environ(), env+"="+tt.give)
			output, err := cmd.CombinedOutput()
			if tt.want == "" {
				require.NoError(t, err, "%s", output)
				return
			}
			require.Error(t, err)
			require.Contains(t, string(output), tt.want)
		})
	}
}
