package entity

import (
	"github.com/stretchr/testify/require"
	"testing"
)

func TestEntityDefinitionRejectsInvalidIdentity(t *testing.T) {
	base := Definition{Kind: CatalogKind, Key: "vehicle", Name: "Vehicle", Route: "vehicles", Table: "cat_vehicles"}
	require.NoError(t, base.Validate())
	for _, change := range []func(*Definition){
		func(d *Definition) { d.Key = "vehicle;drop" }, func(d *Definition) { d.Name = "" }, func(d *Definition) { d.Route = "../vehicles" }, func(d *Definition) { d.Table = "cat_vehicles;drop" }, func(d *Definition) { d.Kind = "other" },
	} {
		copy := base
		change(&copy)
		require.Error(t, copy.Validate())
	}
}

func TestDefinitionValidateHierarchy(t *testing.T) {
	catalog := Definition{Kind: CatalogKind, Key: "region", Name: "Region", Route: "regions", Table: "cat_regions"}
	for name, meta := range map[string]CatalogMeta{
		"groups and items": {Hierarchical: true, HierarchyType: HierarchyGroupsAndItems, FolderAsParentOnly: true, MaxDepth: 3},
		"items only":       {Hierarchical: true, HierarchyType: HierarchyItemsOnly},
		"flat":             {},
	} {
		valid := catalog
		valid.Hierarchy = meta
		require.NoError(t, valid.Validate(), name)
	}

	document := Definition{Kind: DocumentKind, Key: "waybill", Name: "Waybill", Route: "waybills", Table: "doc_waybills",
		Hierarchy: CatalogMeta{Hierarchical: true, HierarchyType: HierarchyGroupsAndItems}}
	require.ErrorContains(t, document.Validate(), "only catalogs are hierarchical")
	for name, meta := range map[string]CatalogMeta{
		"unknown type":            {Hierarchical: true},
		"other type":              {Hierarchical: true, HierarchyType: "tree"},
		"negative depth":          {Hierarchical: true, HierarchyType: HierarchyGroupsAndItems, MaxDepth: -1},
		"items only folder rule":  {Hierarchical: true, HierarchyType: HierarchyItemsOnly, FolderAsParentOnly: true},
		"flat with a type":        {HierarchyType: HierarchyGroupsAndItems},
		"flat with a depth":       {MaxDepth: 2},
		"flat with a folder rule": {FolderAsParentOnly: true},
	} {
		invalid := catalog
		invalid.Hierarchy = meta
		require.Error(t, invalid.Validate(), name)
	}
}
