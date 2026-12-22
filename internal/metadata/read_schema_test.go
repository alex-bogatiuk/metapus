package metadata

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReadSchema(t *testing.T) {
	for _, fields := range [][]FieldDef{
		{{Name: "a"}, {Name: "a"}},
		{{Name: "a", Calc: "b+1"}},
		{{Name: "a", Calc: "b+1"}, {Name: "b", Calc: "a+1"}},
	} {
		require.Panics(t, func() { NewRegistry().Register(EntityDef{Key: "probe", Type: TypeCatalog, Fields: fields}) })
	}
	base, addon := NewRegistry(), NewRegistry()
	def := EntityDef{Key: "probe", Type: TypeCatalog, Fields: []FieldDef{{Name: "parentId", ReferenceType: "probe"}, {Name: "total", Calc: "sum(lines.price)"}}, TableParts: []TablePartDef{{Name: "lines", Columns: []FieldDef{{Name: "price"}}}}}
	base.Register(def)
	def.Fields = append(def.Fields, FieldDef{Name: "extra", Extension: &ExtensionColumn{Table: "addon", Column: "extra"}})
	addon.Register(def)
	_, ok := base.ReadSchema("probe").Field("extra")
	require.False(t, ok)
	f, ok := addon.ReadSchema("probe").Field("extra")
	require.True(t, ok)
	f.Extension.Table = "other"
	original, _ := addon.ReadSchema("probe").Field("extra")
	require.Equal(t, "addon", original.Extension.Table)
	total, _ := base.ReadSchema("probe").Field("total")
	require.Equal(t, []string{"lines.price"}, total.Requires)
}
