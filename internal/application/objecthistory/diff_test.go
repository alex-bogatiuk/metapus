package objecthistory_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/objecthistory"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type order struct {
	entity.Document
	CustomerID *id.ID           `db:"customer_id" json:"customerId" meta:"label:Покупатель,ref:counterparty"`
	Due        types.Date       `db:"due" json:"due" meta:"label:Срок"`
	Shipped    *time.Time       `db:"shipped_at" json:"shippedAt" meta:"label:Отгружен"`
	Urgent     bool             `db:"urgent" json:"urgent" meta:"label:Срочно"`
	Total      types.MinorUnits `db:"total" json:"total" meta:"label:Итого,readOnly:true"`
	APIKey     string           `db:"api_key" json:"apiKey" meta:"label:Ключ,writeOnly:true"`
	Goods      []goodsLine      `db:"-" json:"goods" meta:"label:Товары"`
}

type goodsLine struct {
	LineID   id.ID            `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo   int              `db:"line_no" json:"lineNo" meta:"label:№"`
	ItemID   id.ID            `db:"item_id" json:"itemId" meta:"label:Номенклатура,ref:item"`
	Quantity types.Quantity   `db:"quantity" json:"quantity" meta:"label:Количество"`
	Price    types.MinorUnits `db:"price" json:"price" meta:"label:Цена,recalc:amount/quantity,recalcOn:amount"`
	Amount   types.MinorUnits `db:"amount" json:"amount" meta:"label:Сумма,recalc:quantity*price"`
}

type orderCar struct {
	VIN string `db:"vin" json:"vin" meta:"label:VIN"`
}

func differ() *objecthistory.Differ {
	def := metadata.Inspect(order{}, "order", metadata.TypeDocument)
	def.TableParts[0].SQLTable = "doc_orders__goods"
	car := metadata.Inspect(orderCar{}, "car", metadata.TypeDocument)
	for _, f := range car.Fields {
		f.Extension = &metadata.ExtensionColumn{Model: reflect.TypeFor[orderCar](), Table: "doc_orders__auto", Column: f.DBColumn}
		f.DBColumn = ""
		def.Fields = append(def.Fields, f)
	}
	return objecthistory.NewDiffer(def)
}

func diff(t *testing.T, before, after *order) eventlog.ObjectChanges {
	t.Helper()
	changes, err := differ().Diff(before, after)
	require.NoError(t, err)
	return changes
}

func raw(s string) json.RawMessage { return json.RawMessage(s) }

func TestDiffIgnoresTheFormOfAValue(t *testing.T) {
	before, after := &order{Document: entity.NewDocument()}, &order{}
	moment := time.Date(2026, 12, 25, 10, 0, 0, 123456000, time.UTC)
	local := moment.In(time.FixedZone("", 3*60*60)).Add(700 * time.Nanosecond)
	nobody := id.Nil()
	*after = *before
	before.Date, after.Date = moment, local
	before.Shipped, after.Shipped = &moment, &local
	before.CustomerID, after.CustomerID = nil, &nobody
	before.Attributes = entity.Attributes{"rate": json.Number("5"), "tags": []any{"a"}}
	after.Attributes = entity.Attributes{"tags": []any{"a"}, "rate": float64(5)}
	after.Version, after.Posted, after.DeletionMark = 7, true, true

	changes := diff(t, before, after)
	require.Empty(t, changes.Names())
	require.Nil(t, changes.Payload())
}

func TestDiffRecordsFieldsBothWays(t *testing.T) {
	before, after := &order{Document: entity.NewDocument()}, &order{}
	*after = *before
	customer := id.New()
	after.CustomerID, after.Due, after.Urgent, after.Total = &customer, types.NewDate(2026, 12, 31), true, 1250
	after.APIKey = "secret-value"
	before.Attributes = entity.Attributes{"color": "red", "size": "L"}
	after.Attributes = entity.Attributes{"color": "blue", "size": "L"}
	after.ExtensionValues().Put(&orderCar{VIN: "XTA210740Y1234567"})

	changes := diff(t, before, after)
	require.Empty(t, changes.Parts)
	require.Equal(t, map[string]eventlog.FieldChange{
		"customer_id": {Old: raw("null"), New: raw(`"` + customer.String() + `"`)},
		"due":         {Old: raw("null"), New: raw(`"2026-12-31"`)},
		"urgent":      {Old: raw("false"), New: raw("true")},
		"total":       {Old: raw("0"), New: raw("1250")},
		"api_key":     {Hidden: true},
		"attributes":  {Old: raw(`{"color":"red"}`), New: raw(`{"color":"blue"}`)},
		"vin":         {Old: raw("null"), New: raw(`"XTA210740Y1234567"`)},
	}, changes.Fields)

	stored, err := json.Marshal(changes.Payload())
	require.NoError(t, err)
	require.NotContains(t, string(stored), "secret-value")
	require.Contains(t, string(stored), `"api_key":{"hidden":true}`)
}

func TestDiffMatchesLinesByID(t *testing.T) {
	oil, filter, belt := id.New(), id.New(), id.New()
	kept, gone, added := id.New(), id.New(), id.New()
	before, after := &order{Document: entity.NewDocument()}, &order{}
	*after = *before
	before.Goods = []goodsLine{
		{LineID: gone, LineNo: 1, ItemID: filter, Quantity: types.NewQuantityFromInt64Scaled(10000)},
		{LineID: kept, LineNo: 2, ItemID: oil, Price: 100},
	}
	after.Goods = []goodsLine{
		{LineID: kept, LineNo: 1, ItemID: oil, Price: 150},
		{LineID: added, LineNo: 2, ItemID: belt},
	}

	changes := diff(t, before, after)
	require.Equal(t, []string{"goods"}, changes.Names())
	goods := changes.Parts["goods"]
	require.Equal(t, []eventlog.LineChange{{LineID: kept, LineNo: 1,
		Key:    map[string]json.RawMessage{"item_id": raw(`"` + oil.String() + `"`)},
		Fields: map[string]eventlog.FieldChange{"price": {Old: raw("100"), New: raw("150")}},
	}}, goods.Changed)
	require.Equal(t, []eventlog.LineChange{{LineID: added, LineNo: 2, Values: map[string]json.RawMessage{"item_id": raw(`"` + belt.String() + `"`)}}}, goods.Added)
	require.Len(t, goods.Removed, 1)
	require.Equal(t, gone, goods.Removed[0].LineID)
	require.Contains(t, goods.Removed[0].Values, "quantity")

	// Lines that only moved are not a change.
	after.Goods = []goodsLine{before.Goods[1], before.Goods[0]}
	after.Goods[0].LineNo, after.Goods[1].LineNo = 1, 2
	require.Empty(t, diff(t, before, after).Names())
}

// An amount the form refilled is told from one a person typed.
func TestDiffMarksARefilledColumn(t *testing.T) {
	line := goodsLine{LineID: id.New(), LineNo: 1, ItemID: id.New(), Quantity: types.NewQuantityFromInt64Scaled(15000), Price: 333, Amount: 500}
	for name, test := range map[string]struct {
		change  func(*goodsLine)
		derived bool
	}{
		"follows the quantity, rounded": {func(l *goodsLine) { l.Quantity, l.Amount = types.NewQuantityFromInt64Scaled(25000), 833 }, true},
		"follows the price":             {func(l *goodsLine) { l.Price, l.Amount = 200, 300 }, true},
		"typed over the formula":        {func(l *goodsLine) { l.Price, l.Amount = 200, 299 }, false},
		"changed alone":                 {func(l *goodsLine) { l.Amount = 450 }, false},
	} {
		t.Run(name, func(t *testing.T) {
			before, after := &order{Document: entity.NewDocument()}, &order{}
			*after = *before
			changed := line
			test.change(&changed)
			before.Goods, after.Goods = []goodsLine{line}, []goodsLine{changed}
			fields := diff(t, before, after).Parts["goods"].Changed[0].Fields
			require.Equal(t, test.derived, fields["amount"].Derived)
			require.False(t, fields["price"].Derived)
			require.False(t, fields["quantity"].Derived)
		})
	}
}

func TestDiffLimitsLines(t *testing.T) {
	before, after := &order{Document: entity.NewDocument()}, &order{}
	*after = *before
	for i := range objecthistory.MaxLines + 20 {
		after.Goods = append(after.Goods, goodsLine{LineID: id.New(), LineNo: i + 1, ItemID: id.New()})
	}
	goods := diff(t, before, after).Parts["goods"]
	require.Len(t, goods.Added, objecthistory.MaxLines)
	require.Equal(t, 20, goods.Omitted)
}

func TestDiffRefusesAnotherModel(t *testing.T) {
	_, err := differ().Diff(&order{}, &goodsLine{})
	require.ErrorContains(t, err, "cannot compare")
}
