package postgres

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

func TestMarkedDeletionLocksReferencedEntitiesFirst(t *testing.T) {
	reference := func(name, target string) metadata.FieldDef {
		return metadata.FieldDef{Name: name, Type: metadata.TypeReference, ReferenceType: target}
	}
	registry := metadata.NewRegistry()
	for _, def := range []metadata.EntityDef{
		{Name: "Alpha", Key: "alpha", Type: metadata.TypeCatalog, Fields: []metadata.FieldDef{reference("contractId", "Contract")}},
		{Name: "Contract", Key: "contract", Type: metadata.TypeCatalog, Fields: []metadata.FieldDef{
			reference("parentId", "Contract"), reference("priceTypeId", "PriceType"),
		}},
		{Name: "Order", Key: "order", Type: metadata.TypeDocument, TableParts: []metadata.TablePartDef{{
			Name: "lines", SQLTable: "doc_orders__lines", Columns: []metadata.FieldDef{reference("contractId", "Contract")},
		}}},
		{Name: "PriceType", Key: "price_type", Type: metadata.TypeCatalog},
		{Name: "Mutual", Key: "mutual", Type: metadata.TypeCatalog, Fields: []metadata.FieldDef{reference("peerId", "Peer")}},
		{Name: "Peer", Key: "peer", Type: metadata.TypeCatalog, Fields: []metadata.FieldDef{reference("mutualId", "Mutual")}},
		{Name: "Zeta", Key: "zeta", Type: metadata.TypeCatalog},
	} {
		registry.Register(def)
	}
	repo := NewMarkedObjectsRepo(registry, nil)

	tests := []struct {
		name string
		give []string
		want []string
	}{
		{"referenced_first", []string{"Contract", "PriceType"}, []string{"PriceType", "Contract"}},
		{"chain_and_table_part", []string{"Order", "Alpha", "Contract", "PriceType", "Zeta"},
			[]string{"PriceType", "Contract", "Alpha", "Order", "Zeta"}},
		{"self_reference_ignored", []string{"Zeta", "Contract"}, []string{"Contract", "Zeta"}},
		{"cycle_falls_back_to_names", []string{"Peer", "Zeta", "Mutual"}, []string{"Zeta", "Mutual", "Peer"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, repo.lockOrder(tt.give))
		})
	}
}

// X references Z, and Y is free. Ordered within each selection, {X, Y, Z}
// would lock Y before X and {X, Y} X before Y: two runs could deadlock.
func TestMarkedDeletionSelectionsShareOneLockOrder(t *testing.T) {
	registry := metadata.NewRegistry()
	markable := map[string]metadata.EntityDef{}
	for _, def := range []metadata.EntityDef{
		{Name: "X", Key: "x", Type: metadata.TypeCatalog, Fields: []metadata.FieldDef{{Name: "zId", Type: metadata.TypeReference, ReferenceType: "Z"}}},
		{Name: "Y", Key: "y", Type: metadata.TypeCatalog},
		{Name: "Z", Key: "z", Type: metadata.TypeCatalog},
	} {
		registry.Register(def)
		markable[def.Name] = def
	}
	repo := NewMarkedObjectsRepo(registry, nil)
	selection := func(names ...string) map[string][]id.ID {
		out := map[string][]id.ID{}
		for _, name := range names {
			out[name] = []id.ID{id.New()}
		}
		return out
	}
	require.Equal(t, []string{"Y", "Z", "X"}, repo.lockSequence(markable, selection("X", "Y", "Z")))
	require.Equal(t, []string{"Y", "X"}, repo.lockSequence(markable, selection("X", "Y")))
	require.Equal(t, []string{"Z", "Unknown"}, repo.lockSequence(markable, selection("Unknown", "Z")))
}
