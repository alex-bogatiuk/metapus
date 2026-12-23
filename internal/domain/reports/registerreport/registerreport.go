// Package registerreport declares report datasets over accumulation
// registers. A configuration names the register and its virtual table; the
// package derives the dataset's fields, field policies and period
// parameters from the register's description, so the platform builds the
// SQL and its access checks in one place (readpolicy).
//
//	var StockBalances = registerreport.Dataset("trade-stock-balances",
//		"Остатки и обороты запасов", stock.Register, schema.ViewBalancesAndTurnovers)
package registerreport

import (
	"fmt"
	"slices"

	"github.com/alex-bogatiuk/metapus/internal/domain/registers"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
	reportcontract "github.com/alex-bogatiuk/metapus/internal/domain/reports/contract"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
)

// Register is what the package needs of a register: its description.
type Register interface {
	Schema() *accumulation.Schema
}

// Dataset declares the report key named name over the view of reg: its
// permission is report:<key>:read, its only source the view, its fields and
// parameters those of Fields and Filters. A sum of the report opens the
// movements it is made of, under the same permission; set Movements to nil to
// forbid that. A configuration may hide, rename or drop fields of the result
// before it registers it.
func Dataset(key, name string, reg Register, view schema.RegisterView) *schema.Dataset {
	s := reg.Schema()
	ds := &schema.Dataset{
		Key:        key,
		Name:       name,
		Permission: "report:" + key + ":read",
		Sources:    []schema.Source{Source(reg, view)},
		Fields:     Fields(s, view),
		Filters:    Filters(s, view),
	}
	if view == schema.ViewMovements {
		ds.DefaultSort = &schema.SortDef{Column: schema.ColumnPeriod, Direction: "desc"}
	} else {
		ds.Movements = Dataset(key, name, reg, schema.ViewMovements)
	}
	return ds
}

// Source is the dataset's base source: the view of reg.
func Source(reg Register, view schema.RegisterView) schema.Source {
	return schema.Source{Key: "base", Entity: reg.Schema().Key, Alias: "base", View: view}
}

// Fields are the dataset fields of the view of s; the register's attributes
// are among those of ViewMovements only. Each field's policy names
// the register fields it discloses: a resource's receipt and expense also
// disclose the kind of movement, an amount its currency. The recorder lists
// no targets: the platform binds it to every document when it registers the
// dataset. It panics when the register has no such view.
func Fields(s *accumulation.Schema, view schema.RegisterView) []schema.Field {
	balances := s.Kind == accumulation.Balances
	if !schema.ViewAllowed(view, balances) {
		panic(fmt.Sprintf("register %s has no view %q", s.Key, view))
	}
	access := func(fields ...string) []schema.FieldAccess {
		return []schema.FieldAccess{{Entity: s.Key, Fields: fields}}
	}
	var fields []schema.Field
	for _, column := range schema.ViewHeaderColumns(view, balances) {
		switch column {
		case schema.ColumnPeriod:
			fields = append(fields, schema.Field{Name: column, Label: "Период", Kind: schema.FieldDimension, Type: schema.TypeDatetime, Sortable: true, Access: access(column)})
		case schema.ColumnRecorder:
			fields = append(fields, schema.Field{Name: column, Label: "Регистратор", Kind: schema.FieldDimension, Type: schema.TypeTypedRef, Access: access(column)})
		case schema.ColumnRecordType:
			fields = append(fields, schema.Field{Name: column, Label: "Вид движения", Kind: schema.FieldDimension, Type: schema.TypeEnum, Access: access(column), EnumValues: []schema.EnumValue{
				{Value: "receipt", Label: "Приход"}, {Value: "expense", Label: "Расход"},
			}})
		}
	}
	units := map[string]bool{}
	described := s.Dimensions
	if view == schema.ViewMovements {
		described = slices.Concat(s.Dimensions, s.Attributes)
	}
	for _, d := range described {
		field := schema.Field{Name: d.Column, Label: d.Label, Kind: schema.FieldDimension, Access: access(d.Column)}
		switch d.Type {
		case registers.FieldRef:
			field.Type, field.RefEntity = schema.TypeRef, d.Ref
		case registers.FieldTypedRef:
			field.Type, field.RefEntities = schema.TypeTypedRef, d.RefKeys()
		case registers.FieldDate:
			field.Type, field.Sortable = schema.TypeDate, true
		default:
			field.Type, field.Sortable = schema.TypeString, true
			for _, v := range d.EnumValues() {
				// Sorted by its code, a label would look unsorted.
				field.Type, field.Sortable = schema.TypeEnum, false
				field.EnumValues = append(field.EnumValues, schema.EnumValue{Value: v.Value, Label: v.Label})
			}
		}
		fields = append(fields, field)
	}
	for _, r := range s.Resources {
		for _, column := range schema.ViewResourceColumns(view, balances, r.Column) {
			disclosed := []string{r.Column}
			if schema.PartNeedsRecordType(view, balances, column.Part) {
				disclosed = append(disclosed, schema.ColumnRecordType)
			}
			field := schema.Field{Name: column.Name, Label: resourceLabel(r.Label, column.Part), Kind: schema.FieldMeasure, Agg: schema.AggSum, Sortable: true}
			if view == schema.ViewMovements && balances && column.Part == schema.PartValue {
				// A movement's amount has no sign: summing receipts with
				// expenses means nothing. Its receipt and expense sum.
				field.Kind, field.Agg = schema.FieldAttribute, ""
			}
			if r.Type == registers.FieldAmount {
				disclosed = append(disclosed, r.Currency)
				code, decimals := schema.CurrencyUnitColumns(r.Currency)
				field.Type = schema.TypeMoney
				field.Money = &reportcontract.MoneySources{CurrencyID: r.Currency, CurrencyCode: code, DecimalPlaces: decimals}
				units[r.Currency] = true
			} else {
				field.Type = schema.TypeQuantity
			}
			field.Access = access(disclosed...)
			if r.Type == registers.FieldAmount {
				// An amount means nothing without its currency: any use of it
				// reads the currency's units under the currency's own rights.
				field.Access = append(field.Access, schema.FieldAccess{Entity: currencyRef(s, r.Currency), Fields: []string{"iso_code", "decimal_places"}})
			}
			fields = append(fields, field)
		}
	}
	for _, d := range s.Dimensions {
		if !units[d.Column] {
			continue
		}
		code, decimals := schema.CurrencyUnitColumns(d.Column)
		unit := []schema.FieldAccess{{Entity: s.Key, Fields: []string{d.Column}}, {Entity: d.Ref, Fields: []string{"iso_code", "decimal_places"}}}
		fields = append(fields,
			schema.Field{Name: code, Label: d.Label + " (код)", Kind: schema.FieldAttribute, Type: schema.TypeString, Hidden: true, Access: unit},
			schema.Field{Name: decimals, Label: d.Label + " (точность)", Kind: schema.FieldAttribute, Type: schema.TypeInteger, Hidden: true, Access: unit},
		)
	}
	return fields
}

// currencyRef is the entity the currency dimension column refers to.
func currencyRef(s *accumulation.Schema, column string) string {
	for _, d := range s.Dimensions {
		if d.Column == column {
			return d.Ref
		}
	}
	return ""
}

// Filters are the view's period parameters: from_date and to_date, or
// as_of_date for balances.
func Filters(s *accumulation.Schema, view schema.RegisterView) []schema.FilterDef {
	access := []schema.FieldAccess{{Entity: s.Key, Fields: []string{schema.ColumnPeriod}}}
	labels := map[string]string{schema.ParamFromDate: "Начало периода", schema.ParamToDate: "Конец периода", schema.ParamAsOfDate: "На дату"}
	var filters []schema.FilterDef
	for _, key := range schema.PeriodParameters(view) {
		filters = append(filters, schema.FilterDef{Key: key, Label: labels[key], Type: schema.FilterDate, Access: access})
	}
	return filters
}

func resourceLabel(label string, part schema.ResourcePart) string {
	switch part {
	case schema.PartOpening:
		return label + ": начальный остаток"
	case schema.PartReceipt:
		return label + ": приход"
	case schema.PartExpense:
		return label + ": расход"
	case schema.PartClosing:
		return label + ": конечный остаток"
	case schema.PartTurnover:
		return label + ": оборот"
	}
	return label
}
