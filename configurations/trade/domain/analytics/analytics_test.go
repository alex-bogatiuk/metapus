package analytics_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

type stubItems map[id.ID]item.Classification

func (s stubItems) Items(_ context.Context, ids []id.ID) (map[id.ID]item.Classification, error) {
	out := make(map[id.ID]item.Classification, len(ids))
	for _, itemID := range ids {
		if info, ok := s[itemID]; ok {
			out[itemID] = info
		}
	}
	return out, nil
}

type stubReader struct {
	chars    map[id.ID]analytics.Characteristic
	series   map[id.ID]analytics.Series
	holdings map[id.ID]analytics.SerialHolding
}

func (s stubReader) Characteristics(_ context.Context, ids []id.ID) (map[id.ID]analytics.Characteristic, error) {
	out := make(map[id.ID]analytics.Characteristic, len(ids))
	for _, cid := range ids {
		if c, ok := s.chars[cid]; ok {
			out[cid] = c
		}
	}
	return out, nil
}

func (s stubReader) Series(_ context.Context, ids []id.ID) (map[id.ID]analytics.Series, error) {
	out := make(map[id.ID]analytics.Series, len(ids))
	for _, sid := range ids {
		if sr, ok := s.series[sid]; ok {
			out[sid] = sr
		}
	}
	return out, nil
}

func (s stubReader) SerialHoldings(_ context.Context, ids []id.ID) (map[id.ID]analytics.SerialHolding, error) {
	out := make(map[id.ID]analytics.SerialHolding, len(ids))
	for _, sid := range ids {
		if h, ok := s.holdings[sid]; ok {
			out[sid] = h
		}
	}
	return out, nil
}

type stubDoc struct {
	id    id.ID
	lines []analytics.Line
}

func (d stubDoc) GetID() id.ID                  { return d.id }
func (d stubDoc) AnalyticsLines() []analytics.Line { return d.lines }

func opt(on bool) analytics.Enabled {
	return func(context.Context) (bool, error) { return on, nil }
}

func qty(n int64) types.Quantity { return types.Quantity(n * types.QuantityScale) }

func ptr(v id.ID) *id.ID { return &v }

func TestSaveAndCheck_AllFourCombinations(t *testing.T) {
	t.Parallel()

	itemPlain := id.New()
	itemTracked := id.New()
	itemSerial := id.New()
	itemOther := id.New()
	serviceItem := id.New()

	charA := id.New()
	charB := id.New()
	charForeign := id.New()
	charDeleted := id.New()

	seriesA1 := id.New()
	seriesNoChar := id.New()
	seriesB1 := id.New()
	seriesForeign := id.New()
	seriesSerial1 := id.New()
	seriesSerial2 := id.New()
	seriesDeleted := id.New()

	items := stubItems{
		itemPlain:   {Kind: item.Goods, Unit: "шт"},
		itemTracked: {Kind: item.Goods, Unit: "шт", UseCharacteristics: true, UseSeries: true},
		itemSerial:  {Kind: item.Goods, Unit: "шт", UseSeries: true, SerialNumbers: true},
		itemOther:   {Kind: item.Goods, Unit: "шт", UseCharacteristics: true, UseSeries: true},
		serviceItem: {Kind: item.Service, Unit: "усл."},
	}
	reader := stubReader{
		chars: map[id.ID]analytics.Characteristic{
			charA:       {OwnerID: itemTracked, Name: "A"},
			charB:       {OwnerID: itemTracked, Name: "B"},
			charForeign: {OwnerID: itemOther, Name: "Чужая"},
			charDeleted: {OwnerID: itemTracked, Name: "Удалённая", DeletionMark: true},
		},
		series: map[id.ID]analytics.Series{
			seriesA1:      {OwnerID: itemTracked, CharacteristicID: ptr(charA), Name: "001"},
			seriesNoChar:  {OwnerID: itemTracked, Name: "BATCH-NOCHAR"},
			seriesB1:      {OwnerID: itemTracked, CharacteristicID: ptr(charB), Name: "003"},
			seriesForeign: {OwnerID: itemOther, Name: "FOREIGN"},
			seriesSerial1: {OwnerID: itemSerial, Name: "SN-001"},
			seriesSerial2: {OwnerID: itemSerial, Name: "SN-002"},
			seriesDeleted: {OwnerID: itemTracked, CharacteristicID: ptr(charA), Name: "OLD", DeletionMark: true},
		},
	}

	type lineSpec struct {
		itemID         id.ID
		itemKind       item.Kind
		qty            types.Quantity
		char           *id.ID
		series         *id.ID
		requireSeries  bool
		checkSerialQty bool
		allowZeroOne   bool
	}
	tests := []struct {
		name     string
		charOn   bool
		seriesOn bool
		saving   bool
		stored   analytics.StoredSet
		give     []lineSpec
		wantCode string
		wantChar *id.ID // checked on line 0 when non-nil check needed
		wantClr  bool   // expects line 0 char cleared to nil
	}{
		{
			name:   "both OFF allows plain and tracked items without analytics",
			saving: true,
			give:   []lineSpec{{itemID: itemTracked, qty: qty(5), requireSeries: true}},
		},
		{
			name:     "both OFF preserves valid stored char on save",
			saving:   true,
			give:     []lineSpec{{itemID: itemTracked, qty: qty(5), char: ptr(charA)}},
			wantChar: ptr(charA),
		},
		{
			name:    "both OFF clears stale foreign char on save when item changed",
			saving:  true,
			give:    []lineSpec{{itemID: itemTracked, qty: qty(5), char: ptr(charForeign)}},
			wantClr: true,
		},
		{
			name:     "char ON series OFF requires characteristic on tracked item",
			charOn:   true,
			saving:   true,
			give:     []lineSpec{{itemID: itemTracked, qty: qty(2), requireSeries: true}},
			wantCode: analytics.CodeCharacteristicRequired,
		},
		{
			name:   "char ON series OFF accepts valid characteristic without series",
			charOn: true,
			saving: true,
			give:   []lineSpec{{itemID: itemTracked, qty: qty(2), char: ptr(charA), requireSeries: true}},
		},
		{
			name:     "char ON rejects characteristic on plain item",
			charOn:   true,
			saving:   true,
			give:     []lineSpec{{itemID: itemPlain, qty: qty(2), char: ptr(charA)}},
			wantCode: analytics.CodeCharacteristicNotUsed,
		},
		{
			name:     "char ON rejects foreign characteristic",
			charOn:   true,
			saving:   true,
			give:     []lineSpec{{itemID: itemTracked, qty: qty(2), char: ptr(charForeign)}},
			wantCode: analytics.CodeCharacteristicMismatch,
		},
		{
			name:   "char ON allows already-referenced deletion-marked characteristic on re-save",
			charOn: true,
			saving: true,
			stored: analytics.StoredSet{Characteristics: map[id.ID]bool{charDeleted: true}},
			give:   []lineSpec{{itemID: itemTracked, qty: qty(2), char: ptr(charDeleted)}},
		},
		{
			name:     "char OFF series ON requires series when RequireSeries is true",
			seriesOn: true,
			saving:   true,
			give:     []lineSpec{{itemID: itemTracked, qty: qty(3), requireSeries: true}},
			wantCode: analytics.CodeSeriesRequired,
		},
		{
			name:     "char OFF series ON allows empty series when RequireSeries is false (orders)",
			seriesOn: true,
			saving:   true,
			give:     []lineSpec{{itemID: itemTracked, qty: qty(3), requireSeries: false}},
		},
		{
			name:     "char OFF series ON accepts series without characteristic",
			seriesOn: true,
			saving:   true,
			give:     []lineSpec{{itemID: itemTracked, qty: qty(3), series: ptr(seriesNoChar), requireSeries: true}},
		},
		{
			name:     "char ON series ON accepts matching char + series",
			charOn:   true,
			seriesOn: true,
			saving:   true,
			give:     []lineSpec{{itemID: itemTracked, qty: qty(10), char: ptr(charA), series: ptr(seriesA1), requireSeries: true}},
		},
		{
			name:     "char ON series ON rejects series belonging to another characteristic",
			charOn:   true,
			seriesOn: true,
			saving:   true,
			give:     []lineSpec{{itemID: itemTracked, qty: qty(10), char: ptr(charA), series: ptr(seriesB1), requireSeries: true}},
			wantCode: analytics.CodeSeriesMismatch,
		},
		{
			name:     "char ON series ON rejects series on plain item",
			charOn:   true,
			seriesOn: true,
			saving:   true,
			give:     []lineSpec{{itemID: itemPlain, qty: qty(1), series: ptr(seriesA1)}},
			wantCode: analytics.CodeSeriesNotUsed,
		},
		{
			name:     "series ON rejects foreign series",
			seriesOn: true,
			saving:   true,
			give:     []lineSpec{{itemID: itemTracked, qty: qty(1), series: ptr(seriesForeign)}},
			wantCode: analytics.CodeSeriesMismatch,
		},
		{
			name:     "serial number requires quantity == 1",
			seriesOn: true,
			saving:   true,
			give:     []lineSpec{{itemID: itemSerial, qty: qty(2), series: ptr(seriesSerial1), requireSeries: true, checkSerialQty: true}},
			wantCode: analytics.CodeSerialQuantity,
		},
		{
			name:     "serial number accepts quantity == 1",
			seriesOn: true,
			saving:   true,
			give:     []lineSpec{{itemID: itemSerial, qty: qty(1), series: ptr(seriesSerial1), requireSeries: true, checkSerialQty: true}},
		},
		{
			name:     "serial number rejects duplicate serial in same document",
			seriesOn: true,
			saving:   true,
			give: []lineSpec{
				{itemID: itemSerial, qty: qty(1), series: ptr(seriesSerial1), requireSeries: true, checkSerialQty: true},
				{itemID: itemSerial, qty: qty(1), series: ptr(seriesSerial1), requireSeries: true, checkSerialQty: true},
			},
			wantCode: analytics.CodeSerialDuplicate,
		},
		{
			name:     "serial stock count permits actual == 0 or 1 and rejects 2",
			seriesOn: true,
			saving:   true,
			give:     []lineSpec{{itemID: itemSerial, qty: qty(0), series: ptr(seriesSerial1), allowZeroOne: true}},
		},
		{
			name:     "serial stock count rejects actual == 2",
			seriesOn: true,
			saving:   true,
			give:     []lineSpec{{itemID: itemSerial, qty: qty(2), series: ptr(seriesSerial1), allowZeroOne: true}},
			wantCode: analytics.CodeSerialQuantity,
		},
		{
			name:     "service line never requires characteristic or series",
			charOn:   true,
			seriesOn: true,
			saving:   true,
			give:     []lineSpec{{itemID: serviceItem, itemKind: item.Service, qty: qty(1), requireSeries: true}},
		},
		{
			name:     "post check allows deletion-marked series already on document",
			charOn:   true,
			seriesOn: true,
			saving:   false,
			give:     []lineSpec{{itemID: itemTracked, qty: qty(1), char: ptr(charA), series: ptr(seriesDeleted), requireSeries: true}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			chars := make([]*id.ID, len(tt.give))
			sers := make([]*id.ID, len(tt.give))
			lines := make([]analytics.Line, len(tt.give))
			for i, g := range tt.give {
				chars[i] = analytics.CopyPtr(g.char)
				sers[i] = analytics.CopyPtr(g.series)
				lines[i] = analytics.Line{
					LineNo:               i + 1,
					ItemID:               g.itemID,
					ItemKind:             g.itemKind,
					Quantity:             g.qty,
					Characteristic:       &chars[i],
					Series:               &sers[i],
					RequireSeries:        g.requireSeries,
					CheckSerialQty:       g.checkSerialQty,
					AllowZeroOrOneSerial: g.allowZeroOne,
				}
			}
			doc := stubDoc{id: id.New(), lines: lines}
			storedFn := func(context.Context, id.ID) (analytics.StoredSet, error) { return tt.stored, nil }

			var err error
			if tt.saving {
				err = analytics.Save(t.Context(), items, reader, storedFn, opt(tt.charOn), opt(tt.seriesOn), doc)
			} else {
				err = analytics.Check(t.Context(), items, reader, opt(tt.charOn), opt(tt.seriesOn), doc)
			}

			if tt.wantCode == "" {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
				var appErr *apperror.AppError
				require.ErrorAs(t, err, &appErr)
				require.Equal(t, tt.wantCode, appErr.Code)
			}
			if tt.wantChar != nil {
				require.NotNil(t, chars[0])
				require.Equal(t, *tt.wantChar, *chars[0])
			}
			if tt.wantClr {
				require.Nil(t, chars[0])
			}
		})
	}
}

func TestCheckBalances(t *testing.T) {
	t.Parallel()

	charA := id.New()
	ser1 := id.New()
	reader := stubReader{
		holdings: map[id.ID]analytics.SerialHolding{
			ser1: {SeriesName: "SN-001", ItemName: "Генератор", Total: qty(2)},
		},
	}

	tests := []struct {
		name         string
		charOn       bool
		seriesOn     bool
		checkSerials bool
		give         []analytics.BalanceRow
		wantCode     string
	}{
		{
			name: "zero quantity with char/series passes even when options OFF",
			give: []analytics.BalanceRow{{CharacteristicID: charA, SeriesID: ser1, Quantity: 0}},
		},
		{
			name:     "non-zero characteristic balance fails when char option OFF",
			seriesOn: true,
			give:     []analytics.BalanceRow{{CharacteristicID: charA, Quantity: qty(5)}},
			wantCode: analytics.CodeCharacteristicsDisabled,
		},
		{
			name:     "non-zero series balance fails when series option OFF",
			charOn:   true,
			give:     []analytics.BalanceRow{{SeriesID: ser1, Quantity: qty(1)}},
			wantCode: analytics.CodeSeriesDisabled,
		},
		{
			name:         "serial holding > 1 rejected across stock + workshop",
			charOn:       true,
			seriesOn:     true,
			checkSerials: true,
			give:         []analytics.BalanceRow{{SeriesID: ser1, Quantity: qty(1)}},
			wantCode:     analytics.CodeSerialAlreadyInStock,
		},
		{
			name:         "serial check skipped when checkSerials is false",
			charOn:       true,
			seriesOn:     true,
			checkSerials: false,
			give:         []analytics.BalanceRow{{SeriesID: ser1, Quantity: qty(1)}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := analytics.CheckBalances(t.Context(), opt(tt.charOn), opt(tt.seriesOn), reader, tt.give, tt.checkSerials)
			if tt.wantCode == "" {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
				var appErr *apperror.AppError
				require.ErrorAs(t, err, &appErr)
				require.Equal(t, tt.wantCode, appErr.Code)
			}
		})
	}
}

func TestCanDisableGuards(t *testing.T) {
	t.Parallel()

	empty := func(context.Context, int) ([]analytics.OccupiedItem, error) { return nil, nil }
	many := func(context.Context, int) ([]analytics.OccupiedItem, error) {
		return []analytics.OccupiedItem{
			{ItemName: "Шина 1", Reason: "склад"},
			{ItemName: "Шина 2", Reason: "склад"},
			{ItemName: "Шина 3", Reason: "цех"},
			{ItemName: "Шина 4", Reason: "заказы"},
			{ItemName: "Шина 5", Reason: "склад"},
			{ItemName: "Шина 6", Reason: "склад"},
		}, nil
	}

	require.NoError(t, analytics.CanDisableCharacteristics(empty)(t.Context()))
	require.NoError(t, analytics.CanDisableSeries(empty)(t.Context()))

	errChar := analytics.CanDisableCharacteristics(many)(t.Context())
	require.Error(t, errChar)
	var appChar *apperror.AppError
	require.ErrorAs(t, errChar, &appChar)
	require.Equal(t, analytics.CodeCharacteristicsInUse, appChar.Code)
	require.Contains(t, appChar.Message, "«Шина 1» (склад)")
	require.Contains(t, appChar.Message, "и другие")

	errSer := analytics.CanDisableSeries(many)(t.Context())
	require.Error(t, errSer)
	var appSer *apperror.AppError
	require.ErrorAs(t, errSer, &appSer)
	require.Equal(t, analytics.CodeSeriesInUse, appSer.Code)
	require.Contains(t, appSer.Message, "«Шина 3» (цех)")
	require.Contains(t, appSer.Message, "и другие")
}
