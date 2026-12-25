package compiler

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	reportcontract "github.com/alex-bogatiuk/metapus/internal/domain/reports/contract"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type reportOrg struct{ entity.Catalog }

// TestReportPathsFollowCatalogHierarchy: a report reaches parentId through a
// reference, and what lies behind it, only when the catalog is hierarchical
// (metadata.BindHierarchy). Only then are its objects filtered by a group.
func TestReportPathsFollowCatalogHierarchy(t *testing.T) {
	for _, c := range []struct {
		name string
		meta entity.CatalogMeta
	}{
		{"flat", entity.CatalogMeta{}},
		{"groups", entity.CatalogMeta{Hierarchical: true, HierarchyType: entity.HierarchyGroupsAndItems}},
	} {
		t.Run(c.name, func(t *testing.T) {
			reg := metadata.NewRegistry()
			def := metadata.Inspect(reportOrg{}, "Org", metadata.TypeCatalog)
			def.Key, def.TableName, def.RoutePrefix = "org", "cat_orgs", "orgs"
			metadata.BindHierarchy(&def, entity.Definition{Kind: entity.CatalogKind, Key: "org", Hierarchy: c.meta})
			reg.Register(def)
			ds := &schema.Dataset{Fields: []schema.Field{{Name: "organization_id", Type: schema.TypeRef, RefEntity: "Org"}}}
			_, err := newResolver(reg, ds).ResolveForGroupBy("organization_id.name")
			require.NoError(t, err)
			_, err = newResolver(reg, ds).ResolveForGroupBy("organization_id.parentId")
			root := BuildFieldTree(ds, reg)[0]
			i := slices.IndexFunc(root.Children, func(n reportcontract.FieldTreeNode) bool { return n.Name == "parentId" })
			if !c.meta.Hierarchical {
				require.Error(t, err, "a flat catalog has no parentId to report on")
				require.Nil(t, root.RefHierarchy)
				require.Negative(t, i)
				return
			}
			require.NoError(t, err)
			parent := root.Children[i]
			for _, node := range []reportcontract.FieldTreeNode{root, parent} {
				require.Equal(t, &metadata.HierarchyRule{Type: entity.HierarchyGroupsAndItems}, node.RefHierarchy, node.Key)
				require.Equal(t, "orgs", node.RefRoute, node.Key)
				require.NotEmpty(t, node.Children, node.Key)
			}
			resolver := newResolver(reg, ds)
			column, err := resolver.ResolveForGroupBy("organization_id.parentId.name")
			require.NoError(t, err)
			require.Equal(t, "j2.name", column)
			require.Equal(t, JoinStep{Entity: "org", Alias: "j2", Table: "cat_orgs", JoinKey: "parent_id", ParentAlias: "j1"}, resolver.Joins()[1])
		})
	}
}
