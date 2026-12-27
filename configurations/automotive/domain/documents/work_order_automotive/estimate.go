package work_order_automotive

import (
	"context"
	"fmt"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Limit is what the client has agreed to pay for a line of the order: the
// terms of the estimate, or the stored ones for a line entered before it.
type Limit struct {
	ItemID   id.ID
	Quantity types.Quantity
	Price    types.MinorUnits
	Total    types.MinorUnits
}

type Estimates interface {
	// Limits gives the limits of the lines, nil for an order without a request.
	Limits(ctx context.Context, order id.ID) (map[id.ID]Limit, error)
}

// KeepAgreed holds an order with a repair request to what the client has
// agreed to. Work can be done for less or dropped here; new work and a higher
// price go through the estimate.
func KeepAgreed(store Estimates) func(context.Context, *work_order.WorkOrder, *Reception) error {
	return func(ctx context.Context, o *work_order.WorkOrder, _ *Reception) error {
		limits, err := store.Limits(ctx, o.ID)
		if err != nil || limits == nil {
			return err
		}
		check := func(part string, i int, line id.ID, now Limit) error {
			agreed, ok := limits[line]
			switch {
			case !ok && now.Total == 0:
				return nil
			case !ok:
				return apperror.NewBusinessRule("AUTO_NOT_AGREED", fmt.Sprintf("%s, строка %d. Клиент не согласовал эту позицию. Добавьте её в смету заявки на ремонт и перенесите в наряд после согласования", part, i+1))
			case now.ItemID != agreed.ItemID || now.Quantity > agreed.Quantity || now.Price > agreed.Price || now.Total > agreed.Total:
				return apperror.NewBusinessRule("AUTO_NOT_AGREED", fmt.Sprintf("%s, строка %d. Позиция, количество или цена отличаются от согласованных. Согласуйте изменение в смете заявки на ремонт", part, i+1))
			}
			return nil
		}
		for i, l := range o.Works {
			if err := check("Работы и услуги", i, l.LineID, Limit{l.ItemID, l.Quantity, l.Price, l.Total}); err != nil {
				return err
			}
		}
		for i, l := range o.Goods {
			if err := check("Товары", i, l.LineID, Limit{l.ItemID, l.Quantity, l.Price, l.Total}); err != nil {
				return err
			}
		}
		return nil
	}
}
