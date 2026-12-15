package compiler

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// A reference opens its target and shows its presentation at every depth of
// the field tree: a document by its number, a catalog by its name.
func TestNestedReferencesKnowTheirTarget(t *testing.T) {
	reg := metadata.NewRegistry()
	reg.Register(metadata.EntityDef{Name: "Order", Key: "order", TableName: "doc_orders", Type: metadata.TypeDocument, RoutePrefix: "order"})
	reg.Register(metadata.EntityDef{Name: "Contract", Key: "contract", TableName: "cat_contracts", Type: metadata.TypeCatalog, RoutePrefix: "contracts", Fields: []metadata.FieldDef{
		{Name: "orderId", DBColumn: "order_id", Type: metadata.TypeReference, ReferenceType: "order"},
		{Name: "ownerId", DBColumn: "owner_id", Type: metadata.TypeReference, ReferenceType: "contract"},
	}})
	ds := &schema.Dataset{BaseTable: "base", Fields: []schema.Field{{Name: "contract_id", Type: schema.TypeRef, RefEntity: "contract"}}}
	nodes := BuildFieldTree(ds, reg, 3)
	require.Len(t, nodes, 1)
	require.Equal(t, "catalog", nodes[0].RefCategory)
	children := map[string]string{}
	for _, child := range nodes[0].Children {
		children[child.Name] = child.RefCategory + ":" + child.RefPresentation
	}
	require.Equal(t, "document:number", children["orderId"])
	require.Equal(t, "catalog:name", children["ownerId"])
}
