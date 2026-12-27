package work_order_automotive_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	auto "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/work_order_automotive"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

type limits map[id.ID]auto.Limit

func (l limits) Limits(context.Context, id.ID) (map[id.ID]auto.Limit, error) { return l, nil }

func TestOrderKeepsToWhatIsAgreed(t *testing.T) {
	t.Parallel()
	line, item := id.New(), id.New()
	agreed := limits{line: {ItemID: item, Quantity: 20000, Price: 1000, Total: 2000}}
	for _, tt := range []struct {
		name   string
		store  limits
		change func(*work_order.WorkOrder)
		ok     bool
	}{
		{"as agreed", agreed, func(*work_order.WorkOrder) {}, true},
		{"cheaper", agreed, func(o *work_order.WorkOrder) { o.Works[0].Price, o.Works[0].Total = 900, 1800 }, true},
		{"dropped", agreed, func(o *work_order.WorkOrder) { o.Works = nil }, true},
		{"no request", nil, func(o *work_order.WorkOrder) { o.Works[0].Price = 5000 }, true},
		{"free extra", agreed, func(o *work_order.WorkOrder) {
			o.Goods = append(o.Goods, work_order.GoodsLine{LineID: id.New(), ItemID: id.New()})
		}, true},
		{"dearer", agreed, func(o *work_order.WorkOrder) { o.Works[0].Price++ }, false},
		{"more", agreed, func(o *work_order.WorkOrder) { o.Works[0].Quantity++ }, false},
		{"tax on top", agreed, func(o *work_order.WorkOrder) { o.Works[0].Total++ }, false},
		{"another work", agreed, func(o *work_order.WorkOrder) { o.Works[0].ItemID = id.New() }, false},
		{"paid extra", agreed, func(o *work_order.WorkOrder) {
			o.Goods = append(o.Goods, work_order.GoodsLine{LineID: id.New(), ItemID: id.New(), Total: 1})
		}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			o := &work_order.WorkOrder{Document: entity.NewDocument(), Works: []work_order.WorkLine{{LineID: line, ItemID: item, Quantity: 20000, Price: 1000, Total: 2000}}}
			tt.change(o)
			err := auto.KeepAgreed(tt.store)(t.Context(), o, nil)
			if tt.ok {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, "AUTO_NOT_AGREED")
			}
		})
	}
}
