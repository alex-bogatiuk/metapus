package metadata

import (
	"fmt"
	"reflect"
	"strings"
	"time"
	"unicode"

	"github.com/shopspring/decimal"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
)

// Reflect types for storage-scaled numeric types and compound references.
var (
	quantityType     = reflect.TypeFor[types.Quantity]()
	minorUnitsType   = reflect.TypeFor[types.MinorUnits]()
	rawAmountType    = reflect.TypeFor[types.RawAmount]()
	typedRefType     = reflect.TypeFor[entity.TypedRef]()
	decimalType      = reflect.TypeFor[decimal.Decimal]()
	dateType         = reflect.TypeFor[types.Date]()
	paletteColorType = reflect.TypeFor[types.PaletteColor]()
)

// Inspect analyzes a struct and returns its EntityDef.
func Inspect(entity any, name string, entityType EntityType) EntityDef {
	t := reflect.TypeOf(entity)
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}

	if name == "" {
		name = t.Name()
	}

	def := EntityDef{
		ReadModel:     entity,
		Name:          name,
		Type:          entityType,
		Fields:        make([]FieldDef, 0),
		TableParts:    make([]TablePartDef, 0),
		PreviewFields: make([]PreviewFieldDef, 0),
	}

	validateTypedColumns(t, name)
	inspectStruct(t, &def, true) // topLevel=true for preview field collection

	return def
}

// previewSkipFields are fields that should NOT appear in preview cards.
var previewSkipFields = map[string]bool{
	"id": true, "organizationId": true, "basis": true,
	"createdBy": true, "updatedBy": true, "parentId": true,
}

func inspectStruct(t reflect.Type, def *EntityDef, topLevel bool) {
	for field := range t.Fields() {
		if field.PkgPath != "" { // unexported
			continue
		}

		// Handle embedded structs (flattening)
		if field.Anonymous {
			if field.Type == typedRefType {
				panic(def.Name + "." + field.Name + ": embedded TypedRef")
			}
			if field.Type.Kind() == reflect.Struct {
				inspectStruct(field.Type, def, topLevel)
			}
			continue
		}

		// Check for TablePart (Slice of Structs)
		if field.Type.Kind() == reflect.Slice {
			elemType := field.Type.Elem()
			if elemType.Kind() == reflect.Struct {
				// Identify as TablePart (Lines)
				partName := jsonName(field)
				if partName == "-" {
					continue
				}
				label := metaLabel(field)
				if label == "" {
					label = guessLabel(field.Name)
				}
				tp := TablePartDef{
					Name:    partName,
					Label:   label,
					NoCopy:  metaValue(field, "copy") == "false",
					Columns: checkedColumns(inspectColumns(elemType, def.Name+"."+partName), def.Name+"."+partName),
				}
				def.TableParts = append(def.TableParts, tp)
				continue
			}
		}

		// Regular Field
		if metaValue(field, "recalc") != "" || metaValue(field, "recalcOn") != "" {
			panic(def.Name + "." + field.Name + ": recalc is for the columns of a table part")
		}
		if metaValue(field, "clearOn") != "" {
			panic(def.Name + "." + field.Name + ": clearOn is for the columns of a table part")
		}
		label := metaLabel(field)
		if label == "" {
			label = guessLabel(field.Name)
		}
		fDef := FieldDef{
			Option:     metaValue(field, "option"),
			DBColumn:   dbColumnName(field),
			Nullable:   field.Type.Kind() == reflect.Pointer,
			Name:       jsonName(field),
			Label:      label,
			Required:   isRequired(field),
			ReadOnly:   isReadOnly(field),
			WriteOnly:  metaHasWriteOnlyTrue(field),
			ListHidden: metaHasListFalse(field),
			NoTotal:    metaValue(field, "total") == "false",
			NoCopy:     metaValue(field, "copy") == "false",
			Group:      metaValue(field, "group"),
			Calc:       metaValue(field, "calc"),
			OwnerField: metaValue(field, "ownedBy"),
		}

		// Type mapping
		mapFieldType(&fDef, field, def.Name)
		fDef.Blank = blankNumber(fDef)
		fDef.Default = fieldDefault(&fDef, field, def.Name)

		// Filter out ignored fields (json:"-") unless needed
		if fDef.Name == "-" {
			continue
		}

		def.Fields = append(def.Fields, fDef)

		// Auto-collect preview fields (top-level only, not table parts).
		if topLevel && !previewSkipFields[fDef.Name] && !metaHasPreviewFalse(field) {
			dbCol := dbColumnName(field)
			if dbCol == "" {
				dbCol = toSnakeCase(field.Name)
			}

			// Case 1: Reference fields (id.ID) on documents — auto-collected.
			if def.Type == TypeDocument && fDef.Type == TypeReference && fDef.ReferenceType != "" {
				def.PreviewFields = append(def.PreviewFields, PreviewFieldDef{
					Name:          fDef.Name,
					Label:         label,
					Column:        dbCol,
					ReferenceType: fDef.ReferenceType,
				})
			}

			// Case 2: Scalar fields with explicit meta:"preview:true" — any entity type.
			if fDef.Type != TypeReference && fDef.Type != TypeTypedRef && metaHasPreviewTrue(field) {
				def.PreviewFields = append(def.PreviewFields, PreviewFieldDef{
					Name:   fDef.Name,
					Label:  label,
					Column: dbCol,
					// ReferenceType empty → scalar field, read directly from table
				})
			}
		}
	}
}

// InspectTablePart describes a collection already bound to its storage table.
func InspectTablePart(name, table, label string, line reflect.Type) TablePartDef {
	return TablePartDef{Name: name, SQLTable: table, Label: label, Columns: checkedColumns(inspectColumns(line, name), name)}
}

func inspectColumns(t reflect.Type, owner string) []FieldDef {
	validateTypedColumns(t, owner)
	cols := make([]FieldDef, 0, t.NumField())
	for field := range t.Fields() {
		if !field.IsExported() {
			continue
		}
		if field.Anonymous {
			if field.Type == typedRefType {
				panic(owner + "." + field.Name + ": embedded TypedRef")
			}
			if field.Type.Kind() == reflect.Struct {
				cols = append(cols, inspectColumns(field.Type, owner)...)
			}
			continue
		}
		label := metaLabel(field)
		if label == "" {
			label = guessLabel(field.Name)
		}
		fDef := FieldDef{
			Option:     metaValue(field, "option"),
			DBColumn:   dbColumnName(field),
			Nullable:   field.Type.Kind() == reflect.Pointer,
			Name:       jsonName(field),
			Label:      label,
			Required:   isRequired(field),
			ReadOnly:   isReadOnly(field),
			ListHidden: metaHasListFalse(field),
			NoTotal:    metaValue(field, "total") == "false",
			NoCopy:     metaValue(field, "copy") == "false",
			Calc:       metaValue(field, "calc"),
			OwnerField: metaValue(field, "ownedBy"),
			Recalc:     metaValue(field, "recalc"),
			RecalcOn:   metaList(field, "recalcOn"),
			From:       metaValue(field, "from"),
			ClearOn:    metaList(field, "clearOn"),
		}
		mapFieldType(&fDef, field, owner)
		fDef.Blank = blankNumber(fDef)
		fDef.Default = fieldDefault(&fDef, field, owner)
		if fDef.Name == "-" {
			continue
		}
		cols = append(cols, fDef)
	}
	return cols
}

// metaLabel extracts a human-readable label from the "meta" struct tag.
// Supports format: meta:"label:Supplier" or meta:"label:Supplier,other:val".
// Returns "" if no meta tag or no label: prefix found.
func metaLabel(field reflect.StructField) string {
	tag, ok := field.Tag.Lookup("meta")
	if !ok {
		return ""
	}
	for part := range strings.SplitSeq(tag, ",") {
		part = strings.TrimSpace(part)
		if after, ok0 := strings.CutPrefix(part, "label:"); ok0 {
			return after
		}
	}
	return ""
}

// metaRefType extracts the reference entity key from the "meta" struct tag.
// Supports format: meta:"ref:merchant" or meta:"label:Мерчант,ref:merchant".
// Returns "" if no meta tag or no ref: prefix found.
func metaRefType(field reflect.StructField) string {
	tag, ok := field.Tag.Lookup("meta")
	if !ok {
		return ""
	}
	for part := range strings.SplitSeq(tag, ",") {
		part = strings.TrimSpace(part)
		if after, ok0 := strings.CutPrefix(part, "ref:"); ok0 {
			return after
		}
	}
	return ""
}

// metaFieldType extracts explicit field type from "meta" struct tag, e.g. meta:"type:integer".
func metaFieldType(field reflect.StructField) FieldType {
	tag, ok := field.Tag.Lookup("meta")
	if !ok {
		return ""
	}
	for part := range strings.SplitSeq(tag, ",") {
		part = strings.TrimSpace(part)
		if after, ok0 := strings.CutPrefix(part, "type:"); ok0 {
			return FieldType(after)
		}
	}
	return ""
}

// blankNumber tells whether the field is a number that may be empty.
func blankNumber(def FieldDef) bool {
	switch def.Type {
	case TypeInteger, TypeNumber, TypeDecimal, TypeMoney:
		return def.Nullable
	default:
		return false
	}
}

func mapFieldType(def *FieldDef, field reflect.StructField, owner string) {
	if field.Type == typedRefType || (field.Type.Kind() == reflect.Pointer && field.Type.Elem() == typedRefType) {
		jsonKey, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if field.Type != typedRefType || jsonKey == "" || jsonKey != def.Name || def.Name == "-" || def.DBColumn == "" || metaValue(field, "refs") == "" {
			panic(fmt.Sprintf("%s.%s: expected named TypedRef with db, json and refs", owner, field.Name))
		}
		def.Type = TypeTypedRef
		def.Nullable = true
		def.AllowedRefTypes = strings.Split(metaValue(field, "refs"), "|")
		return
	}
	if explicit := metaFieldType(field); explicit != "" {
		def.Type = explicit
		return
	}

	t := field.Type

	// Dereference pointer types so *id.ID and *time.Time are handled correctly.
	actual := t
	if actual.Kind() == reflect.Pointer {
		actual = actual.Elem()
	}

	// An identifier is a reference to a named object, unless it is tagged type:id.
	if actual == reflect.TypeFor[id.ID]() {
		def.Type, def.ReferenceType = TypeReference, metaRefType(field)
		// A name does not tell what the identifier points at: a guess left forms
		// without a picker and hid the reference from the search for usages.
		if def.ReferenceType == "" && def.Name != "-" {
			panic(fmt.Sprintf(`%s.%s: an id.ID field needs meta:"ref:<object key>" for a reference or meta:"type:id" for a technical identifier`, owner, field.Name))
		}
		return
	}

	// A moment has a time; only types.Date is a calendar day.
	if actual == reflect.TypeFor[time.Time]() {
		def.Type = TypeDatetime
		return
	}
	if actual == dateType {
		def.Type = TypeDate
		return
	}
	if actual.Kind() == reflect.Map {
		def.Type = TypeJSON
		return
	}

	// Detect storage-scaled numeric types before the Kind() switch.
	if actual == quantityType {
		def.Type = TypeNumber
		def.ValueScale = int(types.QuantityScale) // 10000
		return
	}
	if actual == minorUnitsType {
		def.Type = TypeMoney
		// No static ValueScale: the scale is the decimal places of the row's currency.
		return
	}
	if actual == rawAmountType {
		// RawAmount is stored in the asset's raw units — no currency scaling.
		// Use TypeInteger for simple numeric comparison (no currency_id lookup).
		def.Type = TypeInteger
		return
	}

	// A palette colour is an enum the form shows as a colour picker.
	if actual == paletteColorType {
		def.Type = TypeEnum
		def.Widget = WidgetColor
		def.EnumValues = make([]EnumValue, 0, len(types.PaletteChoices))
		for _, choice := range types.PaletteChoices {
			def.EnumValues = append(def.EnumValues, EnumValue{Value: string(choice.Color), Label: choice.Label})
		}
		return
	}

	// Dynamic Enum lookup from the metadata registry
	if enumDef, ok := lookupEnum(actual); ok {
		def.Type = TypeEnum
		def.EnumValues = enumDef.Values
		return
	}

	// Handle shopspring/decimal.Decimal → TypeDecimal (number)
	if actual == decimalType {
		def.Type = TypeDecimal
		def.Scale = 4
		return
	}

	switch actual.Kind() {
	case reflect.String:
		def.Type = TypeString
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		// Check if it's Money/Amount by name convention
		if strings.Contains(field.Name, "Amount") || strings.Contains(field.Name, "Price") {
			def.Type = TypeMoney
		} else {
			def.Type = TypeInteger
		}
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		def.Type = TypeInteger
	case reflect.Float32, reflect.Float64:
		def.Type = TypeNumber
		def.Scale = 2 // default
		if strings.Contains(field.Name, "Quantity") {
			def.Scale = 3
		}
	case reflect.Bool:
		def.Type = TypeBoolean
	default:
		def.Type = TypeString // fallback
	}
}

// ColumnField returns the JSON name and the label of the model's field that is
// stored in column.
func ColumnField(model reflect.Type, column string) (name, label string, ok bool) {
	for model.Kind() == reflect.Pointer {
		model = model.Elem()
	}
	if model.Kind() != reflect.Struct {
		return "", "", false
	}
	for _, field := range reflect.VisibleFields(model) {
		if field.Anonymous || dbColumnName(field) != column {
			continue
		}
		label := metaLabel(field)
		if label == "" {
			label = guessLabel(field.Name)
		}
		return jsonName(field), label, true
	}
	return "", "", false
}

func jsonName(field reflect.StructField) string {
	if name := metaName(field); name != "" {
		return name
	}
	if tag, ok := field.Tag.Lookup("json"); ok {
		parts := strings.Split(tag, ",")
		if parts[0] != "" {
			return parts[0]
		}
	}
	// Fallback: camelCase
	runes := []rune(field.Name)
	runes[0] = unicode.ToLower(runes[0])
	return string(runes)
}

// metaName lets metadata expose a form-only field while the domain struct keeps
// json:"-". This is used together with writeOnly:true for values that may be
// accepted by DTOs but must never be serialized from the stored entity.
func metaName(field reflect.StructField) string {
	tag, ok := field.Tag.Lookup("meta")
	if !ok {
		return ""
	}
	for part := range strings.SplitSeq(tag, ",") {
		part = strings.TrimSpace(part)
		if value, found := strings.CutPrefix(part, "name:"); found {
			return value
		}
	}
	return ""
}

func isRequired(field reflect.StructField) bool {
	// Check validation tags if available, e.g. `binding:"required"`
	if tag, ok := field.Tag.Lookup("binding"); ok {
		return strings.Contains(tag, "required")
	}
	return false
}

// metaValue returns the value of meta:"<key>:<value>", or "".
func metaValue(field reflect.StructField, key string) string {
	value, _ := metaLookup(field, key)
	return value
}

// metaLookup returns the value of meta:"<key>:<value>" and whether the key is there.
func metaLookup(field reflect.StructField, key string) (string, bool) {
	for part := range strings.SplitSeq(field.Tag.Get("meta"), ",") {
		if value, ok := strings.CutPrefix(strings.TrimSpace(part), key+":"); ok {
			return strings.TrimSpace(value), true
		}
	}
	return "", false
}

func isReadOnly(field reflect.StructField) bool {
	// A calculated field is computed by the server, never written by a form.
	if metaValue(field, "calc") != "" {
		return true
	}
	for part := range strings.SplitSeq(field.Tag.Get("meta"), ",") {
		if strings.TrimSpace(part) == "readOnly:true" {
			return true
		}
	}
	// Heuristic: ID, Date usually generated
	if field.Name == "ID" || field.Name == "CreatedAt" || field.Name == "UpdatedAt" {
		return true
	}
	return false
}

func guessLabel(name string) string {
	// Simple CamelCase splitter could go here. For now, return name.
	// Ideally we would look up translation map.
	return name
}

// dbColumnName extracts the DB column name from the "db" struct tag.
// E.g. `db:"counterparty_id"` → "counterparty_id".
func dbColumnName(field reflect.StructField) string {
	if tag, ok := field.Tag.Lookup("db"); ok {
		parts := strings.Split(tag, ",")
		if parts[0] != "" && parts[0] != "-" {
			return parts[0]
		}
	}
	return ""
}

// metaHasListFalse checks if field has meta:"list:false" to opt out of list columns.
func metaHasListFalse(field reflect.StructField) bool {
	tag, ok := field.Tag.Lookup("meta")
	if !ok {
		return false
	}
	for part := range strings.SplitSeq(tag, ",") {
		if strings.TrimSpace(part) == "list:false" {
			return true
		}
	}
	return false
}

func metaHasWriteOnlyTrue(field reflect.StructField) bool {
	tag, ok := field.Tag.Lookup("meta")
	if !ok {
		return false
	}
	for part := range strings.SplitSeq(tag, ",") {
		if strings.TrimSpace(part) == "writeOnly:true" {
			return true
		}
	}
	return false
}

// metaHasPreviewFalse checks if field has meta:"preview:false" to opt out of auto-preview.
func metaHasPreviewFalse(field reflect.StructField) bool {
	tag, ok := field.Tag.Lookup("meta")
	if !ok {
		return false
	}
	for part := range strings.SplitSeq(tag, ",") {
		if strings.TrimSpace(part) == "preview:false" {
			return true
		}
	}
	return false
}

// metaHasPreviewTrue checks if field has meta:"preview:true" to opt in for preview cards.
// Used for scalar fields (INN, phone, email) that should appear in preview.
func metaHasPreviewTrue(field reflect.StructField) bool {
	tag, ok := field.Tag.Lookup("meta")
	if !ok {
		return false
	}
	for part := range strings.SplitSeq(tag, ",") {
		if strings.TrimSpace(part) == "preview:true" {
			return true
		}
	}
	return false
}

// toColumnName converts a Go struct field name to snake_case column name.
// E.g. "CounterpartyID" → "counterparty_id", "MerchantID" → "merchant_id".
func toSnakeCase(s string) string {
	var result []rune
	for i, r := range s {
		if unicode.IsUpper(r) {
			if i > 0 {
				result = append(result, '_')
			}
			result = append(result, unicode.ToLower(r))
		} else {
			result = append(result, r)
		}
	}
	return string(result)
}

// Include physical columns hidden from JSON. A reference reached through an
// unsupported embedding must never be persisted outside the inspected model.
func validateTypedColumns(t reflect.Type, owner string) {
	columns := map[string]bool{}
	var refs []reflect.StructField
	for _, f := range reflect.VisibleFields(t) {
		if f.Anonymous {
			continue
		}
		col, _, _ := strings.Cut(f.Tag.Get("db"), ",")
		columns[col] = true
		if f.Type != typedRefType || (!f.IsExported() && col == "") {
			continue
		}

		refs = append(refs, f)
	}
	for _, ref := range refs {
		current := t
		for _, i := range ref.Index[:len(ref.Index)-1] {
			parent := current.Field(i)
			if !parent.IsExported() || parent.Type.Kind() != reflect.Struct {
				panic(owner + "." + ref.Name + ": unsupported embedding " + parent.Name)
			}
			current = parent.Type
		}
		col := dbColumnName(ref)
		if !ref.IsExported() || columns[col+"_type"] || columns[col+"_id"] {
			panic(owner + "." + ref.Name + ": invalid or duplicate typed reference column")
		}
	}
}
