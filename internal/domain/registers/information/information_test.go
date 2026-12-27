package information_test

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
)

type price struct {
	information.RecordBase
	ItemID     id.ID            `db:"item_id" json:"itemId" meta:"label:Номенклатура,ref:item" register:"dimension"`
	Kind       string           `db:"kind" json:"kind" register:"dimension"`
	Price      types.MinorUnits `db:"price" json:"price" meta:"label:Цена" register:"resource,currency=currency_id"`
	CurrencyID id.ID            `db:"currency_id" json:"currencyId" meta:"ref:currency" register:"resource"`
	Active     bool             `db:"active" json:"active" register:"resource"`
}

func TestSchemaFollowsTheRecordType(t *testing.T) {
	t.Parallel()
	schema, err := information.NewSchema(information.Definition{
		Key: "prices", Label: "Цены", Table: "reg_prices", Periodicity: information.Day, Mode: information.Recorder,
	}, reflect.TypeFor[price]())
	require.NoError(t, err)
	require.Equal(t, []string{"period", "recorder_id", "recorder_type", "item_id", "kind", "price", "currency_id", "active"}, schema.Columns())
	require.Equal(t, []string{"period", "item_id", "kind"}, schema.KeyColumns())
	require.Equal(t, registers.FieldFlag, schema.Resources[2].Type)
	require.Equal(t, "currencyId", schema.Resources[1].JSON)
	require.IsType(t, &price{}, schema.RecordZero())
	moscow, err := time.LoadLocation("Europe/Moscow")
	require.NoError(t, err)
	evening := time.Date(2026, 11, 26, 23, 30, 0, 0, time.UTC)
	require.Equal(t, time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC), schema.PeriodOf(evening, time.UTC))
	require.Equal(t, time.Date(2026, 11, 27, 0, 0, 0, 0, moscow), schema.PeriodOf(evening, moscow), "the day is the tenant's")
	require.Equal(t, schema.PeriodOf(evening, moscow), schema.PeriodOf(schema.PeriodOf(evening, moscow), moscow))

	schema, err = information.NewSchema(information.Definition{
		Key: "prices", Label: "Цены", Table: "reg_prices", Periodicity: information.NonPeriodic, Mode: information.Independent,
	}, reflect.TypeFor[price]())
	require.NoError(t, err)
	require.Equal(t, []string{"item_id", "kind", "price", "currency_id", "active"}, schema.Columns())
	require.Equal(t, []string{"item_id", "kind"}, schema.KeyColumns())
}

type wrongRecord struct {
	Amount types.MinorUnits `db:"amount" register:"resource"`
	Flag   bool             `db:"flag" register:"dimension"`
	Note   string           `db:"note"`
}

func TestSchemaNamesEveryMistake(t *testing.T) {
	t.Parallel()
	_, err := information.NewSchema(information.Definition{Key: "X", Table: "prices", Periodicity: "hour", Mode: "free", ReadWith: "X"}, reflect.TypeFor[wrongRecord]())
	for _, want := range []string{
		`key "X" is not snake case`, "the label is empty", `table "prices"`, `periodicity "hour"`, `mode "free"`,
		"amount amount names no currency field", "dimension Flag has type bool", "field Note has a column but no register",
		"does not embed information.RecordBase", "field Flag has no json tag", `ReadWith "X" names no other object`,
	} {
		require.ErrorContains(t, err, want)
	}
	require.Panics(t, func() { information.New[wrongRecord](information.Definition{Key: "x"}) })
}

func TestImportRequiresIndependent(t *testing.T) {
	def := information.Definition{Key: "prices", Label: "Цены", Table: "reg_prices", Periodicity: information.Day, Mode: information.Recorder, Import: true}
	_, err := information.NewSchema(def, reflect.TypeFor[price]())
	require.ErrorContains(t, err, "file import requires an independent register")
	def.Mode = information.Independent
	schema, err := information.NewSchema(def, reflect.TypeFor[price]())
	require.NoError(t, err)
	require.True(t, schema.Import)
}

// Movements of a document and records read with another object have no right of
// their own to change them by.
func TestEditingRequiresAnIndependentRegisterWithItsOwnPermission(t *testing.T) {
	t.Parallel()
	editable := information.Definition{Key: "prices", Label: "Цены", Table: "reg_prices", Periodicity: information.Day, Mode: information.Independent, Editable: true}
	schema, err := information.NewSchema(editable, reflect.TypeFor[price]())
	require.NoError(t, err)
	require.True(t, schema.Editable)
	recorded, owned := editable, editable
	recorded.Mode, owned.ReadWith = information.Recorder, "item"
	for _, def := range []information.Definition{recorded, owned} {
		_, err := information.NewSchema(def, reflect.TypeFor[price]())
		require.ErrorContains(t, err, "editing by hand requires an independent register with a permission of its own")
	}
}

// offer is a supplier's offer: found by the normalized article it sells and
// by the item it was matched to.
type offer struct {
	information.RecordBase
	SupplierID id.ID  `db:"supplier_id" json:"supplierId" meta:"ref:supplier" register:"dimension"`
	Article    string `db:"article" json:"article" register:"dimension,index"`
	Normalized string `db:"normalized" json:"normalized" register:"resource,index"`
	ItemID     id.ID  `db:"item_id" json:"itemId" meta:"ref:item" register:"resource,index"`
	Note       string `db:"note" json:"note" register:"resource"`
}

// indexedColumns lists the columns the migration indexes, field by field.
func indexedColumns(schema *information.Schema) []string {
	var columns []string
	for _, f := range slices.Concat(schema.Dimensions, schema.Resources) {
		if f.Indexed {
			columns = append(columns, f.Columns()...)
		}
	}
	return columns
}

func TestIndexedFieldsAreFilters(t *testing.T) {
	t.Parallel()
	schema, err := information.NewSchema(information.Definition{
		Key: "offers", Label: "Предложения", Table: "reg_offers", Periodicity: information.NonPeriodic, Mode: information.Independent,
	}, reflect.TypeFor[offer]())
	require.NoError(t, err)
	require.Equal(t, []string{"article", "normalized", "item_id"}, indexedColumns(schema))
	for column, filterable := range map[string]bool{"supplier_id": true, "article": true, "normalized": true, "item_id": true, "note": false, "period": false} {
		require.Equal(t, filterable, schema.Filterable(column), column)
	}
}

type badIndexes struct {
	information.RecordBase
	SupplierID id.ID            `db:"supplier_id" json:"supplierId" meta:"ref:supplier" register:"dimension,index"`
	Price      types.MinorUnits `db:"price" json:"price" register:"resource,currency=currency_id,index"`
	CurrencyID id.ID            `db:"currency_id" json:"currencyId" meta:"ref:currency" register:"resource,index=yes"`
	Active     bool             `db:"active" json:"active" register:"resource,index"`
}

func TestIndexNeedsAReferenceOrTextAndNotTheKeyHead(t *testing.T) {
	t.Parallel()
	def := information.Definition{Key: "offers", Label: "Предложения", Table: "reg_offers", Periodicity: information.NonPeriodic, Mode: information.Independent}
	_, err := information.NewSchema(def, reflect.TypeFor[badIndexes]())
	for _, want := range []string{
		"dimension supplier_id leads the primary key, which already indexes it",
		"field Price has type amount; only reference, text and date fields are indexed",
		"field CurrencyID: option index is not known",
		"field Active has type flag; only reference, text and date fields are indexed",
	} {
		require.ErrorContains(t, err, want)
	}
	// In a periodic register the period leads the key, so the first dimension may be indexed.
	type periodic struct {
		information.RecordBase
		SupplierID id.ID  `db:"supplier_id" json:"supplierId" meta:"ref:supplier" register:"dimension,index"`
		Note       string `db:"note" json:"note" register:"resource"`
	}
	def.Periodicity = information.Day
	schema, err := information.NewSchema(def, reflect.TypeFor[periodic]())
	require.NoError(t, err)
	require.Equal(t, []string{"supplier_id"}, indexedColumns(schema))
}

func TestTypedRefSchemaAndFilters(t *testing.T) {
	type row struct {
		information.RecordBase
		Target entity.TypedRef `db:"target" json:"target" register:"dimension" meta:"refs:item|order"`
		Label  string          `db:"label" json:"label" register:"resource,index"`
	}
	def := information.Definition{Key: "links", Label: "Ссылки", Table: "reg_links", Periodicity: information.NonPeriodic, Mode: information.Independent}
	reg := information.New[row](def)
	schema := reg.Schema()
	require.Equal(t, []string{"target_type", "target_id"}, schema.KeyColumns())
	require.False(t, schema.Filterable("target_id"))
	target := entity.NewTypedRef("item", id.New())
	require.Equal(t, []any{target.Type, target.ID}, schema.KeyValues(&row{Target: target}))
	for _, filter := range []information.Filter{
		{"target": target.ID},
		{"target": []entity.TypedRef{target, {Type: "other", ID: target.ID}}},
		{"target_type": []string{"item", "other"}},
		{"label": target},
	} {
		_, err := reg.SliceLast(t.Context(), time.Now(), filter)
		require.ErrorContains(t, err, "ссыл")
	}
	type conflict struct {
		information.RecordBase
		Target entity.TypedRef `db:"target" json:"target" register:"dimension" meta:"refs:item"`
		Kind   string          `db:"target_type" json:"targetType" register:"resource"`
	}
	_, err := information.NewSchema(def, reflect.TypeFor[conflict]())
	require.ErrorContains(t, err, "column target_type of field Kind is taken")
	def.Import = true
	_, err = information.NewSchema(def, reflect.TypeFor[row]())
	require.ErrorContains(t, err, "file import does not support TypedRef")
}

func TestDatesAndOptionalFields(t *testing.T) {
	t.Parallel()
	type lot struct {
		information.RecordBase
		Lot      string          `db:"lot" json:"lot" register:"dimension"`
		Received types.Date      `db:"received" json:"received" register:"dimension,optional"`
		Expires  types.Date      `db:"expires" json:"expires" register:"resource,index"`
		Basis    entity.TypedRef `db:"basis" json:"basis" meta:"refs:order" register:"resource,optional"`
	}
	def := information.Definition{Key: "lots", Label: "Партии", Table: "reg_lots", Periodicity: information.NonPeriodic, Mode: information.Independent}
	schema, err := information.NewSchema(def, reflect.TypeFor[lot]())
	require.NoError(t, err)
	require.False(t, schema.Dimensions[0].Optional)
	require.True(t, schema.Dimensions[1].Optional)
	require.Equal(t, "date", schema.Resources[0].PhysicalColumns()[0].SQLType)
	require.True(t, schema.Resources[1].Optional)

	def.Import = true
	_, err = information.NewSchema(def, reflect.TypeFor[lot]())
	require.ErrorContains(t, err, "field Received: file import needs every dimension")

	type note struct {
		information.RecordBase
		Lot  string `db:"lot" json:"lot" register:"dimension"`
		Note string `db:"note" json:"note" register:"resource,optional"`
	}
	def.Import = false
	_, err = information.NewSchema(def, reflect.TypeFor[note]())
	require.ErrorContains(t, err, "field Note: option optional is not known", "a plain resource may always be empty")
}

func TestMicrosecondPeriodsRetainChangesWithinOneSecond(t *testing.T) {
	t.Parallel()
	schema, err := information.NewSchema(information.Definition{
		Key: "prices", Label: "Цены", Table: "reg_prices", Periodicity: information.Microsecond, Mode: information.Independent,
	}, reflect.TypeFor[price]())
	require.NoError(t, err)
	at := time.Date(2026, 11, 26, 23, 30, 0, 123456789, time.FixedZone("MSK", 3*3600))
	require.Equal(t, at.UTC().Truncate(time.Microsecond), schema.PeriodOf(at, time.UTC))
	require.NotEqual(t, schema.PeriodOf(at, time.UTC), schema.PeriodOf(at.Add(time.Microsecond), time.UTC))
}
