package adjustments

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func pieces(n int64) types.Quantity { return types.Quantity(n * types.QuantityScale) }

// However a line is divided, its shares add up to it.
func TestSharesAddUpToTheLine(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		mode  vat.Mode
		line  State
		parts []int64
	}{
		"tax included": {vat.Included, State{Quantity: pieces(3), Price: 3333, Amount: 9999, VATAmount: 1803, Total: 9999}, []int64{1, 1, 1}},
		"tax on top":   {vat.OnTop, State{Quantity: pieces(7), Price: 143, Amount: 1000, VATAmount: 220, Total: 1220}, []int64{2, 4, 1}},
		"no tax":       {vat.None, State{Quantity: pieces(7), Price: 143, Amount: 1000, Total: 1000}, []int64{3, 4}},
		"one kopeck":   {vat.Included, State{Quantity: pieces(3), Amount: 1, Total: 1}, []int64{1, 1, 1}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			left := tt.line
			for _, quantity := range tt.parts {
				part, err := left.share(pieces(quantity), tt.mode)
				require.NoError(t, err)
				require.False(t, part.Amount.IsNegative() || part.VATAmount.IsNegative())
				require.Equal(t, total(part.Amount, part.VATAmount, tt.mode), part.Total)
				left = left.less(part)
			}
			require.Equal(t, State{Price: tt.line.Price}, left)
		})
	}
}

// Returns do not depend on each other; a correction is counted from what came
// before it, and what comes after is counted from it.
func TestOrderOfAdjustments(t *testing.T) {
	t.Parallel()
	at := func(day int) time.Time { return time.Date(2026, 10, day, 10, 0, 0, 0, time.UTC) }
	adjustment := func(day int, correction bool) Adjustment {
		return Adjustment{Ref: entity.NewTypedRef("SalesReturn", id.New()), Date: at(day), Correction: correction}
	}
	invoice := &Invoice{Adjustments: []Adjustment{adjustment(5, false), adjustment(10, true), adjustment(15, false)}}
	require.Len(t, invoice.after(at(3), id.New(), false), 1, "a return only waits for the correction")
	require.Len(t, invoice.after(at(3), id.New(), true), 3, "a correction waits for all of them")
	require.Empty(t, invoice.after(at(12), id.New(), false))
	require.Len(t, invoice.after(at(12), id.New(), true), 1)
	require.Empty(t, invoice.after(at(20), id.New(), true))
}

func TestLineIsFoundByNumberOrTheOnlyItem(t *testing.T) {
	t.Parallel()
	oil, pads := id.New(), id.New()
	line := func(number int, item id.ID, quantity int64) *InvoiceLine {
		return &InvoiceLine{Number: number, ItemID: item, State: State{Quantity: pieces(quantity)}}
	}
	lines := map[int]*InvoiceLine{1: line(1, oil, 2), 2: line(2, oil, 3), 3: line(3, pads, 1), 4: line(4, pads, 0)}
	any := func(*InvoiceLine) bool { return true }
	found, err := find(lines, 0, nil, pads, nil, nil, any)
	require.NoError(t, err)
	require.Equal(t, 3, found.Number, "a spent line is not a choice")
	_, err = find(lines, 0, nil, oil, nil, nil, any)
	require.ErrorContains(t, err, "в нескольких строках")
	found, err = find(lines, 0, new(2), oil, nil, nil, any)
	require.NoError(t, err)
	require.Equal(t, 2, found.Number)
	_, err = find(lines, 0, new(3), oil, nil, nil, any)
	require.ErrorContains(t, err, "другая номенклатура")
	_, err = find(lines, 0, new(9), oil, nil, nil, any)
	require.ErrorContains(t, err, "нет строки 9")
	_, err = find(lines, 0, nil, id.New(), nil, nil, any)
	require.ErrorContains(t, err, "нет в накладной")
}
