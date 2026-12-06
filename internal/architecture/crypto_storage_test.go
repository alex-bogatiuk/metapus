package architecture_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCryptoWorkerRuntimeDoesNotExecuteSQL(t *testing.T) {
	t.Parallel()
	crypto := configurationNamed("crypto")
	root := filepath.Join(repositoryRoot(t), filepath.FromSlash(crypto.dir), "infrastructure", "crypto_worker")
	files := 0
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		files++
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		for _, imp := range file.Imports {
			value, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				return err
			}
			if value == "database/sql" || strings.HasPrefix(value, "github.com/jackc/pgx/") {
				t.Errorf("%s imports a SQL driver in worker runtime: %s", path, value)
			}
		}
		ast.Inspect(file, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			selector, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			switch selector.Sel.Name {
			case "Query", "QueryRow", "Exec", "GetQuerier":
				t.Errorf("%s: SQL execution belongs to a PostgreSQL adapter", fset.Position(call.Pos()))
			}
			return true
		})
		return nil
	})
	require.NoError(t, err)
	require.NotZero(t, files, "%s contains no production Go files", root)
}

func TestPostgresAdaptersDoNotDependOnCryptoWorker(t *testing.T) {
	t.Parallel()
	repoRoot := repositoryRoot(t)
	crypto := configurationNamed("crypto")
	infrastructureDir := filepath.Join(repoRoot, filepath.FromSlash(crypto.dir), "infrastructure")
	infrastructurePkg := crypto.pkg() + "/infrastructure/"
	const worker = "crypto_worker"
	const blockchain = "blockchain"
	const adapters = "crypto"
	for _, dir := range []string{worker, blockchain, adapters} {
		path := filepath.Join(infrastructureDir, dir)
		info, err := os.Stat(path)
		require.NoError(t, err)
		require.True(t, info.IsDir(), "%s is not a directory", path)
	}
	workerPkg := infrastructurePkg + worker
	outboundFiles := 0
	// The platform's PostgreSQL adapters and the crypto configuration's.
	for _, root := range []string{
		filepath.Join(repoRoot, "internal", "infrastructure", "storage", "postgres"),
		filepath.Join(infrastructureDir, "storage", "postgres"),
	} {
		files := 0
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			files++
			outbound := strings.Contains(filepath.ToSlash(path), "/outbound_repo/")
			if outbound {
				outboundFiles++
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			for _, imp := range file.Imports {
				value, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					return err
				}
				if value == workerPkg || strings.HasPrefix(value, workerPkg+"/") {
					t.Errorf("%s depends on crypto worker runtime", path)
				}
				if outbound &&
					(strings.HasPrefix(value, "go.opentelemetry.io/") || strings.HasPrefix(value, infrastructurePkg+blockchain+"/") || strings.HasPrefix(value, infrastructurePkg+adapters+"/")) {
					t.Errorf("%s imports a runtime adapter %s in persistence", path, value)
				}
			}
			return nil
		})
		require.NoError(t, err)
		require.NotZero(t, files, "%s contains no production Go files", root)
	}
	require.NotZero(t, outboundFiles, "outbound_repo contains no production Go files")
}
