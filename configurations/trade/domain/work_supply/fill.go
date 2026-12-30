package work_supply

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// ForWorkOrder fills a new customer order with all the goods and materials of
// the work order that the workshop does not have yet, for the same organization
// and customer. The prices stay
// empty: the customer pays for the work order.
func ForWorkOrder(reader Reader, access Access) func(context.Context, *work_order.WorkOrder, *customer_order.CustomerOrder) error {
	return func(ctx context.Context, source *work_order.WorkOrder, order *customer_order.CustomerOrder) error {
		need, err := readNeed(ctx, reader, access, source.ID)
		if err != nil {
			return err
		}
		other, err := reader.Order(ctx, source.ID)
		if err != nil {
			return err
		}
		if other != nil {
			return hasOrder(ctx, other.ID)
		}
		order.OrganizationID, order.CustomerID, order.CurrencyID = &need.OrganizationID, need.CustomerID, source.CurrencyID
		if source.WarehouseID != nil {
			order.WarehouseID = new(*source.WarehouseID)
		}
		return fill(ctx, access, need, order, nil)
	}
}

// FillOrder fills the lines of an order with what its work order needs now.
// The lines the stored order has already stay the same lines, with their
// reserve: it is taken from the free stock already.
func FillOrder(reader Reader, access Access) func(context.Context, *customer_order.CustomerOrder) error {
	return func(ctx context.Context, order *customer_order.CustomerOrder) error {
		if order.WorkOrderID == nil {
			return apperror.NewValidation("Выберите заказ-наряд, чтобы заполнить товары").WithDetail("field", "workOrderId")
		}
		need, err := readNeed(ctx, reader, access, *order.WorkOrderID)
		if err != nil {
			return err
		}
		stored, err := reader.Order(ctx, *order.WorkOrderID)
		if err != nil {
			return err
		}
		var kept map[int]OrderLine
		if stored != nil {
			may, err := access.MayReadOrder(ctx, stored.ID)
			if err != nil {
				return err
			}
			if !may {
				return hasOrder(ctx, stored.ID)
			}
			kept = make(map[int]OrderLine, len(stored.Lines))
			for _, line := range stored.Lines {
				kept[line.WorkOrderLine] = line
			}
		}
		return fill(ctx, access, need, order, kept)
	}
}

func readNeed(ctx context.Context, reader Reader, access Access, workOrder id.ID) (*Need, error) {
	may, err := access.MayReadWorkOrder(ctx, workOrder)
	if err != nil {
		return nil, err
	}
	if !may {
		return nil, apperror.NewForbidden("Нет прав видеть товары и материалы заказ-наряда")
	}
	need, err := known(reader.WorkOrder(ctx, workOrder))
	if err != nil {
		return nil, err
	}
	if !need.Active() {
		return nil, apperror.NewBusinessRule(CodeSupplied, "Заказ-наряд закрыт, отменён или помечен на удаление: заказывать для него нечего")
	}
	if len(need.Lines) == 0 {
		return nil, apperror.NewValidation("В заказ-наряде нет товаров и материалов")
	}
	return need, nil
}

func fill(ctx context.Context, access Access, need *Need, order *customer_order.CustomerOrder, kept map[int]OrderLine) error {
	free, err := freeStock(ctx, access, need, order)
	if err != nil {
		return err
	}
	order.Goods = make([]customer_order.GoodsLine, 0, len(need.Lines))
	for _, needed := range need.Lines {
		line := customer_order.GoodsLine{
			LineID:           id.New(),
			LineNo:           len(order.Goods) + 1,
			ItemID:           needed.ItemID,
			CharacteristicID: analytics.CopyPtr(needed.CharacteristicID),
			ItemKind:         item.Goods,
			Quantity:         needed.Quantity - needed.Issued,
			WorkOrderLine:    new(needed.Code),
		}
		stored, ok := kept[needed.Code]
		if ok = ok && stored.ItemID == needed.ItemID && same(stored.CharacteristicID, needed.CharacteristicID); ok {
			line.Quantity += stored.Fulfilled // the line stays as big as what it has given
			line.LineID, line.Code, line.Reserve = stored.LineID, stored.Code, min(stored.Reserve, line.Quantity)
		}
		if !line.Quantity.IsPositive() {
			continue
		}
		if !ok {
			k := ItemKey{needed.ItemID, analytics.RefOf(needed.CharacteristicID)}
			line.Reserve = max(0, min(line.Quantity, free[k]))
			free[k] -= line.Reserve
		}
		order.Goods = append(order.Goods, line)
	}
	if len(order.Goods) == 0 {
		return apperror.NewBusinessRule(CodeSupplied, "Всё, что нужно по наряду, уже выдали в цех: заказывать нечего")
	}
	return nil
}

// freeStock is what new lines can reserve at once: nothing for a user who may
// not see the stock or without a warehouse. Series-tracked balances are not
// auto-reserved without an explicit batch choice.
func freeStock(ctx context.Context, access Access, need *Need, order *customer_order.CustomerOrder) (map[ItemKey]types.Quantity, error) {
	free := map[ItemKey]types.Quantity{}
	if id.IsNil(order.Warehouse()) || !access.MayReadStock(ctx, need.OrganizationID) {
		return free, nil
	}
	items := make([]id.ID, len(need.Lines))
	for i, line := range need.Lines {
		items[i] = line.ItemID
	}
	balances, err := stock.Register.Balances(ctx, accumulation.Filter{
		"organization_id": need.OrganizationID, "warehouse_id": order.Warehouse(), "item_id": items, "customer_order_id": stock.Free(),
	})
	if err != nil {
		return nil, err
	}
	for _, b := range balances {
		if !id.IsNil(b.SeriesID) {
			continue
		}
		free[ItemKey{b.ItemID, b.CharacteristicID}] += b.Quantity
	}
	return free, nil
}
