package metadata

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
)

func TestTypedRefFilterMeta(t *testing.T) {
	reg := NewRegistry()
	pair := FieldDef{Name: "target", Type: TypeTypedRef, AllowedRefTypes: []string{"A", "B"}}
	reg.Register(EntityDef{Name: "A", Type: TypeCatalog, Presentation: Presentation{Singular: "Alpha"}, RoutePrefix: "as", Fields: []FieldDef{pair}})
	reg.Register(EntityDef{Name: "B", Type: TypeDocument, Presentation: Presentation{Singular: "Beta"}, RoutePrefix: "bs"})
	reg.RegisterReferenceMapping("a", "A")
	def := EntityDef{Fields: []FieldDef{pair, {Name: "ownerId", Type: TypeReference, ReferenceType: "a"}}, RefEndpoints: map[string]string{"a": "/a"}, TableParts: []TablePartDef{{Name: "lines", Columns: []FieldDef{pair}}}}
	fields := def.ToFilterMeta(reg)
	require.Len(t, fields, 3)
	require.Equal(t, "A", fields[1].RefEntityName)
	require.Empty(t, fields[1].RefFields)
	for j, key := range map[int]string{0: "target", 2: "lines.target"} {
		m := fields[j]
		require.Equal(t, key, m.Key)
		require.Equal(t, "typed_ref", m.FieldType)
		require.Empty(t, m.RefFields)
		require.Equal(t, []entity.RefOption{{Name: "A", Label: "Alpha", Route: "as", Category: "catalog"}, {Name: "B", Label: "Beta", Route: "bs", Category: "document"}}, m.AllowedRefTypes)
	}
}
