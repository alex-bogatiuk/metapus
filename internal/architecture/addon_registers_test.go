package architecture_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAddOnsDoNotWriteBaseRegisters(t *testing.T) {
	t.Parallel()
	root := repositoryRoot(t)
	for _, addOn := range repositoryConfigurations {
		if addOn.base == "" {
			continue
		}
		baseRegisters := configurationNamed(addOn.base).pkg() + "/domain/registers"
		positions := token.NewFileSet()
		type packageKey struct{ dir, name string }
		packages := make(map[packageKey][]*ast.File)
		err := filepath.WalkDir(filepath.Join(root, addOn.dir), func(filename string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil || entry.IsDir() || !strings.HasSuffix(filename, ".go") || strings.HasSuffix(filename, "_test.go") {
				return walkErr
			}
			file, err := parser.ParseFile(positions, filename, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			key := packageKey{filepath.Dir(filename), file.Name.Name}
			packages[key] = append(packages[key], file)
			return nil
		})
		require.NoError(t, err)
		for _, files := range packages {
			for _, selector := range baseRegisterWrites(positions, files, baseRegisters) {
				t.Errorf("%s: add-on %s uses base register mutator %s", positions.Position(selector.Pos()), addOn.name, selector.Sel.Name)
			}
		}
	}

	t.Run("synthetic add-on", func(t *testing.T) {
		const fixture = `package shop
import ledger "example.com/base/domain/registers/ledger"
import "example.com/base/domain/registers/stock"
import own "example.com/shop/domain/registers/ledger"
func post() {
	ledger.Register.Receipt()
	stock.Register.Expense()
	ledger.Register.Turnover()
	ledger.Register.Record()
	ledger.Register.Set()
	ledger.Register.Delete()
	ledger.Register.Bind()
	ledger.Register.BindNames()
	ledger.Register.RecordFromSet()
	reverse := ledger.Register.ReverseMovements
	reverse()
	reg := stock.Register
	reg.Receipt()
	stock.Register.Balances()
	ledger.Register.RecordsOf()
	own.Register.Receipt()

	forwardRegistry.Expense()
	packageRegistry.Record()

	mutable := own.Register
	mutable = stock.Register
	mutable.Set()
	packageMutable = stock.Register
	packageMutable.Bind()

	first, second := own.Register, own.Register
	first = second
	second = first
	first.Delete()

	shadow := own.Register
	{
		shadow := stock.Register
		shadow.Receipt()
	}
	shadow.Receipt()
}

var forwardRegistry = stock.Register
`
		const otherFile = `package shop
import supplier "example.com/base/domain/registers/ledger"
import stock "example.com/shop/domain/registers/ledger"
var packageRegistry = indirectlyDeclared
var indirectlyDeclared = supplier.Register
var packageMutable = stock.Register
func reads() { packageRegistry.Records() }
func writes() { packageMutable.Delete() }
`
		const dotFile = `package shop
import . "example.com/base/domain/registers/prices"
import own "example.com/shop/domain/registers/ledger"
func dotted(doc own.Document) {
	alias := Register
	alias.Record()
	{
		Register := own.Register
		Register.Record()
	}
}
`
		positions := token.NewFileSet()
		files := make([]*ast.File, 0, 3)
		for _, tt := range []struct{ name, source string }{
			{"shop.go", fixture},
			{"registers.go", otherFile},
			{"dot.go", dotFile},
		} {
			file, err := parser.ParseFile(positions, tt.name, tt.source, parser.SkipObjectResolution)
			require.NoError(t, err)
			files = append(files, file)
		}
		var methods []string
		for _, selector := range baseRegisterWrites(positions, files, "example.com/base/domain/registers") {
			methods = append(methods, selector.Sel.Name)
		}
		require.Equal(t, []string{
			"Receipt", "Expense", "Turnover", "Record", "Set", "Delete", "Bind", "BindNames", "RecordFromSet", "ReverseMovements", "Receipt",
			"Expense", "Record", "Set", "Bind", "Receipt", "Delete", "Record",
		}, methods)
	})
}

// registerScopeImporter provides package names for lexical resolution
// without loading dependencies. The checker tolerates unresolved exports.
type registerScopeImporter struct{}

func (registerScopeImporter) Import(importPath string) (*types.Package, error) {
	pkg := types.NewPackage(importPath, path.Base(importPath))
	pkg.MarkComplete()
	return pkg, nil
}

func baseRegisterWrites(positions *token.FileSet, files []*ast.File, baseRegisters string) []*ast.SelectorExpr {
	writes := []string{"Receipt", "Expense", "Turnover", "Record", "Set", "Delete", "Bind", "BindNames", "RecordFromSet", "ReverseMovements"}
	info := types.Info{Defs: make(map[*ast.Ident]types.Object), Uses: make(map[*ast.Ident]types.Object)}
	config := types.Config{Importer: registerScopeImporter{}, Error: func(error) {}}
	_, _ = config.Check(files[0].Name.Name, positions, files, &info)

	assignments := make(map[*types.Var][]ast.Expr)
	record := func(ident *ast.Ident, expr ast.Expr) {
		if variable, ok := info.ObjectOf(ident).(*types.Var); ok {
			assignments[variable] = append(assignments[variable], expr)
		}
	}
	isBaseRegister := func(importPath string) bool {
		return importPath == baseRegisters || strings.HasPrefix(importPath, baseRegisters+"/")
	}

	var candidates []*ast.SelectorExpr
	roots := make(map[ast.Expr]bool)
	for _, file := range files {
		dotImport := slices.ContainsFunc(file.Imports, func(spec *ast.ImportSpec) bool {
			importPath, _ := strconv.Unquote(spec.Path.Value)
			return spec.Name != nil && spec.Name.Name == "." && isBaseRegister(importPath)
		})
		ast.Inspect(file, func(node ast.Node) bool {
			switch n := node.(type) {
			case *ast.ValueSpec:
				if len(n.Names) == len(n.Values) {
					for i, name := range n.Names {
						record(name, n.Values[i])
					}
				}
			case *ast.AssignStmt:
				if (n.Tok == token.ASSIGN || n.Tok == token.DEFINE) && len(n.Lhs) == len(n.Rhs) {
					for i, lhs := range n.Lhs {
						if name, ok := ast.Unparen(lhs).(*ast.Ident); ok && name.Name != "_" {
							record(name, n.Rhs[i])
						}
					}
				}
			case *ast.Ident:
				// Unknown bare names may come from a dot-imported register.
				if dotImport && info.ObjectOf(n) == nil {
					roots[n] = true
				}
			case *ast.SelectorExpr:
				if ident, ok := n.X.(*ast.Ident); ok {
					if pkg, ok := info.Uses[ident].(*types.PkgName); ok && isBaseRegister(pkg.Imported().Path()) {
						roots[n] = true
					}
				}
				if slices.Contains(writes, n.Sel.Name) {
					candidates = append(candidates, n)
				}
			}
			return true
		})
	}

	var result []*ast.SelectorExpr
	for _, candidate := range candidates {
		if baseRegisterValue(candidate.X, &info, assignments, roots, make(map[*types.Var]bool)) {
			result = append(result, candidate)
		}
	}
	return result
}

// Follow declarations and assignments conservatively across the package.
// Track the variables already visited to stop cycles through reassignments.
func baseRegisterValue(expr ast.Expr, info *types.Info, assignments map[*types.Var][]ast.Expr, roots map[ast.Expr]bool, visited map[*types.Var]bool) bool {
	expr = ast.Unparen(expr)
	if roots[expr] {
		return true
	}
	ident, ok := expr.(*ast.Ident)
	if !ok {
		return false
	}
	variable, ok := info.ObjectOf(ident).(*types.Var)
	if !ok || visited[variable] {
		return false
	}
	visited[variable] = true
	for _, assigned := range assignments[variable] {
		if baseRegisterValue(assigned, info, assignments, roots, visited) {
			return true
		}
	}
	return false
}
