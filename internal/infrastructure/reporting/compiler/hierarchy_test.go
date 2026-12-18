package compiler

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type reportOrg struct{ entity.Catalog }

// TestReportPathsFollowCatalogHierarchy: a report reaches parentId through a
// reference only when the catalog is hierarchical (metadata.BindHierarchy).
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
			def.Key, def.TableName = "org", "cat_orgs"
			metadata.BindHierarchy(&def, entity.Definition{Kind: entity.CatalogKind, Key: "org", Hierarchy: c.meta})
			reg.Register(def)
			ds := &schema.Dataset{BaseTable: "doc_source", Fields: []schema.Field{{Name: "organization_id", Type: schema.TypeRef, RefEntity: "Org"}}}
			_, err := newResolver(reg, ds, 3).ResolveForGroupBy("organization_id.name")
			require.NoError(t, err)
			_, err = newResolver(reg, ds, 3).ResolveForGroupBy("organization_id.parentId")
			if c.meta.Hierarchical {
				require.NoError(t, err)
			} else {
				require.Error(t, err, "a flat catalog has no parentId to report on")
			}
		})
	}
}
