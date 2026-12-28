package order_desk

import (
	"testing"

	"github.com/stretchr/testify/require"

	binauto "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/storage_bin_automotive"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func qty(n int64) types.Quantity { return types.NewQuantityFromInt64Scaled(n * types.QuantityScale) }

func TestDistributeSupplyAndEvaluateReadiness(t *testing.T) {
	t.Parallel()
	itemA, itemB := id.New(), id.New()

	tests := []struct {
		name      string
		lines     []LineInput
		reserved  map[id.ID]types.Quantity
		placed    map[id.ID]types.Quantity
		wantLine  []Readiness
		wantOrder OrderReadiness
	}{
		{
			name: "splits reserve and placed across duplicate item lines in code order",
			lines: []LineInput{
				{Code: 20, ItemID: itemA, Ordered: qty(3), Awaited: qty(3)},
				{Code: 10, ItemID: itemA, Ordered: qty(2), Awaited: qty(2)},
			},
			reserved:  map[id.ID]types.Quantity{itemA: qty(3)},
			placed:    map[id.ID]types.Quantity{itemA: qty(1)},
			wantLine:  []Readiness{ReadinessReady, ReadinessPartialReady},
			wantOrder: OrderPartial,
		},
		{
			name: "all awaited reserved means order ready",
			lines: []LineInput{
				{Code: 1, ItemID: itemA, Ordered: qty(2), Awaited: qty(2)},
				{Code: 2, ItemID: itemB, Ordered: qty(1), Awaited: qty(1)},
			},
			reserved:  map[id.ID]types.Quantity{itemA: qty(2), itemB: qty(1)},
			wantLine:  []Readiness{ReadinessReady, ReadinessReady},
			wantOrder: OrderReady,
		},
		{
			name: "in supply and needs order",
			lines: []LineInput{
				{Code: 1, ItemID: itemA, Ordered: qty(2), Awaited: qty(2)},
				{Code: 2, ItemID: itemB, Ordered: qty(3), Awaited: qty(3)},
			},
			placed:    map[id.ID]types.Quantity{itemA: qty(2), itemB: qty(1)},
			wantLine:  []Readiness{ReadinessInSupply, ReadinessPartialSupply},
			wantOrder: OrderWaiting,
		},
		{
			name: "all shipped",
			lines: []LineInput{
				{Code: 1, ItemID: itemA, Ordered: qty(2), Awaited: 0},
			},
			wantLine:  []Readiness{ReadinessShipped},
			wantOrder: OrderShipped,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := DistributeSupply(tt.lines, tt.reserved, tt.placed)
			require.Len(t, got, len(tt.wantLine))
			for i, w := range tt.wantLine {
				require.Equal(t, w, got[i].Readiness)
			}
			require.Equal(t, tt.wantOrder, EvaluateOrder(got))
		})
	}
}

func TestBinPickerPriorityAndExclusions(t *testing.T) {
	t.Parallel()
	itemID := id.New()
	binDefect, binWorkshop, binTires := id.New(), id.New(), id.New()
	binPickup, binStorage, binReceiving, binPlain := id.New(), id.New(), id.New(), id.New()

	input := map[id.ID][]BinStock{
		itemID: {
			{BinID: nil, BinName: "Вне ячеек", Quantity: qty(2)},
			{BinID: &binDefect, BinCode: "D1", BinName: "Брак", Zone: binauto.ZoneDefect, Quantity: qty(10)},
			{BinID: &binWorkshop, BinCode: "W1", BinName: "Ремзона", Zone: binauto.ZoneWorkshop, Quantity: qty(10)},
			{BinID: &binTires, BinCode: "T1", BinName: "Шины", Zone: binauto.ZoneTires, Quantity: qty(10)},
			{BinID: &binPlain, BinCode: "Z1", BinName: "Прочая", Zone: "", Quantity: qty(1)},
			{BinID: &binReceiving, BinCode: "R1", BinName: "Приёмка", Zone: binauto.ZoneReceiving, Quantity: qty(1)},
			{BinID: &binStorage, BinCode: "S1", BinName: "Хранение", Zone: binauto.ZoneStorage, Quantity: qty(2)},
			{BinID: &binPickup, BinCode: "P1", BinName: "Выдача", Zone: binauto.ZonePickup, Quantity: qty(1)},
		},
	}
	picker := NewBinPicker(input)

	// First line takes 4 units: 1 pickup + 2 storage + 1 receiving.
	alloc1, rem1 := picker.Pick(itemID, qty(4))
	require.Equal(t, types.Quantity(0), rem1)
	require.Len(t, alloc1, 3)
	require.Equal(t, binPickup, *alloc1[0].Bin.BinID)
	require.Equal(t, qty(1), alloc1[0].Quantity)
	require.Equal(t, binStorage, *alloc1[1].Bin.BinID)
	require.Equal(t, qty(2), alloc1[1].Quantity)
	require.Equal(t, binReceiving, *alloc1[2].Bin.BinID)
	require.Equal(t, qty(1), alloc1[2].Quantity)

	// Second line takes 4 units: 1 plain + 2 outside bins, 1 remaining unpicked (defect/workshop/tires excluded!).
	alloc2, rem2 := picker.Pick(itemID, qty(4))
	require.Equal(t, qty(1), rem2)
	require.Len(t, alloc2, 2)
	require.Equal(t, binPlain, *alloc2[0].Bin.BinID)
	require.Equal(t, qty(1), alloc2[0].Quantity)
	require.Nil(t, alloc2[1].Bin.BinID)
	require.Equal(t, qty(2), alloc2[1].Quantity)

	// Verify defensive copy: original input slice was not mutated.
	require.Equal(t, qty(1), input[itemID][7].Quantity)
}
