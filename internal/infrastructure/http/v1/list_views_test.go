package v1

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type viewsOnly struct {
	ReadMetadataRegistration
	views []metadata.ListViewDef
}

func (v viewsOnly) listViewDefs() []metadata.ListViewDef { return v.views }

func TestListViewsAreCheckedAtStart(t *testing.T) {
	t.Parallel()
	bind := func(views ...metadata.ListViewDef) func() {
		return func() {
			def := metadata.EntityDef{Key: "order", Fields: []metadata.FieldDef{{Name: "status", EnumValues: []metadata.EnumValue{{Value: "open"}, {Value: "done"}}}, {Name: "number"}}}
			bindListViews(&def, viewsOnly{views: views})
		}
	}
	view := func(field, operator string, value any) metadata.ListViewDef {
		return metadata.ListViewDef{Key: "k", Name: "Вид", Filters: map[string]metadata.ListViewFilter{field: {Operator: operator, Value: value}}}
	}
	require.NotPanics(t, bind())
	require.NotPanics(t, bind(view("status", "eq", "open")))
	require.NotPanics(t, bind(view("status", "in", []string{"open", "done"})))
	require.NotPanics(t, bind(view("number", "neq", "1")))
	for want, give := range map[string]func(){
		`document order: list view "k": unknown field "state"`:                                bind(view("state", "eq", "open")),
		`document order: list view "k": field "status" has no value "opened"`:                 bind(view("status", "eq", "opened")),
		`document order: list view "k": field "status" has no value "gone"`:                   bind(view("status", "in", []string{"open", "gone"})),
		`document order: list view "k": field "status": operator "in" needs a list of values`: bind(view("status", "in", "open")),
		`document order: list view "k": field "status": operator "like" is not supported`:     bind(view("status", "like", "open")),
		`document order: list view "k": field "status": no value`:                             bind(view("status", "eq", nil)),
		`document order: list view "k": duplicate key`:                                        bind(view("status", "eq", "open"), view("status", "eq", "done")),
		`document order: list view "k": key, name and filters are required`:                   bind(metadata.ListViewDef{Key: "k", Name: "Вид"}),
	} {
		require.PanicsWithValue(t, want, give)
	}
}
