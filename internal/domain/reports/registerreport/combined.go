package registerreport

import (
	"fmt"
	"slices"

	"github.com/alex-bogatiuk/metapus/internal/domain/registers"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
)

// Sum is a quantity of a combined report: the balance of one register, or
// what the executor computes from the balances of several.
type Sum struct {
	Name, Label string
	// Registers are those the sum is computed from.
	Registers []Register
}

// Combined declares the report key named name over the current balances of
// several registers, which the executor named executor puts side by side by the
// dimensions they share. Its rows have the columns of dimensions and of sums;
// the platform folds them by the dimensions the report reads, as it does a
// view of one register.
//
// A dimension is read under its right in every register, a sum under the
// rights to the dimensions and the quantities of its registers. It panics when
// a register has no balances, no quantity or not one of the dimensions.
func Combined(key, name, executor string, dimensions []string, sums ...Sum) *schema.Dataset {
	fail := func(format string, args ...any) { panic(key + ": " + fmt.Sprintf(format, args...)) }
	ds := &schema.Dataset{Key: key, Name: name, Permission: "report:" + key + ":read", ExecutorKey: executor}
	var combined []*accumulation.Schema
	disclosed := map[string]schema.FieldAccess{}
	var measures []schema.Field
	for _, sum := range sums {
		measure := schema.Field{Name: sum.Name, Label: sum.Label, Kind: schema.FieldMeasure, Type: schema.TypeQuantity, Agg: schema.AggSum, Sortable: true}
		for _, reg := range sum.Registers {
			s := reg.Schema()
			if _, known := disclosed[s.Key]; !known {
				fields := slices.Clone(dimensions)
				for _, r := range s.Resources {
					if r.Type == registers.FieldQuantity {
						fields = append(fields, r.Column)
					}
				}
				if len(fields) == len(dimensions) {
					fail("register %s has no quantity", s.Key)
				}
				disclosed[s.Key] = schema.FieldAccess{Entity: s.Key, Fields: fields}
				combined = append(combined, s)
				ds.Sources = append(ds.Sources, schema.Source{Key: s.Key, Entity: s.Key, Alias: s.Key, View: schema.ViewBalances})
			}
			measure.Access = append(measure.Access, disclosed[s.Key])
		}
		measures = append(measures, measure)
	}
	for _, column := range dimensions {
		var dimension schema.Field
		for _, s := range combined {
			fields := Fields(s, schema.ViewBalances)
			i := slices.IndexFunc(fields, func(f schema.Field) bool { return f.Name == column && f.Kind == schema.FieldDimension })
			if i < 0 {
				fail("register %s has no dimension %s", s.Key, column)
			}
			access := append(dimension.Access, fields[i].Access...)
			if dimension.Name == "" {
				dimension = fields[i]
			}
			dimension.Access = access
		}
		ds.Fields = append(ds.Fields, dimension)
	}
	ds.Fields = append(ds.Fields, measures...)
	return ds
}
