package v1

import (
	"fmt"
	"reflect"
	"slices"

	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// ListViews gives the document's list ready views («Открытые», «В работе»),
// in the order given. Everybody who reads the list sees them beside the views
// saved by the users; they come with the configuration, so nobody changes or
// deletes them. A view by a field the user may not see is not offered.
func (r *AutoDocument[T, PT]) ListViews(views ...metadata.ListViewDef) *AutoDocument[T, PT] {
	r.listViews = append(r.listViews, views...)
	return r
}

type listViewProvider interface {
	listViewDefs() []metadata.ListViewDef
}

func (r *AutoDocument[T, PT]) listViewDefs() []metadata.ListViewDef { return r.listViews }

func bindListViews(def *metadata.EntityDef, factory ReadMetadataRegistration) {
	provider, ok := factory.(listViewProvider)
	if !ok {
		return
	}
	def.ListViews = provider.listViewDefs()
	keys := map[string]bool{}
	for _, view := range def.ListViews {
		fail := func(format string, args ...any) {
			panic(fmt.Sprintf("document %s: list view %q: ", def.Key, view.Key) + fmt.Sprintf(format, args...))
		}
		if view.Key == "" || view.Name == "" || len(view.Filters) == 0 {
			fail("key, name and filters are required")
		}
		if keys[view.Key] {
			fail("duplicate key")
		}
		keys[view.Key] = true
		for name, condition := range view.Filters {
			i := slices.IndexFunc(def.Fields, func(f metadata.FieldDef) bool { return f.Name == name })
			if i < 0 {
				fail("unknown field %q", name)
			}
			checkListViewValue(def.Fields[i], condition, fail)
		}
	}
}

func checkListViewValue(field metadata.FieldDef, condition metadata.ListViewFilter, fail func(string, ...any)) {
	value := reflect.ValueOf(condition.Value)
	values := []reflect.Value{value}
	switch condition.Operator {
	case "eq", "neq":
	case "in", "nin":
		if value.Kind() != reflect.Slice || value.Len() == 0 {
			fail("field %q: operator %q needs a list of values", field.Name, condition.Operator)
		}
		values = values[:0]
		for i := range value.Len() {
			values = append(values, reflect.Indirect(value.Index(i)))
		}
	default:
		fail("field %q: operator %q is not supported", field.Name, condition.Operator)
	}
	for _, v := range values {
		if !v.IsValid() {
			fail("field %q: no value", field.Name)
		}
		if len(field.EnumValues) > 0 && !slices.ContainsFunc(field.EnumValues, func(e metadata.EnumValue) bool { return e.Value == fmt.Sprint(v) }) {
			fail("field %q has no value %q", field.Name, fmt.Sprint(v))
		}
	}
}
