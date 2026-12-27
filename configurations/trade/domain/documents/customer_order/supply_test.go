package customer_order

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

func TestValidateSupply(t *testing.T) {
	workOrder := new(id.New())
	for _, tt := range []struct {
		name      string
		workOrder *id.ID
		goods     []GoodsLine
		want      string // empty: the order is right
	}{
		{name: "an ordinary order", goods: []GoodsLine{{Price: 100}}},
		{name: "each its line", workOrder: workOrder, goods: []GoodsLine{{WorkOrderLine: new(1)}, {WorkOrderLine: new(2)}}},
		{name: "no work order chosen", workOrder: new(id.Nil()), want: "Выберите заказ-наряд"},
		{name: "a line without a work order", goods: []GoodsLine{{LineNo: 1, WorkOrderLine: new(1)}}, want: "Строка 1"},
		{name: "a line left out", workOrder: workOrder, goods: []GoodsLine{{LineNo: 1}}, want: "укажите код строки"},
		{name: "one line twice", workOrder: workOrder, goods: []GoodsLine{{WorkOrderLine: new(1)}, {LineNo: 2, WorkOrderLine: new(1)}}, want: "Строка 2: строка наряда 1 уже есть"},
		{name: "a price", workOrder: workOrder, goods: []GoodsLine{{WorkOrderLine: new(1), Price: 1}}, want: "очистите цену"},
		{name: "an amount", workOrder: workOrder, goods: []GoodsLine{{WorkOrderLine: new(1), Amount: 1}}, want: "очистите цену"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := (&CustomerOrder{WorkOrderID: tt.workOrder, Goods: tt.goods}).validateSupply()
			if tt.want == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tt.want)
		})
	}
}
