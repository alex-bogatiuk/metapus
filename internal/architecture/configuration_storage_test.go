package architecture_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

var createRelationPattern = regexp.MustCompile(`(?i)\bCREATE\s+(?:OR\s+REPLACE\s+)?(?:UNLOGGED\s+)?(?:TABLE|(?:MATERIALIZED\s+)?VIEW)\s+(?:IF\s+NOT\s+EXISTS\s+)?([a-z_][a-z0-9_]*)`)

var _createAccumulationTablePattern = regexp.MustCompile(`(?i)\bCREATE\s+(?:(?:UNLOGGED|TEMP(?:ORARY)?)\s+)?TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?(?:(?:"[^"]+"|\w+)\s*\.\s*)?(reg_\w+_(?:movements|balances)\b|"reg_\w+_(?:movements|balances)")`)

func TestPlatformMigrationsHaveNoAccumulationRegisters(t *testing.T) {
	t.Parallel()
	migrations, err := filepath.Glob(filepath.Join(repositoryRoot(t), "db", "migrations", "*.sql"))
	require.NoError(t, err)
	require.NotEmpty(t, migrations)
	for _, path := range migrations {
		raw, err := os.ReadFile(path)
		require.NoError(t, err)
		for _, match := range _createAccumulationTablePattern.FindAllStringSubmatch(sqlWithoutComments(string(raw)), -1) {
			t.Errorf("%s creates accumulation register table %s; declare accumulation registers in configuration migrations",
				filepath.Base(path), match[1])
		}
	}
}

var _sqlBlockCommentPattern = regexp.MustCompile(`(?s)/\*.*?\*/`)

// sqlWithoutComments drops block and line comments, so a statement quoted in a
// comment is not taken for one the migration runs.
func sqlWithoutComments(sql string) string {
	var code strings.Builder
	for line := range strings.Lines(_sqlBlockCommentPattern.ReplaceAllString(sql, " ")) {
		before, _, cut := strings.Cut(line, "--")
		code.WriteString(before)
		if cut {
			code.WriteByte('\n')
		}
	}
	return code.String()
}

// TestPlatformCodeDoesNotQueryConfigurationTables keeps configuration tables
// out of the platform's string literals: query them from a configuration
// package, or invert the dependency (integrations.PoolConsumer).
func TestPlatformCodeDoesNotQueryConfigurationTables(t *testing.T) {
	t.Parallel()
	repoRoot := repositoryRoot(t)
	tablePattern := configurationTablePattern(t, repoRoot)

	actual := map[string]map[string]bool{}
	walkPlatformGo(t, repoRoot, false, func(rel string, file *ast.File) {
		collectConfigurationTables(actual, tablePattern, rel, file)
	})
	requireNoLeaks(t, actual,
		"platform file %s names configuration table %s; move the query into a configuration package")
}

// TestPlatformMigrationsDoNotNameConfigurationTables keeps the platform's
// migrations, of tenant databases and of the metadata database, independent of
// every configuration: tenants of any configuration get them, and a configuration's migrations build on the
// platform's, never the other way round.
func TestPlatformMigrationsDoNotNameConfigurationTables(t *testing.T) {
	t.Parallel()
	repoRoot := repositoryRoot(t)
	tablePattern := configurationTablePattern(t, repoRoot)
	var migrations []string
	for _, dir := range []string{"migrations", "meta"} {
		files, err := filepath.Glob(filepath.Join(repoRoot, "db", dir, "*.sql"))
		require.NoError(t, err)
		require.NotEmpty(t, files, dir)
		migrations = append(migrations, files...)
	}
	for _, path := range migrations {
		raw, err := os.ReadFile(path)
		require.NoError(t, err)
		for line := range strings.Lines(string(raw)) {
			if code, _, _ := strings.Cut(line, "--"); tablePattern.MatchString(code) {
				t.Errorf("%s names configuration table %s; a configuration's migration adds what joins its tables to the platform's",
					filepath.Base(path), tablePattern.FindString(code))
			}
		}
	}
}

var _removedColumnPattern = regexp.MustCompile(`(?i)\b(?:_txid|_deleted_at)\b`)

// TestMigrationsDoNotBringBackRemovedColumns: nothing read _txid, and
// _deleted_at repeated deletion_mark or was never written. An exchange of
// changes selects its column together with the query that reads it. The
// scaffold's template is checked with the
// migrations it starts.
func TestMigrationsDoNotBringBackRemovedColumns(t *testing.T) {
	t.Parallel()
	repoRoot := repositoryRoot(t)
	files := []string{filepath.Join(repoRoot, "cmd", "scaffold", "templates", "migration.sql.tmpl")}
	require.NoError(t, filepath.WalkDir(filepath.Join(repoRoot, "db"), func(path string, entry fs.DirEntry, err error) error {
		if err == nil && filepath.Ext(path) == ".sql" {
			files = append(files, path)
		}
		return err
	}))
	require.Greater(t, len(files), 1)
	for _, path := range files {
		raw, err := os.ReadFile(path)
		require.NoError(t, err)
		if column := _removedColumnPattern.FindString(sqlWithoutComments(string(raw))); column != "" {
			t.Errorf("%s names the removed column %s", filepath.Base(path), column)
		}
	}
}

// TestPlatformTestsDoNotImportConfiguration: a test of the assembled
// application (all contracts, the configuration's datasets) lives in
// configurations/crypto/content, and a test of configuration behaviour in the
// configuration's own package.
func TestPlatformTestsDoNotImportConfiguration(t *testing.T) {
	t.Parallel()
	repoRoot := repositoryRoot(t)
	actual := map[string]map[string]bool{}
	walkPlatformGo(t, repoRoot, true, func(rel string, file *ast.File) {
		pkg := "github.com/alex-bogatiuk/metapus/" + filepath.ToSlash(filepath.Dir(rel))
		for _, imported := range file.Imports {
			value, err := strconv.Unquote(imported.Path.Value)
			require.NoError(t, err)
			if !isConfigurationPackage(value) {
				continue
			}
			if actual[pkg] == nil {
				actual[pkg] = map[string]bool{}
			}
			actual[pkg][value] = true
		}
	})
	requireNoLeaks(t, actual,
		"tests of platform package %s import configuration package %s; move the test to the configuration side")
}

func repositoryRoot(t *testing.T) string {
	t.Helper()
	_, currentFile, _, ok := runtime.Caller(0)
	require.True(t, ok)
	return filepath.Dir(filepath.Dir(filepath.Dir(currentFile)))
}

// configurationTablePattern matches the name of any table or view that a
// configuration migration (db/configuration/<name>/ and its meta/) creates.
func configurationTablePattern(t *testing.T, repoRoot string) *regexp.Regexp {
	t.Helper()
	migrations, err := filepath.Glob(filepath.Join(repoRoot, "db", "configuration", "*", "*.sql"))
	require.NoError(t, err)
	require.NotEmpty(t, migrations)
	meta, err := filepath.Glob(filepath.Join(repoRoot, "db", "configuration", "*", "meta", "*.sql"))
	require.NoError(t, err)
	require.NotEmpty(t, meta)
	migrations = append(migrations, meta...)
	tables := map[string]bool{}
	for _, path := range migrations {
		raw, err := os.ReadFile(path)
		require.NoError(t, err)
		for _, match := range createRelationPattern.FindAllStringSubmatch(string(raw), -1) {
			tables[strings.ToLower(match[1])] = true
		}
	}
	names := make([]string, 0, len(tables))
	for table := range tables {
		names = append(names, regexp.QuoteMeta(table))
	}
	slices.SortFunc(names, func(a, b string) int { return len(b) - len(a) })
	return regexp.MustCompile(`\b(` + strings.Join(names, "|") + `)\b`)
}

// collectConfigurationTables records, under the file's path rel, every
// configuration table that a string literal of file names.
func collectConfigurationTables(actual map[string]map[string]bool, tablePattern *regexp.Regexp, rel string, file *ast.File) {
	ast.Inspect(file, func(node ast.Node) bool {
		literal, ok := node.(*ast.BasicLit)
		if !ok || literal.Kind != token.STRING {
			return true
		}
		value, err := strconv.Unquote(literal.Value)
		if err != nil {
			return true
		}
		for _, table := range tablePattern.FindAllString(value, -1) {
			if actual[rel] == nil {
				actual[rel] = map[string]bool{}
			}
			actual[rel][table] = true
		}
		return true
	})
}

// walkPlatformGo parses the platform's Go files under internal/ and pkg/:
// test files when tests is true, production files otherwise.
func walkPlatformGo(t *testing.T, repoRoot string, tests bool, visit func(rel string, file *ast.File)) {
	t.Helper()
	walkGo(t, repoRoot, []string{"internal", "pkg"}, tests, isConfigurationPackage, visit)
}

// walkGo parses the Go files under the given top-level directories, skipping
// the packages for which skip reports true: test files when tests is true,
// production files otherwise.
func walkGo(t *testing.T, repoRoot string, tops []string, tests bool, skip func(pkg string) bool, visit func(rel string, file *ast.File)) {
	t.Helper()
	for _, top := range tops {
		err := filepath.WalkDir(filepath.Join(repoRoot, top), func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() || filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") != tests {
				return nil
			}
			rel, err := filepath.Rel(repoRoot, path)
			if err != nil {
				return err
			}
			if skip("github.com/alex-bogatiuk/metapus/" + filepath.ToSlash(filepath.Dir(rel))) {
				return nil
			}
			mode := parser.SkipObjectResolution
			if tests {
				mode = parser.ImportsOnly
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, mode)
			if err != nil {
				return err
			}
			visit(filepath.ToSlash(rel), file)
			return nil
		})
		require.NoError(t, err)
	}
}

// requireNoLeaks reports every owner → target edge in actual. The rules have no
// exception list: fix the code instead of tolerating an edge.
func requireNoLeaks(t *testing.T, actual map[string]map[string]bool, leak string) {
	t.Helper()
	for owner, targets := range actual {
		for target := range targets {
			t.Errorf(leak, owner, target)
		}
	}
}
