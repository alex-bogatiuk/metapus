package compiler

import (
	"fmt"
	"slices"

	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// validateRegisterSources checks a dataset over an accumulation register at
// registration: the register and its view exist, the dataset's only source
// is the view, every field is a column of the view whose policy names the
// register (or the currency of its unit), and its parameters are the
// view's period. A register is never a table source or a joined relation.
// Only executors combine authorized sources.
func validateRegisterSources(reg *metadata.Registry, ds *schema.Dataset) {
	if reg == nil {
		return
	}
	fail := func(format string, args ...any) { panic(ds.Key + ": " + fmt.Sprintf(format, args...)) }
	combined := ds.ExecutorKey != "" && len(ds.Sources) > 1 && slices.ContainsFunc(ds.Sources, func(s schema.Source) bool { return s.View != "" })
	var view *schema.Source
	var meta *metadata.RegisterMeta
	for i, source := range ds.Sources {
		def, known := reg.Get(source.Entity)
		isRegister := known && def.Register != nil
		if physical, ok := registerTable(reg, source.Entity); ok {
			fail("register %s is read through its key %s", source.Entity, physical)
		}
		for _, relation := range source.Relations {
			if related, ok := reg.Get(relation.Entity); ok && related.Keyless {
				fail("register %s cannot be joined", relation.Entity)
			}
			if _, ok := registerTable(reg, relation.Entity); ok {
				fail("register %s cannot be joined", relation.Entity)
			}
		}
		switch {
		case source.View == "" && known && def.Keyless:
			fail("register source %s has no view", source.Entity)
		case source.View == "":
			continue
		case !isRegister:
			fail("source %s is no accumulation register", source.Entity)
		case !schema.ViewAllowed(source.View, def.Register.Balances):
			fail("register %s has no view %q", source.Entity, source.View)
		case combined:
			continue
		case source.Key != "base" || source.Alias != "base" || len(ds.Sources) != 1 || len(source.Relations) > 0:
			fail("a register view is the dataset's only source, base")
		case ds.ExecutorKey != "":
			fail("a register view has no executor")
		}
		view, meta = &ds.Sources[i], def.Register
	}
	for _, field := range ds.Fields {
		if field.Type == schema.TypeRef {
			if target, ok := reg.Get(field.RefEntity); ok && target.Keyless {
				fail("field %s refers to register %s", field.Name, field.RefEntity)
			}
		}
	}
	if combined {
		if slices.ContainsFunc(ds.Sources, func(s schema.Source) bool { return s.View == "" }) {
			validateDocumentRegisters(reg, ds, fail)
			return
		}
		validateCombinedRegisters(reg, ds, fail)
		return
	}
	if view == nil {
		return
	}
	// required is what reading each column of the view discloses: the
	// register's fields it is computed from and, for an amount or a unit,
	// its currency's units. A declared policy names at least that.
	required := map[string][]schema.FieldAccess{}
	entities := map[string]bool{view.Entity: true}
	own := func(fields ...string) schema.FieldAccess {
		return schema.FieldAccess{Entity: view.Entity, Fields: fields}
	}
	for _, column := range schema.ViewHeaderColumns(view.View, meta.Balances) {
		required[column] = []schema.FieldAccess{own(column)}
	}
	for _, d := range meta.Dimensions {
		required[d.Column] = []schema.FieldAccess{own(d.Column)}
	}
	if view.View == schema.ViewMovements {
		for _, a := range meta.Attributes {
			required[a.Column] = []schema.FieldAccess{own(a.Column)}
		}
	}
	money := map[string]metadata.RegisterField{}
	for _, r := range meta.Resources {
		var units schema.FieldAccess
		if r.Type == metadata.RegisterAmount {
			currency, _ := meta.Dimension(r.Currency)
			target, ok := reg.Get(currency.Ref)
			if currency.Type != metadata.RegisterRef || !ok || target.Type != metadata.TypeCatalog || !hasColumns(target, "iso_code", "decimal_places") {
				fail("amount %s needs a currency catalog with iso_code and decimal_places", r.Column)
			}
			units = schema.FieldAccess{Entity: currency.Ref, Fields: []string{"iso_code", "decimal_places"}}
			code, decimals := schema.CurrencyUnitColumns(r.Currency)
			required[code] = []schema.FieldAccess{own(r.Currency), units}
			required[decimals] = required[code]
			entities[currency.Ref] = true
		}
		for _, c := range schema.ViewResourceColumns(view.View, meta.Balances, r.Column) {
			disclosed := own(r.Column)
			if schema.PartNeedsRecordType(view.View, meta.Balances, c.Part) {
				disclosed.Fields = append(disclosed.Fields, schema.ColumnRecordType)
			}
			required[c.Name] = []schema.FieldAccess{disclosed}
			if r.Type == metadata.RegisterAmount {
				required[c.Name] = append(required[c.Name], own(r.Currency), units)
				money[c.Name] = r
			}
		}
	}
	for _, field := range ds.Fields {
		need, ok := required[field.Name]
		if !ok {
			fail("field %s is no column of view %s", field.Name, view.View)
		}
		for _, access := range field.Access {
			if !entities[access.Entity] {
				fail("field %s names entity %s outside the register view", field.Name, access.Entity)
			}
		}
		if missing, ok := uncovered(field.Access, need); ok {
			fail("field %s must be read under %s.%s", field.Name, missing.Entity, missing.Fields[0])
		}
		if r, isMoney := money[field.Name]; isMoney {
			code, decimals := schema.CurrencyUnitColumns(r.Currency)
			if field.Type != schema.TypeMoney || field.Money == nil || field.Money.CurrencyID != r.Currency || field.Money.CurrencyCode != code || field.Money.DecimalPlaces != decimals {
				fail("amount %s is read in its currency %s", field.Name, r.Currency)
			}
		}
	}
	params := schema.PeriodParameters(view.View)
	for _, param := range ds.Filters {
		if !slices.Contains(params, param.Key) || param.Type != schema.FilterDate {
			fail("parameter %s is not a period of view %s", param.Key, view.View)
		}
		if missing, ok := uncovered(param.Access, []schema.FieldAccess{own(schema.ColumnPeriod)}); ok {
			fail("parameter %s must be read under %s.%s", param.Key, missing.Entity, missing.Fields[0])
		}
	}
}

// Documents may supplement their rows with the views of registers. Since the
// executor can derive any field from those (even by subtraction), require the
// whole input before the query, for every selection.
func validateDocumentRegisters(reg *metadata.Registry, ds *schema.Dataset, fail func(string, ...any)) {
	if ds.Movements != nil {
		fail("documents with registers have no movements")
	}
	seen := map[string]bool{}
	var need []schema.FieldAccess
	for _, source := range ds.Sources {
		def, ok := reg.Get(source.Entity)
		if seen[source.Entity] {
			fail("source %s is read twice", source.Entity)
		}
		seen[source.Entity] = true
		if source.View == "" {
			if !ok || def.Type != metadata.TypeDocument {
				fail("source %s is no document", source.Entity)
			}
			continue
		}
		if source.Key != source.Entity || source.Alias != source.Entity || len(source.Relations) != 0 {
			fail("source %s is not a view of a register under its key", source.Key)
		}
		fields := schema.ViewHeaderColumns(source.View, def.Register.Balances)
		for _, d := range def.Register.Dimensions {
			fields = append(fields, d.Column)
		}
		if source.View == schema.ViewMovements {
			for _, a := range def.Register.Attributes {
				fields = append(fields, a.Column)
			}
		}
		for _, r := range def.Register.Resources {
			fields = append(fields, r.Column)
			for _, c := range schema.ViewResourceColumns(source.View, def.Register.Balances, r.Column) {
				if schema.PartNeedsRecordType(source.View, def.Register.Balances, c.Part) {
					fields = append(fields, schema.ColumnRecordType) // receipts apart from expenses
				}
			}
			if r.Type == metadata.RegisterAmount {
				currency, _ := def.Register.Dimension(r.Currency)
				need = append(need, schema.FieldAccess{Entity: currency.Ref, Fields: []string{"iso_code", "decimal_places"}})
			}
		}
		need = append(need, schema.FieldAccess{Entity: source.Entity, Fields: fields})
	}
	if missing, ok := uncovered(ds.ImplicitAccess, need); ok {
		fail("documents with registers require implicit read access to %s.%s", missing.Entity, missing.Fields[0])
	}
}

// validateCombinedRegisters checks a dataset whose executor puts the current
// balances of several registers side by side. The platform cannot tell what
// the executor computes a sum from, so the policy of a sum names its registers
// and is as strict as the rows are: the dimensions of the report and the
// quantity. A dimension is one of every register.
func validateCombinedRegisters(reg *metadata.Registry, ds *schema.Dataset, fail func(string, ...any)) {
	registers := map[string]*metadata.RegisterMeta{}
	for _, source := range ds.Sources {
		if source.View != schema.ViewBalances || source.Key != source.Entity || source.Alias != source.Entity || len(source.Relations) > 0 {
			fail("source %s is not the current balances of a register under its key", source.Key)
		}
		if registers[source.Entity] != nil {
			fail("register %s is combined twice", source.Entity)
		}
		def, _ := reg.Get(source.Entity)
		registers[source.Entity] = def.Register
	}
	if len(ds.Filters) > 0 || ds.Movements != nil {
		fail("current balances of several registers have no period and no movements")
	}
	var dimensions []string
	for _, field := range ds.Fields {
		if field.Kind == schema.FieldDimension {
			dimensions = append(dimensions, field.Name)
		}
	}
	for _, field := range ds.Fields {
		var need []schema.FieldAccess
		switch {
		case field.Kind == schema.FieldDimension:
			for key, register := range registers {
				if _, ok := register.Dimension(field.Name); !ok {
					fail("register %s has no dimension %s", key, field.Name)
				}
				need = append(need, schema.FieldAccess{Entity: key, Fields: []string{field.Name}})
			}
		case field.Kind != schema.FieldMeasure || field.Agg != schema.AggSum || field.Type != schema.TypeQuantity:
			fail("field %s is neither a dimension nor a sum of quantities", field.Name)
		case len(field.Access) == 0:
			fail("sum %s names no register", field.Name)
		}
		for _, access := range field.Access {
			register := registers[access.Entity]
			if register == nil {
				fail("field %s names entity %s outside the combined registers", field.Name, access.Entity)
			}
			if field.Kind == schema.FieldMeasure {
				if !slices.ContainsFunc(register.Resources, func(r metadata.RegisterField) bool {
					return r.Type == metadata.RegisterQuantity && slices.Contains(access.Fields, r.Column)
				}) {
					fail("sum %s names no quantity of register %s", field.Name, access.Entity)
				}
				need = append(need, schema.FieldAccess{Entity: access.Entity, Fields: dimensions})
			}
		}
		if missing, ok := uncovered(field.Access, need); ok {
			fail("field %s must be read under %s.%s", field.Name, missing.Entity, missing.Fields[0])
		}
	}
}

// uncovered is the first entity field of need that no policy of access
// names.
func uncovered(access, need []schema.FieldAccess) (schema.FieldAccess, bool) {
	for _, n := range need {
		for _, field := range n.Fields {
			covered := slices.ContainsFunc(access, func(a schema.FieldAccess) bool {
				return a.Entity == n.Entity && slices.Contains(a.Fields, field)
			})
			if !covered {
				return schema.FieldAccess{Entity: n.Entity, Fields: []string{field}}, true
			}
		}
	}
	return schema.FieldAccess{}, false
}

// registerRecorder is the documents the recorder of a register view may
// hold, when field is that recorder declared without targets.
func registerRecorder(reg *metadata.Registry, ds *schema.Dataset, field schema.Field) ([]string, bool) {
	if field.Name != schema.ColumnRecorder || len(field.RefEntities) > 0 || len(ds.Sources) != 1 || ds.Sources[0].View == "" {
		return nil, false
	}
	def, ok := reg.Get(ds.Sources[0].Entity)
	if !ok || def.Register == nil {
		return nil, false
	}
	for _, f := range def.Fields {
		if f.DBColumn == schema.ColumnRecorder {
			return slices.Clone(f.AllowedRefTypes), true
		}
	}
	return nil, false
}

// registerTable is the key of the register whose table name is name: a
// register is named by its key, never by a table.
func registerTable(reg *metadata.Registry, name string) (string, bool) {
	for _, def := range reg.List() {
		if !def.Keyless || def.Key == name {
			continue
		}
		if def.TableName == name || def.Register != nil && (def.Register.MovementsTable == name || def.Register.BalancesTable == name) {
			return def.Key, true
		}
	}
	return "", false
}

func hasColumns(def metadata.EntityDef, columns ...string) bool {
	for _, column := range columns {
		if !slices.ContainsFunc(def.Fields, func(f metadata.FieldDef) bool { return f.DBColumn == column }) {
			return false
		}
	}
	return true
}
