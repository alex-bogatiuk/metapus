package work_supply

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_orders"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Two lines of one item share what there is of it, and each quantity has one
// source.
func TestSpread(t *testing.T) {
	oil, here, there, orderID := id.New(), id.New(), id.New(), id.New()
	type q = types.Quantity
	need := func(lines ...NeedLine) *Need {
		for i := range lines {
			lines[i].Code, lines[i].ItemID = i+1, oil
		}
		return &Need{Lines: lines}
	}
	order := func(awaited ...q) *Order {
		o := &Order{ID: orderID, Moves: true}
		for i, a := range awaited {
			o.Lines = append(o.Lines, OrderLine{WorkOrderLine: i + 1, ItemID: oil, Quantity: a})
		}
		return o
	}
	held := func(warehouse, order id.ID, quantity q) stock.Movement {
		return stock.Movement{WarehouseID: warehouse, ItemID: oil, CustomerOrderID: order, Quantity: quantity}
	}
	free := func(warehouse id.ID, quantity q) stock.Movement { return held(warehouse, stock.Free(), quantity) }
	placed := func(quantity q) []supplier_orders.Movement {
		return []supplier_orders.Movement{{ItemID: oil, CustomerOrderID: orderID, Quantity: quantity}}
	}
	type want struct{ reserved, placed, free, lacking, unordered, here, there q }
	for _, tt := range []struct {
		name    string
		need    *Need
		order   *Order
		has     Holdings
		want    []want
		surplus []Surplus
	}{
		{
			"one free stock serves two lines once", need(NeedLine{Quantity: 4}, NeedLine{Quantity: 4}), nil,
			Holdings{Stock: []stock.Movement{free(here, 5)}},
			[]want{{free: 4, unordered: 4, here: 4}, {free: 1, lacking: 3, unordered: 4, here: 1}}, nil,
		},
		{
			"another warehouse supplies the whole, not the issue", need(NeedLine{Quantity: 4}), nil,
			Holdings{Stock: []stock.Movement{free(here, 1), free(there, 3)}},
			[]want{{free: 4, unordered: 4, here: 1, there: 3}}, nil,
		},
		{
			"a reserve elsewhere may be replaced from here", need(NeedLine{Quantity: 4}), order(4),
			Holdings{Stock: []stock.Movement{held(there, orderID, 4), free(here, 4)}},
			[]want{{reserved: 4, here: 4, there: 4}}, nil,
		},
		{
			"the free stock goes first to the line nothing supplies", need(NeedLine{Quantity: 2}, NeedLine{Quantity: 2}), order(2, 0),
			Holdings{Stock: []stock.Movement{free(here, 2)}, Placed: placed(2)},
			[]want{{placed: 2}, {free: 2, unordered: 2, here: 2}}, nil,
		},
		{
			"what is on its way may be replaced by the free stock", need(NeedLine{Quantity: 2}), order(2),
			Holdings{Stock: []stock.Movement{free(here, 5)}, Placed: placed(2)},
			[]want{{placed: 2, free: 2, here: 2}}, nil,
		},
		{
			"what the workshop has is not needed again", need(NeedLine{Quantity: 5, Issued: 3}, NeedLine{Quantity: 1, Issued: 1}), nil,
			Holdings{Stock: []stock.Movement{free(here, 9)}},
			[]want{{free: 2, unordered: 2, here: 2}, {}}, nil,
		},
		{
			"the order holds more than is needed", need(NeedLine{Quantity: 1}), order(1),
			Holdings{Stock: []stock.Movement{held(here, orderID, 3)}, Placed: placed(2)},
			[]want{{reserved: 1, here: 1}},
			[]Surplus{{ItemID: oil, Reserved: 2, Placed: 2}},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			lines, surplus := Spread(tt.need, tt.order, tt.has)
			atHere, atThere := From(lines, tt.has, here), From(lines, tt.has, there)
			got := make([]want, len(lines))
			for i, l := range lines {
				got[i] = want{l.Reserved, l.Placed, l.Free, l.Lacking, l.Unordered, atHere[i], atThere[i]}
			}
			require.Equal(t, tt.want, got)
			require.Equal(t, tt.surplus, surplus)
		})
	}
}
