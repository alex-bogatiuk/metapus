package compiler

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

func TestTypedRefUnsupportedSurfaces(t *testing.T) {
	reg := metadata.NewRegistry()
	reg.Register(metadata.EntityDef{Name: "Doc", Key: "doc", TableName: "doc_fixture", Type: metadata.TypeDocument, Fields: []metadata.FieldDef{{Name: "target", DBColumn: "target", Type: metadata.TypeTypedRef}, {Name: "title", DBColumn: "title", Type: metadata.TypeString}}})
	ds := &schema.Dataset{BaseTable: "doc_source", Fields: []schema.Field{{Name: "owner_id", Type: schema.TypeRef, RefEntity: "Doc"}}}
	nodes := BuildFieldTree(ds, reg, 3)
	require.Len(t, nodes, 1)
	require.Len(t, nodes[0].Children, 1)
	require.Equal(t, "title", nodes[0].Children[0].Name)
	for _, path := range []string{"target", "owner_id.target"} {
		_, err := newResolver(reg, ds, 3).ResolveForGroupBy(path)
		require.Error(t, err)
	}
}
