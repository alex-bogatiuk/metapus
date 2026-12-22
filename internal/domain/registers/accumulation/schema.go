// Package accumulation declares accumulation registers (регистры
// накопления) from their movement type. A configuration describes a register
// once: a movement struct that embeds entity.MovementBase and tags its
// dimensions, resources and attributes, and a Definition with the register's key, name,
// table and kind. The platform derives the rest from that description:
// storage of the movements, the balances their triggers keep, posting,
// reposting and unposting, the document's movements view, balance and
// turnover queries, and a check that the tenant database holds the tables
// the description promises.
//
//	type Movement struct {
//		entity.MovementBase
//		WarehouseID id.ID          `db:"warehouse_id" json:"warehouseId" meta:"label:Склад,ref:warehouse" register:"dimension"`
//		ItemID      id.ID          `db:"item_id" json:"itemId" meta:"label:Номенклатура,ref:item" register:"dimension"`
//		OrderID     id.ID          `db:"order_id" json:"orderId" meta:"label:Заказ,ref:customer_order" register:"dimension,optional"`
//		Quantity    types.Quantity `db:"quantity" json:"quantity" meta:"label:Количество" register:"resource"`
//		Operation   Operation      `db:"operation" json:"operation" meta:"label:Операция" register:"attribute"`
//	}
//
//	var Register = accumulation.New[Movement](accumulation.Definition{
//		Key: "stock", Label: "Запасы", Table: "reg_stock", Kind: accumulation.Balances,
//	})
//
// Every dimension of a movement is filled: a movement without one is
// refused. A dimension that may be empty says so with register:"dimension,
// optional", like the order above, which the free stock has not. An
// attribute (реквизит) describes a movement without splitting the balances:
// it is stored with the movement alone, may always be empty and is seen in
// the document's movements and in reports over the movements.
package accumulation

import (
	"cmp"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// Kind is what a register keeps.
type Kind string

const (
	// Balances registers (остатки) keep a balance per combination of
	// dimensions: a receipt adds the resources, an expense takes them away.
	// Triggers on the movements table keep the balances table in step.
	Balances Kind = "balances"
	// Turnovers registers (обороты) only sum their movements over a period;
	// they have no balances table and every movement is a receipt.
	Turnovers Kind = "turnovers"
)

// Definition names a register.
type Definition struct {
	// Key identifies the register: its movements' field policy entity and
	// its place in a posting's movement set. Snake case, unique.
	Key string
	// Label is the register's name for people ("Запасы").
	Label string
	// Table is the prefix of the register's tables: movements are stored in
	// Table+"_movements" and, for Balances, balances in Table+"_balances".
	// It starts with "reg_".
	Table string
	// Kind is Balances or Turnovers.
	Kind Kind
	// NonNegative forbids a posting or unposting that takes a resource of a
	// Balances register below zero (контроль отрицательных остатков). The
	// platform locks the combinations the document moves, in one order for
	// every posting, and checks them once all registers are written. A
	// combination the document leaves below zero without lowering it, such
	// as a receipt into a balance that is already negative, passes.
	NonNegative bool
	// MonthlyTotals enables optional cumulative checkpoints of historical
	// balances. The owner migration supplies the tables and invalidation
	// triggers; the platform worker builds them. Only balance registers
	// support checkpoints.
	MonthlyTotals bool
	// RLSDimensions limits who reads the register's rows (RLS): each security
	// dimension of a profile (for example "organization") names the column of
	// a reference dimension that holds it. Reports and the document's
	// movements show only the rows the reader's profile allows. A register
	// without it is limited by its read permission alone.
	RLSDimensions map[string]string
}

// FieldType is how a dimension, resource or attribute is stored and shown.
type FieldType string

const (
	// FieldRef is a reference to a catalog or document (id.ID, uuid).
	FieldRef      FieldType = "ref"
	FieldTypedRef FieldType = "typed_ref"
	// FieldText is a string dimension or attribute (text). One of a type
	// registered with metadata.RegisterEnum is shown by its label.
	FieldText FieldType = "text"
	// FieldDate is a calendar day (types.Date, date).
	FieldDate FieldType = "date"
	// FieldQuantity is a types.Quantity resource (bigint, 4 decimal places).
	FieldQuantity FieldType = "quantity"
	// FieldAmount is a types.MinorUnits resource (bigint in minor units of
	// the currency its Currency dimension names).
	FieldAmount FieldType = "amount"
)

// SQLType is the PostgreSQL type of the field's column.
func (t FieldType) SQLType() string {
	switch t {
	case FieldRef:
		return "uuid"
	case FieldText:
		return "text"
	case FieldDate:
		return "date"
	default:
		return "bigint"
	}
}

// Field is a dimension, resource or attribute of a register.
type Field struct {
	Option string // functional option of a dimension
	// Optional marks a dimension that may be empty: one of a functional
	// option, or declared so
	// (register:"dimension,optional"); an attribute always may.
	Optional bool
	// Column is the field's column, from its db tag.
	Column string
	// JSON is the field name in metadata and CEL.
	JSON string
	// Label is the field's name for people, from meta:"label:…".
	Label string
	// Type is how the field is stored and shown.
	Type FieldType
	// Ref is the entity a FieldRef field refers to, from meta:"ref:…".
	Ref             string
	AllowedRefTypes []string
	refKeys         []string
	typeLabels      map[string]string
	// Currency is, for a FieldAmount resource, the column of the dimension
	// that holds the amount's currency (register:"resource,currency=…").
	Currency string
	index    []int
	goType   reflect.Type
}

// EnumValues are the values of a text field of an enumeration type with
// their labels; nil for any other field.
func (f Field) EnumValues() []metadata.EnumValue { return metadata.EnumValuesOf(f.goType) }

// Header columns are the movements' columns every register has, in the
// order they are stored, from entity.MovementBase.
var headerColumns = []string{"line_id", "recorder_id", "recorder_type", "recorder_version", "period", "record_type", "created_at"}

// Schema is a register's definition with the dimensions, resources and
// attributes of its movement type.
type Schema struct {
	Definition
	declaration registers.Declaration
	Dimensions  []Field
	Resources   []Field
	// Attributes are stored with the movements only, never in the balances.
	Attributes []Field
	movement   reflect.Type
	lockRank   map[string]int
	refTables  map[string]string
	refNames   map[string]string
}

// MovementsTable is the table of the register's movements.
func (s *Schema) MovementsTable() string { return s.Table + "_movements" }

// BalancesTable is the table of the register's balances; a Turnovers
// register has none.
func (s *Schema) BalancesTable() string {
	if s.Kind != Balances {
		return ""
	}
	return s.Table + "_balances"
}

// MonthlyTotalsTable stores non-zero cumulative balances at UTC month boundaries.
func (s *Schema) MonthlyTotalsTable() string {
	if !s.MonthlyTotals {
		return ""
	}
	return s.Table + "_month_totals"
}

// MonthlyBoundariesTable identifies completely published checkpoints, even
// when their balances are empty.
func (s *Schema) MonthlyBoundariesTable() string {
	if !s.MonthlyTotals {
		return ""
	}
	return s.Table + "_months"
}

// MonthlyDirtyTable records the earliest affected boundary of each committed
// movement statement.
func (s *Schema) MonthlyDirtyTable() string {
	if !s.MonthlyTotals {
		return ""
	}
	return s.Table + "_month_dirty"
}

// HeaderColumns are the movements' columns every register has.
func HeaderColumns() []string { return slices.Clone(headerColumns) }

// MovementColumns are the columns of the movements table in the order Values
// returns them: the header, the dimensions, the resources, the attributes.
func (s *Schema) MovementColumns() []string {
	columns := slices.Clone(headerColumns)
	columns = append(columns, s.FieldColumns()...)
	return append(columns, columnsOf(s.Attributes)...)
}

// FieldColumns are the dimensions' columns followed by the resources': the
// columns of a balance.
func (s *Schema) FieldColumns() []string {
	return append(s.DimensionColumns(), s.ResourceColumns()...)
}

// DimensionColumns are the dimensions' columns.
func (s *Schema) DimensionColumns() []string { return columnsOf(s.Dimensions) }

// ResourceColumns are the resources' columns.
func (s *Schema) ResourceColumns() []string { return columnsOf(s.Resources) }

func columnsOf(fields []Field) []string {
	columns := make([]string, 0, len(fields))
	for _, f := range fields {
		for _, c := range f.PhysicalColumns() {
			columns = append(columns, c.Column)
		}
	}
	return columns
}

// IsDimension reports whether column is a dimension of the register.
func (s *Schema) IsDimension(column string) bool {
	return slices.ContainsFunc(s.Dimensions, func(f Field) bool { return f.Column == column || f.Type == FieldTypedRef && column == f.Column+"_type" })
}

// Values flattens movement, a pointer to the register's movement type, into
// the values of MovementColumns.
func (s *Schema) Values(movement Movement) []any {
	v := reflect.ValueOf(movement).Elem()
	h := movement.Header()
	values := []any{h.LineID, h.RecorderID, h.RecorderType, h.RecorderVersion, h.Period, h.RecordType, h.CreatedAt}
	values = append(values, ExpandDimensions(s.dimensionValues(v))...)
	for _, f := range s.Resources {
		values = append(values, v.FieldByIndex(f.index).Interface())
	}
	for _, f := range s.Attributes {
		values = registers.AppendStored(values, v.FieldByIndex(f.index).Interface())
	}
	return values
}

// check refuses a movement with an empty dimension that is not optional, or
// with a composite reference its field does not admit.
func (s *Schema) check(v reflect.Value) error {
	if err := s.declaration.ValidateUnit(v); err != nil {
		return err
	}
	for _, f := range s.Dimensions {
		value := v.FieldByIndex(f.index).Interface()
		if registers.Empty(value) {
			if f.Optional {
				continue
			}
			return registers.Unfilled(s.Label, f.Label, f.Column)
		}
		if err := s.checkTypedRef(f, value); err != nil {
			return err
		}
	}
	for _, f := range s.Attributes {
		if err := s.checkTypedRef(f, v.FieldByIndex(f.index).Interface()); err != nil {
			return err
		}
	}
	return nil
}

// checkTypedRef refuses a composite reference the field f does not admit;
// an empty one passes.
func (s *Schema) checkTypedRef(f Field, value any) error {
	ref, ok := value.(entity.TypedRef)
	if !ok || ref.IsZero() {
		return nil
	}
	if ref.Validate() != nil || !slices.Contains(f.AllowedRefTypes, ref.Type) {
		return apperror.NewValidation(fmt.Sprintf("%s.%s: недопустимая ссылка", s.Key, f.Column))
	}
	return nil
}

// dimensionValues are movement's dimensions in schema order.
func (s *Schema) dimensionValues(v reflect.Value) []any {
	values := make([]any, len(s.Dimensions))
	for i, f := range s.Dimensions {
		values[i] = v.FieldByIndex(f.index).Interface()
	}
	return values
}

// resourceValues are movement's resources in schema order, in their stored
// units.
func (s *Schema) resourceValues(v reflect.Value) []int64 {
	values := make([]int64, len(s.Resources))
	for i, f := range s.Resources {
		values[i] = v.FieldByIndex(f.index).Int()
	}
	return values
}

// Movement is a pointer to a register's movement: its type embeds
// entity.MovementBase.
type Movement interface {
	Header() *entity.MovementBase
}

var (
	keyPattern     = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	tablePattern   = regexp.MustCompile(`^reg_[a-z0-9_]+$`)
	columnPattern  = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	idType         = reflect.TypeFor[id.ID]()
	quantityType   = reflect.TypeFor[types.Quantity]()
	minorUnitsType = reflect.TypeFor[types.MinorUnits]()
	dateType       = reflect.TypeFor[types.Date]()
	typedRefType   = reflect.TypeFor[entity.TypedRef]()
	baseType       = reflect.TypeFor[entity.MovementBase]()
)

// NewSchema describes the register def whose movements have type movement.
// It reports every mistake of the description at once.
func NewSchema(def Definition, movement reflect.Type) (*Schema, error) {
	var problems []string
	add := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }

	if !keyPattern.MatchString(def.Key) {
		add("key %q is not snake case", def.Key)
	}
	if strings.TrimSpace(def.Label) == "" {
		add("the label is empty")
	}
	if !tablePattern.MatchString(def.Table) {
		add("table %q does not start with reg_ or is not snake case", def.Table)
	}
	if def.Kind != Balances && def.Kind != Turnovers {
		add("kind %q is neither %q nor %q", def.Kind, Balances, Turnovers)
	}
	if def.NonNegative && def.Kind != Balances {
		add("a %s register has no balances to keep non-negative", def.Kind)
	}
	if def.MonthlyTotals && def.Kind != Balances {
		add("a %s register has no historical balances to checkpoint", def.Kind)
	}

	schema := &Schema{Definition: def, movement: movement}
	if movement.Kind() != reflect.Struct {
		add("movement type %s is not a struct", movement)
		return nil, describe(def, problems)
	}
	embedsBase := false
	seen := map[string]bool{"recorder": true}
	names := map[string]bool{"recorder": true}
	for field := range baseType.Fields() {
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		names[name] = true
	}
	for _, c := range headerColumns {
		seen[c] = true
	}
	for i := range movement.NumField() {
		field := movement.Field(i)
		if field.Anonymous && field.Type == baseType {
			embedsBase = true
			continue
		}
		field, role, options := schema.declaration.Field(field, "dimension", add)
		column := strings.Split(field.Tag.Get("db"), ",")[0]
		if role == "" {
			if field.IsExported() && column != "" && column != "-" {
				add("field %s has a column but no register tag: dimension, resource or attribute", field.Name)
			}
			continue
		}
		if !field.IsExported() {
			add("field %s is not exported", field.Name)
			continue
		}
		tag, present := field.Tag.Lookup("json")
		name, _, _ := strings.Cut(tag, ",")
		switch {
		case !present:
			add("field %s has no json tag", field.Name)
		case name == "-":
			add("field %s is excluded from JSON", field.Name)
		case name == "":
			add("field %s has an empty JSON name", field.Name)
		case names[name]:
			add("JSON name %q of field %s is taken", name, field.Name)
		default:
			names[name] = true
		}
		if !columnPattern.MatchString(column) {
			add("field %s has no db column", field.Name)
			continue
		}
		if seen[column] {
			add("column %s of field %s is taken", column, field.Name)
			continue
		}
		seen[column] = true
		f := Field{Option: registers.Meta(field, "option"), Column: column, JSON: name, Label: registers.Meta(field, "label"), Ref: registers.Meta(field, "ref"), index: field.Index, goType: field.Type}
		// A dimension of a disabled functional option has nothing to fill it.
		f.Optional = f.Optional || f.Option != ""
		if f.Option != "" && role != "dimension" {
			add("field %s: only dimensions accept a functional option", field.Name)
		}
		if f.Label == "" {
			f.Label = field.Name
		}
		switch role {
		case "dimension", "attribute":
			switch {
			case field.Type == typedRefType:
				f.Type = FieldTypedRef
				f.refKeys = strings.Split(registers.Meta(field, "refs"), "|")
				f.AllowedRefTypes = slices.Clone(f.refKeys)
				if f.AllowedRefTypes[0] == "" {
					add("%s %s needs refs", role, field.Name)
				}
				for _, physical := range []string{column + "_type", column + "_id"} {
					if seen[physical] || len(physical) > 63 {
						add("field %s: invalid or duplicate column %s", field.Name, physical)
					}
					seen[physical] = true
				}
			case field.Type == idType:
				f.Type = FieldRef
				if f.Ref == "" {
					add("%s %s refers to nothing: add meta:\"ref:<entity key>\"", role, field.Name)
				}
			case field.Type == dateType:
				f.Type = FieldDate
			case field.Type.Kind() == reflect.String:
				f.Type = FieldText
			default:
				add("%s %s has type %s; it is an id.ID, entity.TypedRef, types.Date or a string", role, field.Name, field.Type)
			}
			if role == "attribute" {
				f.Optional = true
				if len(options) > 0 {
					add("attribute %s takes no options: it may always be empty", field.Name)
				}
				schema.Attributes = append(schema.Attributes, f)
				break
			}
			for name, value := range options {
				if name != "optional" || value != "" {
					add("dimension %s: option %s is not known", field.Name, name)
					continue
				}
				f.Optional = true
			}
			schema.Dimensions = append(schema.Dimensions, f)
		case "resource":
			switch field.Type {
			case quantityType:
				f.Type = FieldQuantity
			case minorUnitsType:
				f.Type = FieldAmount
			default:
				add("resource %s has type %s; a resource is a types.Quantity or types.MinorUnits", field.Name, field.Type)
			}
			for name, value := range options {
				if name != "currency" || f.Type != FieldAmount {
					add("resource %s: option %s is not known", field.Name, name)
					continue
				}
				f.Currency = value
			}
			schema.Resources = append(schema.Resources, f)
		default:
			add("field %s has register tag %q; it is dimension, resource or attribute", field.Name, role)
		}
	}
	schema.declaration.Check(add)
	if !embedsBase {
		add("movement type %s does not embed entity.MovementBase", movement)
	}
	if len(schema.Dimensions) == 0 {
		add("the register has no dimension")
	}
	if len(schema.Resources) == 0 {
		add("the register has no resource")
	}
	for _, r := range schema.Resources {
		if r.Type != FieldAmount {
			continue
		}
		if r.Currency == "" {
			add("amount resource %s names no currency dimension: add register:\"resource,currency=<column>\"", r.Column)
		} else if i := slices.IndexFunc(schema.Dimensions, func(f Field) bool { return f.Column == r.Currency }); i < 0 {
			add("currency %s of resource %s is not a dimension", r.Currency, r.Column)
		} else if d := schema.Dimensions[i]; d.Optional && d.Option == "" { // the registry refuses the option itself
			add("currency %s of resource %s cannot be optional", r.Currency, r.Column)
		}
	}
	schema.RLSDimensions = maps.Clone(def.RLSDimensions)
	for dimension, column := range def.RLSDimensions {
		if strings.TrimSpace(dimension) == "" {
			add("an RLS dimension has no name")
		}
		if !slices.ContainsFunc(schema.Dimensions, func(f Field) bool { return f.Column == column && f.Type == FieldRef }) {
			add("RLS dimension %q names %q, which is not a reference dimension", dimension, column)
		}
	}
	if len(problems) > 0 {
		return nil, describe(def, problems)
	}
	return schema, nil
}

// MovementZero is a pointer to a zero movement of the register's type: the
// model the platform's read policies inspect.
func (s *Schema) MovementZero() any { return reflect.New(s.movement).Interface() }

// AccountingColumn names the shared accounting currency reference, if present.
func (s *Schema) AccountingColumn() string { return s.declaration.AccountingColumn() }

func describe(def Definition, problems []string) error {
	return fmt.Errorf("accumulation register %q: %s", def.Key, strings.Join(problems, "; "))
}

// RefKeys are the entity keys a composite reference declares
// (meta:"refs:goods_issue|cash_receipt"), before they are resolved to names.
func (f Field) RefKeys() []string { return slices.Clone(f.refKeys) }

type PhysicalColumn struct{ Column, SQLType string }

func (f Field) PhysicalColumns() []PhysicalColumn {
	if f.Type == FieldTypedRef {
		return []PhysicalColumn{{f.Column + "_type", "text"}, {f.Column + "_id", "uuid"}}
	}
	return []PhysicalColumn{{f.Column, f.Type.SQLType()}}
}
func (s *Schema) PhysicalDimensions() []PhysicalColumn { return physicalColumns(s.Dimensions) }

// PhysicalAttributes are the attributes' columns of the movements table.
func (s *Schema) PhysicalAttributes() []PhysicalColumn { return physicalColumns(s.Attributes) }

func physicalColumns(fields []Field) []PhysicalColumn {
	cols := make([]PhysicalColumn, 0, len(fields))
	for _, f := range fields {
		cols = append(cols, f.PhysicalColumns()...)
	}
	return cols
}

// BindTypedRefs resolves the original keys even when a configuration is assembled more than once.
func (s *Schema) BindTypedRefs(resolve func(path string, keys []string) []string, labels map[string]string) {
	for i := range len(s.Dimensions) + len(s.Attributes) {
		var f *Field
		if i < len(s.Dimensions) {
			f = &s.Dimensions[i]
		} else {
			f = &s.Attributes[i-len(s.Dimensions)]
		}
		if f.Type != FieldTypedRef {
			continue
		}
		names := resolve(s.Key+"."+f.Column, slices.Clone(f.refKeys))
		if f.typeLabels != nil {
			if !slices.Equal(names, f.AllowedRefTypes) {
				panic(s.Key + "." + f.Column + ": inconsistent reference types")
			}
			continue
		}
		f.AllowedRefTypes = slices.Clone(names)
		f.typeLabels = make(map[string]string, len(names))
		for _, name := range names {
			f.typeLabels[name] = labels[name]
		}
	}
}

// HasTypedRefs reports whether a dimension or attribute is a composite
// reference: its targets are locked and checked by the posting.
func (s *Schema) HasTypedRefs() bool { return len(s.typedRefs()) > 0 }

// HasTypedRefDimensions reports whether a balance names a composite
// reference: a zero balance is then removed, so that it holds no object.
func (s *Schema) HasTypedRefDimensions() bool {
	return slices.ContainsFunc(s.Dimensions, func(f Field) bool { return f.Type == FieldTypedRef })
}

func (s *Schema) typedRefs() []Field {
	var fields []Field
	for _, f := range slices.Concat(s.Dimensions, s.Attributes) {
		if f.Type == FieldTypedRef {
			fields = append(fields, f)
		}
	}
	return fields
}

// SetLockOrder records the platform's global table lock order (targets before
// sources) and entity-to-table mapping for polymorphic reference locking.
func (s *Schema) SetLockOrder(tables []string, entityTables map[string]string) {
	rank := make(map[string]int, len(tables))
	for i, table := range tables {
		if _, ok := rank[table]; !ok {
			rank[table] = i
		}
	}
	s.lockRank = rank
	s.refTables = maps.Clone(entityTables)
}

// SetRefNames records the entity key/alias to entity name mapping used when
// validating recorder references against regular meta:"ref:<key>" fields.
func (s *Schema) SetRefNames(names map[string]string) {
	s.refNames = maps.Clone(names)
}

// OrderedTables returns the target tables sorted in global reference lock order.
func (s *Schema) OrderedTables(targets map[string]map[id.ID]string) []string {
	tables := slices.Collect(maps.Keys(targets))
	slices.SortFunc(tables, func(a, b string) int {
		ra, oka := s.lockRank[a]
		rb, okb := s.lockRank[b]
		switch {
		case oka && okb:
			return cmp.Compare(ra, rb)
		case oka:
			return -1
		case okb:
			return 1
		default:
			return strings.Compare(a, b)
		}
	})
	return tables
}

// ExpandDimensions are the stored values of a combination's dimensions, in
// the order of PhysicalDimensions.
func ExpandDimensions(values []any) []any {
	out := make([]any, 0, len(values))
	for _, v := range values {
		out = registers.AppendStored(out, v)
	}
	return out
}
