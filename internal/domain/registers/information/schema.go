// Package information declares information registers (регистры сведений)
// from their record type, as package accumulation declares accumulation
// registers. A record struct embeds RecordBase and tags its dimensions and
// resources; a Definition names the register, its periodicity and how it is
// written. The platform derives storage, writes, queries (the slice of the
// latest records at a moment) and a check that the tenant database holds the
// table the description promises.
//
//	type Price struct {
//		information.RecordBase
//		ItemID     id.ID            `db:"item_id" meta:"label:Номенклатура,ref:item" register:"dimension"`
//		Price      types.MinorUnits `db:"price" meta:"label:Цена" register:"resource,currency=currency_id"`
//		CurrencyID id.ID            `db:"currency_id" meta:"label:Валюта,ref:currency" register:"resource"`
//		Article    string           `db:"article" meta:"label:Артикул" register:"resource,index"`
//	}
//
// The option index gives a reference or text field its own index, so queries
// can select records by it: a resource is a filter only when indexed.
//
//	var Prices = information.New[Price](information.Definition{
//		Key: "item_prices", Label: "Цены номенклатуры", Table: "reg_item_prices",
//		Periodicity: information.Day, Mode: information.Recorder,
//	})
package information

import (
	"context"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// Periodicity is how a register keeps its records in time.
type Periodicity string

const (
	// NonPeriodic registers keep one record per combination of dimensions.
	NonPeriodic Periodicity = "none"
	// Second registers keep a record per combination and moment, to the
	// second; the record valid at a moment is the latest one before it.
	Second Periodicity = "second"
	// Day registers keep a record per combination and day.
	Day Periodicity = "day"
)

// Mode is how a register is written.
type Mode string

const (
	// Independent registers are written by code: Set and Delete.
	Independent Mode = "independent"
	// Recorder registers are written by posting documents (подчинение
	// регистратору): a document that implements accumulation.Source adds
	// its records with Record, reposting replaces them, unposting removes
	// them.
	Recorder Mode = "recorder"
)

// Definition names a register.
type Definition struct {
	// Key identifies the register; snake case, unique.
	Key string
	// Label is the register's name for people ("Цены номенклатуры").
	Label string
	// Table is the register's table; it starts with "reg_".
	Table string
	// Periodicity is NonPeriodic, Second or Day.
	Periodicity Periodicity
	// Mode is Independent or Recorder.
	Mode Mode
	// Import enables background file loading for an independent register.
	Import bool
}

// RecordBase holds the fields a record has besides its dimensions and
// resources: its period, for a periodic register, and the document that
// wrote it, for a Recorder register.
type RecordBase struct {
	Period       time.Time `db:"period" json:"period"`
	RecorderID   id.ID     `db:"recorder_id" json:"recorderId"`
	RecorderType string    `db:"recorder_type" json:"recorderType"`
}

// Header returns the record's common fields.
func (b *RecordBase) Header() *RecordBase { return b }

// RecordedBy returns the record's recorder; the posting engine checks it
// against the document it posts.
func (b *RecordBase) RecordedBy() (id.ID, string) { return b.RecorderID, b.RecorderType }

// Record is a pointer to a register's record: its type embeds RecordBase.
type Record interface {
	Header() *RecordBase
}

// FieldType is how a dimension or resource is stored and shown.
type FieldType string

const (
	// FieldRef is a reference (id.ID, uuid).
	FieldRef      FieldType = "ref"
	FieldTypedRef FieldType = "typed_ref"
	// FieldText is a string (text).
	FieldText FieldType = "text"
	// FieldQuantity is a types.Quantity (bigint).
	FieldQuantity FieldType = "quantity"
	// FieldAmount is a types.MinorUnits in the currency another field names.
	FieldAmount FieldType = "amount"
	// FieldFlag is a bool (boolean).
	FieldFlag FieldType = "flag"
	// FieldDate is a calendar day (types.Date, date).
	FieldDate FieldType = "date"
)

// SQLType is the PostgreSQL type of the field's column.
func (t FieldType) SQLType() string {
	switch t {
	case FieldRef:
		return "uuid"
	case FieldText:
		return "text"
	case FieldFlag:
		return "boolean"
	case FieldDate:
		return "date"
	default:
		return "bigint"
	}
}

// Field is a dimension or resource of a register.
type Field struct {
	Option string // functional option of a dimension
	// Optional marks a dimension, or a composite reference among the
	// resources, that may be empty (register:"dimension,optional").
	Optional        bool
	Column          string
	Label           string
	Type            FieldType
	Ref             string
	Currency        string
	AllowedRefTypes []string
	refKeys         []string
	targets         map[string]string
	// Indexed fields have an index of their own (register:"...,index").
	Indexed bool
	index   []int
	goType  reflect.Type
}

// EnumValues are the values of a text field of an enumeration type with
// their labels; nil for any other field.
func (f Field) EnumValues() []metadata.EnumValue { return metadata.EnumValuesOf(f.goType) }

// Schema is a register's definition with the fields of its record type.
type Schema struct {
	Definition
	declaration registers.Declaration
	Dimensions  []Field
	Resources   []Field
	lockRank    map[string]int
	refNames    map[string]string
}

// Periodic reports whether the register keeps its records in time.
func (s *Schema) Periodic() bool { return s.Periodicity != NonPeriodic }

// HeaderColumns are the columns of RecordBase the register stores.
func (s *Schema) HeaderColumns() []string {
	var columns []string
	if s.Periodic() {
		columns = append(columns, "period")
	}
	if s.Mode == Recorder {
		columns = append(columns, "recorder_id", "recorder_type")
	}
	return columns
}

// Columns are the table's columns in the order Values returns them.
func (s *Schema) Columns() []string {
	return append(s.HeaderColumns(), append(s.DimensionColumns(), s.ResourceColumns()...)...)
}

// KeyColumns identify a record: the period and the dimensions.
func (s *Schema) KeyColumns() []string {
	var key []string
	if s.Periodic() {
		key = append(key, "period")
	}
	return append(key, s.DimensionColumns()...)
}

// DimensionColumns are the dimensions' columns.
func (s *Schema) DimensionColumns() []string { return columnsOf(s.Dimensions) }

// ResourceColumns are the resources' columns.
func (s *Schema) ResourceColumns() []string { return columnsOf(s.Resources) }

// IsDimension reports whether column is a dimension of the register.
func (s *Schema) IsDimension(column string) bool {
	return slices.ContainsFunc(s.Dimensions, func(f Field) bool { return f.matches(column) })
}

// Filterable reports whether queries may select records by column: a
// dimension or an indexed resource.
func (s *Schema) Filterable(column string) bool {
	return s.IsDimension(column) || slices.ContainsFunc(s.Resources, func(f Field) bool { return f.Indexed && f.matches(column) })
}

func columnsOf(fields []Field) []string {
	columns := make([]string, 0, len(fields))
	for _, f := range fields {
		columns = append(columns, f.Columns()...)
	}
	return columns
}

// Values flattens record into the values of Columns.
func (s *Schema) Values(record Record) []any {
	v := reflect.ValueOf(record).Elem()
	h := record.Header()
	var values []any
	if s.Periodic() {
		values = append(values, h.Period)
	}
	if s.Mode == Recorder {
		values = append(values, h.RecorderID, h.RecorderType)
	}
	for _, f := range s.Dimensions {
		values = f.appendValues(values, v)
	}
	for _, f := range s.Resources {
		values = f.appendValues(values, v)
	}
	return values
}

// KeyValues are the values of KeyColumns of record.
func (s *Schema) KeyValues(record Record) []any {
	v := reflect.ValueOf(record).Elem()
	var values []any
	if s.Periodic() {
		values = append(values, record.Header().Period)
	}
	for _, f := range s.Dimensions {
		values = f.appendValues(values, v)
	}
	return values
}

// StoredPeriod is PeriodOf t in the time zone of the tenant whose store it
// is; only a Day register reads it.
func (s *Schema) StoredPeriod(ctx context.Context, store interface {
	Location(ctx context.Context) (*time.Location, error)
}, t time.Time) (time.Time, error) {
	if s.Periodicity != Day {
		return s.PeriodOf(t, time.UTC), nil
	}
	loc, err := store.Location(ctx)
	if err != nil {
		return time.Time{}, err
	}
	return s.PeriodOf(t, loc), nil
}

// PeriodOf is t as the register keeps it: the start of its day in loc, the
// tenant's time zone, for a Day register, to the second for a Second one.
func (s *Schema) PeriodOf(t time.Time, loc *time.Location) time.Time {
	switch s.Periodicity {
	case Day:
		return types.DateOf(t, loc).Start(loc)
	case Second:
		return t.UTC().Truncate(time.Second)
	default:
		return time.Time{}
	}
}

var (
	keyPattern     = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	tablePattern   = regexp.MustCompile(`^reg_[a-z0-9_]+$`)
	columnPattern  = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	idType         = reflect.TypeFor[id.ID]()
	quantityType   = reflect.TypeFor[types.Quantity]()
	minorUnitsType = reflect.TypeFor[types.MinorUnits]()
	baseType       = reflect.TypeFor[RecordBase]()
	headerNames    = []string{"period", "recorder_id", "recorder_type"}
)

// NewSchema describes the register def whose records have type record. It
// reports every mistake of the description at once.
func NewSchema(def Definition, record reflect.Type) (*Schema, error) {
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
	if def.Periodicity != NonPeriodic && def.Periodicity != Second && def.Periodicity != Day {
		add("periodicity %q is none of %q, %q, %q", def.Periodicity, NonPeriodic, Second, Day)
	}
	if def.Mode != Independent && def.Mode != Recorder {
		add("mode %q is neither %q nor %q", def.Mode, Independent, Recorder)
	}
	if def.Import && def.Mode != Independent {
		add("file import requires an independent register")
	}
	schema := &Schema{Definition: def}
	if record.Kind() != reflect.Struct {
		add("record type %s is not a struct", record)
		return nil, describe(def, problems)
	}
	embedsBase := false
	seen := map[string]bool{}
	for _, c := range headerNames {
		seen[c] = true
	}
	for i := range record.NumField() {
		field := record.Field(i)
		if field.Anonymous && field.Type == baseType {
			embedsBase = true
			continue
		}
		field, role, options := schema.declaration.Field(field, "resource", add)
		column := strings.Split(field.Tag.Get("db"), ",")[0]
		if role == "" {
			if field.IsExported() && column != "" && column != "-" {
				add("field %s has a column but no register:\"dimension\" or register:\"resource\" tag", field.Name)
			}
			continue
		}
		if !field.IsExported() || !columnPattern.MatchString(column) {
			add("field %s is not exported or has no db column", field.Name)
			continue
		}
		if seen[column] {
			add("column %s of field %s is taken", column, field.Name)
			continue
		}
		seen[column] = true
		f := Field{Option: registers.Meta(field, "option"), Column: column, Label: registers.Meta(field, "label"), Ref: registers.Meta(field, "ref"), index: field.Index, goType: field.Type}
		// A dimension of a disabled functional option has nothing to fill it.
		f.Optional = f.Optional || f.Option != ""
		if f.Option != "" && role != "dimension" {
			add("field %s: only dimensions accept a functional option", field.Name)
		}
		if f.Label == "" {
			f.Label = field.Name
		}
		switch {
		case field.Type == reflect.TypeFor[entity.TypedRef]():
			f.Type = FieldTypedRef
			f.refKeys = strings.Split(registers.Meta(field, "refs"), "|")
			f.AllowedRefTypes = slices.Clone(f.refKeys)
			if slices.Contains(f.refKeys, "") || f.Ref != "" {
				add("field %s needs refs and no ref", field.Name)
			}
			if def.Import {
				add("field %s: file import does not support TypedRef", field.Name)
			}
			for _, c := range f.Columns() {
				if seen[c] || len(c) > entity.MaxIdentifierBytes {
					add("invalid or duplicate column %s", c)
				}
				seen[c] = true
			}
		case field.Type == idType:
			f.Type = FieldRef
			if f.Ref == "" {
				add("field %s refers to nothing: add meta:\"ref:<entity key>\"", field.Name)
			}
		case field.Type == quantityType:
			f.Type = FieldQuantity
		case field.Type == minorUnitsType:
			f.Type = FieldAmount
		case field.Type == reflect.TypeFor[types.Date]():
			f.Type = FieldDate
		case field.Type.Kind() == reflect.String:
			f.Type = FieldText
		case field.Type.Kind() == reflect.Bool:
			f.Type = FieldFlag
		default:
			add("field %s has type %s; a field is an id.ID, entity.TypedRef, types.Date, string, bool, types.Quantity or types.MinorUnits", field.Name, field.Type)
		}
		for name, value := range options {
			switch {
			case name == "currency" && f.Type == FieldAmount:
				f.Currency = value
			case name == "index" && value == "":
				f.Indexed = true
			case name == "optional" && value == "" && (role == "dimension" || f.Type == FieldTypedRef):
				f.Optional = true
				if def.Import {
					add("field %s: file import needs every dimension", field.Name)
				}
			default:
				add("field %s: option %s is not known", field.Name, name)
			}
		}
		if f.Indexed && f.Type != FieldRef && f.Type != FieldTypedRef && f.Type != FieldText && f.Type != FieldDate {
			add("field %s has type %s; only reference, text and date fields are indexed", field.Name, f.Type)
		}
		switch role {
		case "dimension":
			if f.Type == FieldAmount || f.Type == FieldQuantity || f.Type == FieldFlag {
				add("dimension %s has type %s; a dimension is an id.ID, entity.TypedRef, types.Date or a string", field.Name, field.Type)
			}
			schema.Dimensions = append(schema.Dimensions, f)
		case "resource":
			schema.Resources = append(schema.Resources, f)
		default:
			add("field %s has register tag %q; it is dimension or resource", field.Name, role)
		}
	}
	schema.declaration.Check(add)
	if !embedsBase {
		add("record type %s does not embed information.RecordBase", record)
	}
	if len(schema.Resources) == 0 {
		add("the register has no resource")
	}
	if len(schema.Dimensions) == 0 && !schema.Periodic() {
		add("a non-periodic register needs a dimension")
	} else if !schema.Periodic() && schema.Dimensions[0].Indexed {
		add("dimension %s leads the primary key, which already indexes it", schema.Dimensions[0].Column)
	}
	for _, r := range schema.Resources {
		if r.Type != FieldAmount {
			continue
		}
		currency := slices.IndexFunc(append(slices.Clone(schema.Dimensions), schema.Resources...), func(f Field) bool { return f.Column == r.Currency })
		if r.Currency == "" || currency < 0 {
			add("amount %s names no currency field: add register:\"resource,currency=<column>\"", r.Column)
		}
	}
	if len(problems) > 0 {
		return nil, describe(def, problems)
	}
	return schema, nil
}

// AccountingColumn names the shared accounting currency reference, if present.
func (s *Schema) AccountingColumn() string { return s.declaration.AccountingColumn() }

func describe(def Definition, problems []string) error {
	return fmt.Errorf("information register %q: %s", def.Key, strings.Join(problems, "; "))
}
