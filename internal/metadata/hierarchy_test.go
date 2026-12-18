package metadata

import (
	"slices"
	"testing"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
)

func TestBindHierarchyPublishesTheCatalogHierarchy(t *testing.T) {
	fields := func() []FieldDef {
		return []FieldDef{{Name: "name"}, {Name: "parentId"}, {Name: "isFolder"}, {Name: "isFolder", Extension: &ExtensionColumn{}}}
	}
	names := func(def EntityDef) []string {
		out := make([]string, 0, len(def.Fields))
		for _, field := range def.Fields {
			out = append(out, field.Name)
		}
		return out
	}

	groups := entity.Definition{Kind: entity.CatalogKind, Key: "counterparty", Hierarchy: entity.CatalogMeta{
		Hierarchical: true, HierarchyType: entity.HierarchyGroupsAndItems, FolderAsParentOnly: true,
	}}
	def := EntityDef{Fields: fields()}
	BindHierarchy(&def, groups)
	if def.Hierarchy == nil || *def.Hierarchy != (HierarchyRule{Type: entity.HierarchyGroupsAndItems, FolderParentOnly: true}) ||
		!slices.Equal(names(def), []string{"name", "parentId", "isFolder", "isFolder"}) {
		t.Fatalf("groups and items: %+v %v", def.Hierarchy, names(def))
	}

	items := entity.Definition{Kind: entity.CatalogKind, Key: "region", Hierarchy: entity.CatalogMeta{
		Hierarchical: true, HierarchyType: entity.HierarchyItemsOnly, FolderAsParentOnly: true,
	}}
	def = EntityDef{Fields: fields()}
	BindHierarchy(&def, items)
	if def.Hierarchy == nil || *def.Hierarchy != (HierarchyRule{Type: entity.HierarchyItemsOnly}) ||
		!slices.Equal(names(def), []string{"name", "parentId", "isFolder"}) {
		t.Fatalf("items only has no groups: %+v %v", def.Hierarchy, names(def))
	}

	def = EntityDef{Fields: fields()}
	BindHierarchy(&def, entity.Definition{Kind: entity.CatalogKind, Key: "organization"})
	if def.Hierarchy != nil || !slices.Equal(names(def), []string{"name", "isFolder"}) {
		t.Fatalf("a flat catalog keeps only an extension's field: %+v %v", def.Hierarchy, names(def))
	}

	document := EntityDef{Fields: fields()}
	BindHierarchy(&document, entity.Definition{Kind: entity.DocumentKind, Key: "waybill"})
	if document.Hierarchy != nil || len(document.Fields) != 4 {
		t.Fatal("a document is left as it is")
	}
}
