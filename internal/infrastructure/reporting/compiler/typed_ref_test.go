package compiler

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	reportcontract "github.com/alex-bogatiuk/metapus/internal/domain/reports/contract"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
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

func TestTypedRefDatasetValidation(t *testing.T) {
	reg := metadata.NewRegistry()
	reg.Register(metadata.EntityDef{Key: "doc", Name: "Doc", Type: metadata.TypeDocument, Fields: []metadata.FieldDef{{DBColumn: "target", Type: metadata.TypeTypedRef, AllowedRefTypes: []string{"Doc"}}}})
	reg.Register(metadata.EntityDef{Key: "cat", Name: "Cat", Type: metadata.TypeCatalog})
	makeDS := func() *schema.Dataset {
		return &schema.Dataset{Key: "journal", Sources: []schema.Source{{Key: "base", Entity: "doc", Alias: "base"}}, Fields: []schema.Field{{Name: "target", Alias: "alias", Type: schema.TypeTypedRef, RefEntities: []string{"doc"}, Access: []schema.FieldAccess{{Entity: "doc", Fields: []string{"target"}}}}}}
	}
	ds := makeDS()
	for range 2 {
		bound := NewCompiler(reg, []*schema.Dataset{ds}, nil).GetDataset(ds.Key)
		require.Equal(t, []string{"Doc"}, schema.RefTypes(&bound.Fields[0]))
		require.Equal(t, []string{"doc"}, ds.Fields[0].RefEntities)
		require.Empty(t, schema.RefTypes(&ds.Fields[0]))
	}
	tests := map[string]func(*schema.Dataset, *schema.Field){
		"unknown":  func(_ *schema.Dataset, f *schema.Field) { f.RefEntities = []string{"unknown"} },
		"empty":    func(_ *schema.Dataset, f *schema.Field) { f.RefEntities = nil },
		"sortable": func(_ *schema.Dataset, f *schema.Field) { f.Sortable = true },
		"sort":     func(d *schema.Dataset, _ *schema.Field) { d.DefaultSort = &schema.SortDef{Column: "alias"} },
		"measure":  func(_ *schema.Dataset, f *schema.Field) { f.Kind = schema.FieldMeasure },
		"money":    func(_ *schema.Dataset, f *schema.Field) { f.Money = &reportcontract.MoneySources{} },
		"agg":      func(_ *schema.Dataset, f *schema.Field) { f.Agg = schema.AggSum },
		"executor": func(d *schema.Dataset, _ *schema.Field) { d.ExecutorKey = "exec" },
		"missing":  func(d *schema.Dataset, f *schema.Field) { d.Sources[0].Entity = "cat"; f.Access[0].Entity = "cat" },
		"wider":    func(_ *schema.Dataset, f *schema.Field) { f.RefEntities = []string{"doc", "cat"} },
		"access":   func(_ *schema.Dataset, f *schema.Field) { f.Access = nil },
	}
	for _, key := range []string{"target_type", "target_id"} {
		tests["physical "+key] = func(_ *schema.Dataset, f *schema.Field) { *f = schema.Field{Name: key, Type: schema.TypeString} }
		tests[key] = func(_ *schema.Dataset, f *schema.Field) { f.Access[0].Fields = []string{"target", key} }
	}
	for _, key := range []string{"alias", "alias_type", "alias_id", "aliasDisplay"} {
		tests["collision "+key] = func(d *schema.Dataset, _ *schema.Field) { d.Fields = append(d.Fields, schema.Field{Name: key}) }
		tests["alias collision "+key] = func(d *schema.Dataset, _ *schema.Field) {
			d.Fields = append(d.Fields, schema.Field{Name: "other", Alias: key})
		}
		tests["filter "+key] = func(d *schema.Dataset, _ *schema.Field) { d.Filters = []schema.FilterDef{{Key: key}} }
	}
	for name, change := range tests {
		t.Run(name, func(t *testing.T) {
			ds := makeDS()
			change(ds, &ds.Fields[0])
			require.Panics(t, func() { NewCompiler(reg, []*schema.Dataset{ds}, nil) })
		})
	}
}

type countingResolver struct{ sizes []int }

func (r *countingResolver) ResolveRefs(_ context.Context, batch []domain.RefResolveRequest) ([]domain.RefResolveResult, error) {
	r.sizes = append(r.sizes, len(batch))
	return nil, nil
}

func TestTypedRefResolveBatches(t *testing.T) {
	reg := metadata.NewRegistry()
	for _, name := range []string{"A", "B"} {
		reg.Register(metadata.EntityDef{Name: name, Key: name, Type: metadata.TypeDocument})
	}
	ds := &schema.Dataset{}
	for _, name := range []string{"one", "two"} {
		field := schema.Field{Name: name, Type: schema.TypeTypedRef}
		schema.BindRefTypes(&field, []string{"A", "B"})
		ds.Fields = append(ds.Fields, field)
	}
	rows := make([]map[string]any, 0, readaccess.IDBatchSize+1)
	b := id.New()
	for range readaccess.IDBatchSize + 1 {
		uid := id.New()
		rows = append(rows, map[string]any{"one_type": "A", "one_id": uid.String(), "two_type": "A", "two_id": uid.String()})
	}
	for _, row := range rows[:2] {
		row["two_type"] = "B"
		row["two_id"] = b.String()
	}
	ctx := readaccess.WithService(t.Context(), postgres.NewAuthorizedReadService(reg, nil))
	resolver := new(countingResolver)
	require.NoError(t, resolveReportRefs(ctx, reg, resolver, ds, rows, map[string]bool{"one": true, "two": true}))
	require.ElementsMatch(t, []int{1, 1, readaccess.IDBatchSize}, resolver.sizes)
	require.Equal(t, entity.NewTypedRef("B", b), rows[0]["two"])
	for _, row := range []map[string]any{{"one_type": "A"}, {"one_id": b.String()}, {"one_type": "Other", "one_id": b.String()}} {
		err := resolveReportRefs(ctx, reg, resolver, ds, []map[string]any{row}, map[string]bool{"one": true})
		require.Error(t, err)
		require.NotContains(t, err.Error(), b.String())
	}
}
