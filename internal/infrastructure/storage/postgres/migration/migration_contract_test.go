package migration

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	dbassets "github.com/alex-bogatiuk/metapus/db"
)

func TestEachMigrationDirectionIsOneGooseStatement(t *testing.T) {
	files := tenantMigrationFiles(t)
	require.NotEmpty(t, files)
	for _, file := range files {
		require.NoError(t, dbassets.CheckMigrationFormat(readMigrationSQL(t, filepath.Base(file))), file)
	}
	core := readMigrationSQL(t, "00001_core.sql")
	require.Contains(t, core, "CREATE OR REPLACE FUNCTION fn_sys_idempotency_guard()")
	require.Contains(t, core, "CREATE TRIGGER trg_sys_idempotency_guard")
}

func TestPublicCheckoutMetaSchemaExists(t *testing.T) {
	sql := readSQL(t, "db", "meta", "00001_tenants.sql")

	require.Contains(t, sql, "CREATE TABLE public_checkout_refs")
	require.Regexp(t, `(?m)^\s*ref_hash\s+CHAR\(64\)\s+PRIMARY KEY`, sql)
	require.Contains(t, sql, "CONSTRAINT uq_public_checkout_refs_resource UNIQUE (tenant_id, resource_type, resource_id)")
	require.Contains(t, sql, "CHECK (status IN ('reserved', 'active', 'disabled'))")
	require.Contains(t, sql, "CREATE TABLE checkout_domains")
	require.Regexp(t, `(?m)^\s*host\s+VARCHAR\(255\)\s+PRIMARY KEY`, sql)
}

func TestMigrationsDeclareFinalSchemaWithoutTransitionalDDL(t *testing.T) {
	for _, pattern := range []string{"migrations/*.sql", "configuration/*/*.sql", "extensions/*/*.sql", "meta/*.sql"} {
		files, err := fs.Glob(dbassets.Files, pattern)
		require.NoError(t, err)
		if pattern != "extensions/*/*.sql" {
			require.NotEmpty(t, files, pattern)
		}
		for _, file := range files {
			t.Run(file, func(t *testing.T) {
				raw, err := fs.ReadFile(dbassets.Files, file)
				require.NoError(t, err)
				up, _, ok := strings.Cut(string(raw), "-- +goose Down")
				require.True(t, ok)
				for line := range strings.Lines(up) {
					require.False(t, isTransitionalDDL(line, pattern == "meta/*.sql"), "%s", line)
				}
			})
		}
	}
}

var (
	_crossModuleConstraint = regexp.MustCompile(`^ALTER TABLE \w+ ADD CONSTRAINT \w+ (FOREIGN KEY|CHECK)\s*\(`)
	_alterTableTokens      = regexp.MustCompile(`(?i:\bE)'(?:[^'\\]|\\.|'')*'|'(?:[^']|'')*'|"(?:[^"]|"")*"|--.*|/\*|[()$',;"]`)
)

func isTransitionalDDL(line string, meta bool) bool {
	statement := strings.ToUpper(strings.Join(strings.Fields(line), " "))
	if statement == "ALTER TABLE" || strings.HasPrefix(statement, "ALTER TABLE ") {
		// Tenant migrations may add a foreign key or check from a later domain.
		// The metadatabase defines all its constraints in one migration.
		return meta || !_crossModuleConstraint.MatchString(statement) || !isSingleAlterTableAction(line)
	}
	// Indented UPDATE and DROP can belong to the body of a PL/pgSQL routine.
	return strings.HasPrefix(line, "DROP ") || strings.HasPrefix(line, "UPDATE ")
}

// isSingleAlterTableAction checks the one-line exception for cross-module
// constraints. Commas in expressions, column lists and quoted values are
// allowed. The statement must end on this line so another action cannot
// follow on the next one.
func isSingleAlterTableAction(line string) bool {
	depth := 0
	for _, span := range _alterTableTokens.FindAllStringIndex(line, -1) {
		switch line[span[0]:span[1]] {
		case "(":
			depth++
		case ")":
			depth--
			if depth < 0 {
				return false
			}
		case ",":
			if depth == 0 {
				return false
			}
		case ";":
			rest := strings.TrimSpace(line[span[1]:])
			return depth == 0 && (rest == "" || strings.HasPrefix(rest, "--"))
		case "/*", "$", "'", `"`:
			// The one-line exception requires unambiguous tokens.
			return false
		}
	}
	return false
}

func TestTransitionalDDLChecksAlterTableAcrossHistories(t *testing.T) {
	tests := []struct {
		name string
		give string
		meta bool
		want bool
	}{
		{name: "meta constraint", give: "ALTER TABLE tenants ADD CONSTRAINT chk_tenants_status CHECK (status <> '')", meta: true, want: true},
		{name: "tenant column with indentation", give: "    alter table x add column y int", want: true},
		{name: "meta column with indentation", give: "    alter table x add column y int", meta: true, want: true},
		{name: "tenant cross-domain check", give: "    alter table x add constraint chk_x check (y > 0);"},
		{name: "tenant composite foreign key", give: "ALTER TABLE x ADD CONSTRAINT fk_x FOREIGN KEY (a, b) REFERENCES z(a, b);"},
		{name: "tenant check with quoted punctuation", give: "ALTER TABLE x ADD CONSTRAINT chk_x CHECK (y <> '),;');"},
		{name: "tenant extra action after check", give: "ALTER TABLE x ADD CONSTRAINT chk_x CHECK (y > 0), ADD COLUMN z int;", want: true},
		{name: "tenant unfinished alter", give: "ALTER TABLE x ADD CONSTRAINT chk_x CHECK (y > 0)", want: true},
		{name: "indented update", give: "    UPDATE x SET y = 1", meta: true},
		{name: "indented drop", give: "    DROP TABLE x", meta: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, isTransitionalDDL(tt.give, tt.meta))
		})
	}
}

// readMigrationSQL reads a tenant migration from the platform's or a
// configuration's directory.
func readMigrationSQL(t *testing.T, name string) string {
	t.Helper()
	for _, dir := range tenantMigrationDirs(t) {
		if data, err := os.ReadFile(filepath.Join(dir, name)); err == nil {
			return string(data)
		}
	}
	t.Fatalf("tenant migration %s not found", name)
	return ""
}

// tenantMigrationDirs lists db/migrations and every db/configuration/<name>.
func tenantMigrationDirs(t *testing.T) []string {
	t.Helper()
	root := filepath.Join("..", "..", "..", "..", "..", "db")
	configurations, err := filepath.Glob(filepath.Join(root, "configuration", "*"))
	require.NoError(t, err)
	return append([]string{filepath.Join(root, "migrations")}, configurations...)
}

// tenantMigrationFiles lists every tenant migration file.
func tenantMigrationFiles(t *testing.T) []string {
	t.Helper()
	var files []string
	for _, dir := range tenantMigrationDirs(t) {
		matches, err := filepath.Glob(filepath.Join(dir, "*.sql"))
		require.NoError(t, err)
		files = append(files, matches...)
	}
	return files
}

func readSQL(t *testing.T, parts ...string) string {
	t.Helper()

	pathParts := append([]string{"..", "..", "..", "..", ".."}, parts...)
	path := filepath.Join(pathParts...)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(data)
}
