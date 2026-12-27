package work_supply

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// The server names a work order's line only when one alone can be meant.
func TestPickLines(t *testing.T) {
	oil, pads := id.New(), id.New()
	need := &Need{Lines: []NeedLine{{Code: 1, ItemID: oil, Quantity: 2}, {Code: 2, ItemID: oil, Quantity: 4}, {Code: 3, ItemID: pads, Quantity: 1}}}
	line := func(item id.ID, quantity types.Quantity, code int) customer_order.GoodsLine {
		l := customer_order.GoodsLine{ItemID: item, Quantity: quantity}
		if code != 0 {
			l.WorkOrderLine = &code
		}
		return l
	}
	for _, tt := range []struct {
		name  string
		goods []customer_order.GoodsLine
		want  []int // 0 is left for the user
	}{
		{"the only line of the item", []customer_order.GoodsLine{line(pads, 1, 0)}, []int{3}},
		{"the only line that needs enough", []customer_order.GoodsLine{line(oil, 3, 0)}, []int{2}},
		{"either of two", []customer_order.GoodsLine{line(oil, 2, 0)}, []int{0}},
		{"the one not supplied yet", []customer_order.GoodsLine{line(oil, 1, 2), line(oil, 1, 0)}, []int{2, 1}},
		{"a line named later is taken too", []customer_order.GoodsLine{line(oil, 1, 0), line(oil, 1, 1)}, []int{2, 1}},
		{"each its own", []customer_order.GoodsLine{line(oil, 4, 0), line(oil, 2, 0)}, []int{2, 1}},
		{"an item nobody needs", []customer_order.GoodsLine{line(id.New(), 1, 0)}, []int{0}},
		{"no third line", []customer_order.GoodsLine{line(pads, 1, 3), line(pads, 1, 0)}, []int{3, 0}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			order := &customer_order.CustomerOrder{Goods: tt.goods}
			pickLines(need, order)
			got := make([]int, len(order.Goods))
			for i, l := range order.Goods {
				if l.WorkOrderLine != nil {
					got[i] = *l.WorkOrderLine
				}
			}
			require.Equal(t, tt.want, got)
		})
	}
}
