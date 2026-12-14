package metadata

import (
	"slices"
	"testing"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
)

func TestTypedRefDeclaration(t *testing.T) {
	type Embedded struct {
		Target entity.TypedRef `json:"target" db:"target" meta:"refs:a|b"`
	}
	type hidden struct {
		Target entity.TypedRef `json:"target" db:"target" meta:"refs:a|b"`
	}
	type line struct{ Embedded }
	type model struct {
		Embedded
		Lines []line `json:"lines"`
	}
	d := Inspect(model{}, "Doc", TypeDocument)
	d.TableName = "doc_test"
	d.TableParts[0].SQLTable = "doc_test__lines"
	d.ResolveTypedRefs(map[string]string{"a": "Alpha", "b": "Beta"})
	for _, f := range []FieldDef{d.Fields[0], d.TableParts[0].Columns[0]} {
		if f.Type != TypeTypedRef || !slices.Equal(f.AllowedRefTypes, []string{"Alpha", "Beta"}) {
			t.Fatal(f)
		}
	}
	for _, give := range []any{struct{ entity.TypedRef }{},
		struct {
			Lines []struct{ hidden } `json:"lines"`
		}{},
		struct {
			Lines []struct{ *Embedded } `json:"lines"`
		}{},
		struct {
			Embedded
			Hidden string `db:"target_type" json:"-"`
		}{}, struct {
			Target entity.TypedRef `db:"target"`
		}{}, struct {
			Target entity.TypedRef `json:"target" db:"target" meta:"refs:missing"`
		}{}, struct {
			Target entity.TypedRef `json:"target" db:"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" meta:"refs:a"`
		}{}, struct {
			Embedded
			Other string `db:"target_type"`
		}{}} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("accepted %T", give)
				}
			}()
			invalid := Inspect(give, "Doc", TypeDocument)
			invalid.TableName = "doc_test"
			invalid.ResolveTypedRefs(map[string]string{"a": "Alpha", "b": "Beta"})
		}()
	}
}
