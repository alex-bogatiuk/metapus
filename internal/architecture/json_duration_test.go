package architecture_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDurationFieldsStayOutOfJSON(t *testing.T) {
	t.Parallel()

	t.Run("main module", func(t *testing.T) {
		root := repositoryRoot(t)
		checkedFiles := 0
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() {
				if path == root {
					return nil
				}
				name := entry.Name()
				if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") ||
					name == "node_modules" || name == "vendor" || name == "testdata" ||
					path == filepath.Join(root, "db", "backup") {
					return filepath.SkipDir
				}
				if _, err := os.Stat(filepath.Join(path, "go.mod")); !os.IsNotExist(err) {
					if err != nil {
						return err
					}
					return filepath.SkipDir
				}
				return nil
			}
			if filepath.Ext(path) != ".go" || strings.HasSuffix(path, "_test.go") {
				return nil
			}

			source, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			violations, err := durationJSONViolations(path, source)
			if err != nil {
				return err
			}
			checkedFiles++
			for _, violation := range violations {
				t.Error(violation)
			}
			return nil
		})
		require.NoError(t, err)
		require.NotZero(t, checkedFiles)
	})

	t.Run("duration field fixture", func(t *testing.T) {
		const source = `package fixture
import "time"

type Wire struct {
	Label string §json:"label"§
	Value time.Duration §json:"value"§
	Pointer *time.Duration §json:"pointer"§
	Slice []*time.Duration
	Array [2]time.Duration
	MapValue map[string]*time.Duration §json:"mapValue,omitempty"§
	MapKey map[time.Duration]string
	Generic Optional[time.Duration]
	GenericList Pair[string, []time.Duration]
	Tagged time.Duration §json:"tagged,format:iso8601"§
	Ignored time.Duration §json:"-"§
	hidden time.Duration
	Function func(time.Duration)
	Channel chan time.Duration
}

type Embedded struct {
	Label string §json:"label"§
	time.Duration
}

type EmbeddedPointer struct {
	Label string §json:"label"§
	*time.Duration
}

type ProcessConfig struct {
	Wait time.Duration
}

type Optional[T any] struct{ Value T }
type Pair[T, U any] struct{ First T; Second U }
`
		violations, err := durationJSONViolations("fixture.go", []byte(strings.ReplaceAll(source, "§", "`")))
		require.NoError(t, err)

		require.Equal(t, []string{
			"fixture.go:6: Value requires json:\"-\"",
			"fixture.go:7: Pointer requires json:\"-\"",
			"fixture.go:8: Slice requires json:\"-\"",
			"fixture.go:9: Array requires json:\"-\"",
			"fixture.go:10: MapValue requires json:\"-\"",
			"fixture.go:11: MapKey requires json:\"-\"",
			"fixture.go:12: Generic requires json:\"-\"",
			"fixture.go:13: GenericList requires json:\"-\"",
			"fixture.go:14: Tagged requires json:\"-\"",
			"fixture.go:23: Duration requires json:\"-\"",
			"fixture.go:28: Duration requires json:\"-\"",
		}, violations)
	})

	t.Run("JSON tags", func(t *testing.T) {
		const source = `package fixture
import "time"

type ProcessConfig struct {
	Token string §json:"-"§
	Wait time.Duration
}

type Payload struct {
	Wait time.Duration §json:"wait"§
}
`
		violations, err := durationJSONViolations("tags.go", []byte(strings.ReplaceAll(source, "§", "`")))
		require.NoError(t, err)
		require.Equal(t, []string{`tags.go:10: Wait requires json:"-"`}, violations)
	})

	t.Run("nested structs", func(t *testing.T) {
		const source = `package fixture
import "time"

type Payload struct {
	Retry struct{ Wait time.Duration } §json:"retry"§
	Steps []struct{ Delay time.Duration } §json:"steps"§
	Pointer *struct{ After time.Duration }
	Array [2]struct{ Interval time.Duration }
	Map map[struct{ Key time.Duration }]*struct{ Value time.Duration }
	Generic Box[struct{ Backoff time.Duration }]
	GenericList Pair[time.Duration, struct{ Pause time.Duration }]
	Tagged struct{ Once time.Duration §json:"once"§ }
	Ignored struct{ Wait time.Duration } §json:"-"§
	privateField struct{ Wait time.Duration }
	Function func() struct{ Wait time.Duration }
	Channel chan struct{ Wait time.Duration }
}

type Box[T any] struct{ Value T }
type Pair[T, U any] struct{ First T; Second U }
`
		violations, err := durationJSONViolations("nested.go", []byte(strings.ReplaceAll(source, "§", "`")))
		require.NoError(t, err)
		require.ElementsMatch(t, []string{
			`nested.go:5: Wait requires json:"-"`,
			`nested.go:6: Delay requires json:"-"`,
			`nested.go:7: After requires json:"-"`,
			`nested.go:8: Interval requires json:"-"`,
			`nested.go:9: Key requires json:"-"`,
			`nested.go:9: Value requires json:"-"`,
			`nested.go:10: Backoff requires json:"-"`,
			`nested.go:11: GenericList requires json:"-"`,
			`nested.go:11: Pause requires json:"-"`,
			`nested.go:12: Once requires json:"-"`,
		}, violations)
	})

	t.Run("time imports and embedding", func(t *testing.T) {
		const source = `package fixture
import _ "time"
import "time"
import clock "time"
import elapsed "time"
import . "time"

type Payload struct {
	Label string §json:"label"§
	Plain time.Duration
	Aliased clock.Duration
	Dot Duration
	box[elapsed.Duration]
	*optional[elapsed.Duration] §json:",omitempty"§
	named[elapsed.Duration] §json:"named"§
}

type box[T any] struct{ Value T }
type optional[T any] struct{ Value T }
type named[T any] struct{ Value T }
`
		violations, err := durationJSONViolations("imports.go", []byte(strings.ReplaceAll(source, "§", "`")))
		require.NoError(t, err)
		require.Equal(t, []string{
			`imports.go:10: Plain requires json:"-"`,
			`imports.go:11: Aliased requires json:"-"`,
			`imports.go:12: Dot requires json:"-"`,
			`imports.go:13: box requires json:"-"`,
			`imports.go:14: optional requires json:"-"`,
		}, violations)
	})

	t.Run("forbidden option fixture", func(t *testing.T) {
		const source = `package fixture
import "encoding/json"

// ExperimentalSupportFormatTag and FormatDurationAsNano would alter JSON behavior.
func ExperimentalSupportFormatTag() bool { return true }
var _ = ExperimentalSupportFormatTag()
var _ = json.FormatDurationAsNano(true)
var _ = json.FormatDurationAsNano(false)
var _ = "ExperimentalSupportFormatTag"
var FormatDurationAsNanoExample bool
`
		violations, err := durationJSONViolations("options.go", []byte(source))
		require.NoError(t, err)
		require.Equal(t, []string{
			"options.go:5: ExperimentalSupportFormatTag is forbidden",
			"options.go:6: ExperimentalSupportFormatTag is forbidden",
			"options.go:7: FormatDurationAsNano is forbidden",
			"options.go:8: FormatDurationAsNano is forbidden",
		}, violations)
	})
}

func durationJSONViolations(path string, source []byte) ([]string, error) {
	files := token.NewFileSet()
	file, err := parser.ParseFile(files, path, source, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	violations := durationFieldViolations(files, file)
	for node := range ast.Preorder(file) {
		ident, ok := node.(*ast.Ident)
		if !ok {
			continue
		}
		switch ident.Name {
		case "ExperimentalSupportFormatTag", "FormatDurationAsNano":
			pos := files.Position(ident.Pos())
			violations = append(violations, fmt.Sprintf("%s:%d: %s is forbidden", pos.Filename, pos.Line, ident.Name))
		}
	}
	return violations, nil
}

func durationFieldViolations(files *token.FileSet, file *ast.File) []string {
	timePackages := make(map[string]bool)
	for _, spec := range file.Imports {
		if path, _ := strconv.Unquote(spec.Path.Value); path != "time" {
			continue
		}
		name := "time"
		if spec.Name != nil {
			name = spec.Name.Name
		}
		if name != "_" {
			timePackages[name] = true
		}
	}
	if len(timePackages) == 0 {
		return nil
	}

	var violations []string
	report := func(field *ast.Ident) {
		pos := files.Position(field.Pos())
		violations = append(violations, fmt.Sprintf("%s:%d: %s requires json:\"-\"", pos.Filename, pos.Line, field.Name))
	}
	ast.Inspect(file, func(node ast.Node) bool {
		if structure, ok := node.(*ast.StructType); ok {
			checkDurationStruct(structure, false, timePackages, report)
			return false
		}
		return true
	})
	return violations
}

func checkDurationStruct(structure *ast.StructType, inJSON bool, timePackages map[string]bool, report func(*ast.Ident)) {
	if !inJSON {
		for _, field := range structure.Fields.List {
			tag, tagged := durationFieldJSONTag(field)
			if tagged && tag != "-" {
				inJSON = true
				break
			}
		}
	}

	for _, field := range structure.Fields.List {
		tag, _ := durationFieldJSONTag(field)
		var exposed []*ast.Ident
		if inJSON && tag != "-" {
			exposed = exposedDurationFieldNames(field, tag)
		}
		if containsDuration(field.Type, timePackages, func(nested *ast.StructType) {
			checkDurationStruct(nested, len(exposed) > 0, timePackages, report)
		}) {
			for _, name := range exposed {
				report(name)
			}
		}
	}
}

func exposedDurationFieldNames(field *ast.Field, tag string) []*ast.Ident {
	if len(field.Names) == 0 {
		name := embeddedFieldName(field.Type)
		jsonName, _, _ := strings.Cut(tag, ",")
		// An embedded struct without a JSON name can promote exported fields,
		// even when the embedded type is unexported.
		if name != nil && (name.IsExported() || jsonName == "") {
			return []*ast.Ident{name}
		}
		return nil
	}
	var names []*ast.Ident
	for _, name := range field.Names {
		if name.IsExported() {
			names = append(names, name)
		}
	}
	return names
}

func durationFieldJSONTag(field *ast.Field) (string, bool) {
	if field.Tag == nil {
		return "", false
	}
	tag, err := strconv.Unquote(field.Tag.Value)
	if err != nil {
		return "", false
	}
	return reflect.StructTag(tag).Lookup("json")
}

// A nested struct owns its own field diagnostics. The return value describes
// duration occurrences in the enclosing field's type outside such structs.
func containsDuration(expr ast.Expr, timePackages map[string]bool, visitStruct func(*ast.StructType)) bool {
	switch typ := ast.Unparen(expr).(type) {
	case *ast.StructType:
		visitStruct(typ)
	case *ast.StarExpr:
		return containsDuration(typ.X, timePackages, visitStruct)
	case *ast.ArrayType:
		return containsDuration(typ.Elt, timePackages, visitStruct)
	case *ast.MapType:
		key := containsDuration(typ.Key, timePackages, visitStruct)
		value := containsDuration(typ.Value, timePackages, visitStruct)
		return key || value
	case *ast.IndexExpr:
		return containsDuration(typ.Index, timePackages, visitStruct)
	case *ast.IndexListExpr:
		found := false
		for _, arg := range typ.Indices {
			if containsDuration(arg, timePackages, visitStruct) {
				found = true
			}
		}
		return found
	case *ast.SelectorExpr:
		pkg, ok := typ.X.(*ast.Ident)
		return ok && timePackages[pkg.Name] && typ.Sel.Name == "Duration"
	case *ast.Ident:
		return timePackages["."] && typ.Name == "Duration"
	}
	return false
}

func embeddedFieldName(expr ast.Expr) *ast.Ident {
	switch typ := ast.Unparen(expr).(type) {
	case *ast.StarExpr:
		return embeddedFieldName(typ.X)
	case *ast.IndexExpr:
		return embeddedFieldName(typ.X)
	case *ast.IndexListExpr:
		return embeddedFieldName(typ.X)
	case *ast.SelectorExpr:
		return typ.Sel
	case *ast.Ident:
		return typ
	}
	return nil
}
