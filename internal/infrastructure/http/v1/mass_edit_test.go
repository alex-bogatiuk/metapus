package v1

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type massEditDocument struct {
	entity.Document
}

func (massEditDocument) EntityDefinition() entity.Definition {
	return entity.Definition{Kind: entity.DocumentKind, Key: "mass_doc", Name: "MassDoc", Route: "mass-docs", Table: "doc_mass_docs"}
}

func TestMassEditOpensOnlyPlainFields(t *testing.T) {
	t.Parallel()
	catalog := func() *AutoCatalog[extPart, *extPart] { return Catalog[extPart](metadata.Presentation{}) }
	for _, name := range []string{"code", "name", "ownerId", "isFolder", "attributes", "version", "deletionMark", "unknown", ""} {
		require.Panics(t, func() { catalog().MassEdit(name) }, name)
	}
	require.Panics(t, func() { catalog().MassEdit("article", "article") })
	require.Panics(t, func() { Extend[extPart, extPartShop]("shop", "Магазин").MassEdit("normalized") }, "a read-only field")
	require.Panics(t, func() { Extend[extPart, extPartShop]("shop", "Магазин").MassEdit("article") }, "a field of the catalog")
	require.Panics(t, func() { Extend[massEditDocument, extPartShop]("shop", "Магазин").MassEdit("brand") }, "a document's field")
}

func TestMassEditMarksFieldsOfEveryLayer(t *testing.T) {
	t.Parallel()
	reg := NewFactoryRegistry()
	reg.RegisterCatalog(Catalog[extPart](metadata.Presentation{Singular: "Запчасть", Plural: "Запчасти"}).MassEdit("article"))
	reg.RegisterExtension(Extend[extPart, extPartShop]("shop", "Магазин").MassEdit("brand"))
	ResolvePoints(reg)
	require.Contains(t, derivedCodes(reg), "processing:change_catalog:run")
	def := metadata.EntityDef{Fields: []metadata.FieldDef{{Name: "name"}, {Name: "article"}, {Name: "brand"}, {Name: "original"}}}
	markMassEdit(&def, reg.Catalogs()[0])
	var open []string
	for _, field := range def.Fields {
		if field.MassEdit {
			open = append(open, field.Name)
		}
	}
	require.Equal(t, []string{"article", "brand"}, open)

	closed := NewFactoryRegistry()
	closed.RegisterCatalog(Catalog[extPart](metadata.Presentation{Singular: "Запчасть", Plural: "Запчасти"}))
	ResolvePoints(closed)
	require.NotContains(t, derivedCodes(closed), "processing:change_catalog:run", "nothing to change")
}

// The parameters of a run are stored and read back with the values as they came.
func TestMassEditValueKeepsItsWireForm(t *testing.T) {
	t.Parallel()
	const wire = `[{"field":"a","value":null},{"field":"b","value":"1.50"},{"field":"c","value":{"x":[1,2]}}]`
	var values []massEditValue
	require.NoError(t, json.UnmarshalStrict([]byte(wire), &values))
	raw, err := json.Marshal(values)
	require.NoError(t, err)
	require.JSONEq(t, wire, string(raw))
	require.NoError(t, json.UnmarshalStrict([]byte(`[{"field":"a"}]`), &values))
	require.Empty(t, values[0].Value.raw)
}
