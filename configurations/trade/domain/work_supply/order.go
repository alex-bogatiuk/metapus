package work_supply

import (
	"context"
	"fmt"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// PrepareOrder runs before a customer order is saved, ahead of its state and
// of its own row; stored is the order as it is stored, nil for a new one. It
// locks the work order, names the lines the user left without one and clears
// what an order without prices has no use for. An order that supplies no work
// order is left alone.
func PrepareOrder(ctx context.Context, reader Reader, access Access, order, stored *customer_order.CustomerOrder) error {
	if stored != nil && !same(order.WorkOrderID, stored.WorkOrderID) {
		return apperror.NewValidation("Заказ-наряд выбирают при создании заказа. Чтобы обеспечить другой наряд, создайте новый заказ").
			WithDetail("field", "workOrderId")
	}
	if order.WorkOrderID == nil {
		return nil
	}
	need, err := lockNeed(ctx, reader, *order.WorkOrderID)
	if err != nil {
		return err
	}
	may, err := access.MayReadWorkOrder(ctx, *order.WorkOrderID)
	if err != nil {
		return err
	}
	if stored == nil && !may {
		return unknownWorkOrder()
	}
	// The pick shows what the work order needs.
	if may {
		pickLines(need, order)
	}
	order.PriceTypeID, order.VATMode, order.TotalAmount = nil, vat.None, 0
	for i := range order.Goods {
		order.Goods[i].VATRateID, order.Goods[i].VATAmount, order.Goods[i].Total = nil, 0, 0
	}
	return nil
}

// CheckOrder is the check of a customer order whose status is known: before it
// is saved and, once more, before it is posted. A closed order supplies
// nothing more, so nothing is asked of it.
func CheckOrder(ctx context.Context, reader Reader, order *customer_order.CustomerOrder) error {
	if order.WorkOrderID == nil || order.Status.Closed() {
		return nil
	}
	need, err := lockNeed(ctx, reader, *order.WorkOrderID)
	if err != nil {
		return err
	}
	if err := checkOnly(ctx, reader, order); err != nil {
		return err
	}
	if !need.Active() {
		return checkNoMore(ctx, order)
	}
	if order.OrganizationID == nil || *order.OrganizationID != need.OrganizationID {
		return apperror.NewValidation("Организация заказа должна быть такой же, как в заказ-наряде").WithDetail("field", "organizationId")
	}
	if order.CustomerID != need.CustomerID {
		return apperror.NewValidation("Покупатель должен быть таким же, как заказчик в заказ-наряде").WithDetail("field", "customerId")
	}
	stored, err := reader.OrderLines(ctx, order.ID)
	if err != nil {
		return err
	}
	fulfilled := make(map[int]types.Quantity, len(stored))
	for _, line := range stored {
		fulfilled[line.Code] = line.Fulfilled
	}
	for i, line := range order.Goods {
		refuse := func(field, text string) error {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: %s", line.LineNo, text)).WithDetail("field", fmt.Sprintf("goods[%d].%s", i, field))
		}
		if !pricing.Stocked(line.ItemKind) {
			return refuse("itemId", "в заказе для наряда могут быть только товары. Работы и услуги укажите в самом наряде")
		}
		if line.WorkOrderLine == nil {
			continue // CustomerOrder.Validate asks for it
		}
		needed, ok := need.line(*line.WorkOrderLine)
		switch {
		case !ok:
			return refuse("workOrderLine", fmt.Sprintf("в заказ-наряде нет товара или материала с кодом строки %d", *line.WorkOrderLine))
		case needed.ItemID != line.ItemID:
			return refuse("itemId", fmt.Sprintf("в строке наряда %d другая номенклатура", needed.Code))
		case !same(needed.CharacteristicID, line.CharacteristicID):
			return refuse("characteristicId", fmt.Sprintf("в строке наряда %d другая характеристика", needed.Code))
		case line.Quantity > needed.Quantity:
			return refuse("quantity", fmt.Sprintf("количество больше, чем в строке наряда %d", needed.Code))
		case line.Quantity-fulfilled[line.Code]+needed.Issued > needed.Quantity:
			return refuse("quantity", fmt.Sprintf("для строки наряда %d часть товара уже выдали в цех, заказать можно не больше %s", needed.Code,
				(needed.Quantity-needed.Issued+fulfilled[line.Code]).String()))
		}
	}
	return nil
}

// CheckRestored refuses to take the deletion mark off an order while another
// one supplies its work order. It runs after the order's row is written, too
// late to lock the work order's: two orders restored at once meet again in
// CheckOrder, which posts neither until one is deleted.
func CheckRestored(ctx context.Context, reader Reader, order *customer_order.CustomerOrder) error {
	if order.WorkOrderID == nil || order.Status.Closed() {
		return nil
	}
	return checkOnly(ctx, reader, order)
}

func checkOnly(ctx context.Context, reader Reader, order *customer_order.CustomerOrder) error {
	other, err := reader.Another(ctx, *order.WorkOrderID, order.ID)
	if err != nil || other == nil {
		return err
	}
	return hasOrder(ctx, *other)
}

// checkNoMore lets an order whose work order needs nothing more stay as it is
// or be cut, but not grow: a repost must not demand goods nobody will consume.
func checkNoMore(ctx context.Context, order *customer_order.CustomerOrder) error {
	movements, err := customer_orders.Register.Movements(ctx, order.ID)
	if err != nil {
		return err
	}
	type key struct {
		line       string
		item, char id.ID
	}
	demanded := map[key]types.Quantity{}
	for _, m := range movements {
		if m.RecordType == entity.RecordTypeReceipt {
			demanded[key{m.OrderLine, m.ItemID, m.CharacteristicID}] += m.Quantity
		}
	}
	for _, line := range order.Goods {
		if line.Quantity > demanded[key{customer_orders.Line(line.Code), line.ItemID, analytics.RefOf(line.CharacteristicID)}] {
			return apperror.NewBusinessRule(CodeSupplied, "Заказ-наряд уже закрыт, отменён или помечен на удаление: товары ему больше не нужны. Завершите или отмените этот заказ")
		}
	}
	return nil
}

// pickLines names the work order's line for each line without one when only
// one can be meant: it has the same item, no other line of the order supplies
// it and, of several, it alone needs enough.
func pickLines(need *Need, order *customer_order.CustomerOrder) {
	taken := make(map[int]bool, len(order.Goods))
	for _, line := range order.Goods {
		if line.WorkOrderLine != nil {
			taken[*line.WorkOrderLine] = true
		}
	}
	for i := range order.Goods {
		line := &order.Goods[i]
		if line.WorkOrderLine != nil {
			continue
		}
		var fits, whole []int
		for _, needed := range need.Lines {
			if needed.ItemID != line.ItemID || !same(needed.CharacteristicID, line.CharacteristicID) || taken[needed.Code] {
				continue
			}
			fits = append(fits, needed.Code)
			if needed.Quantity-needed.Issued >= line.Quantity {
				whole = append(whole, needed.Code)
			}
		}
		if len(fits) > 1 {
			fits = whole
		}
		if len(fits) == 1 {
			line.WorkOrderLine = &fits[0]
			taken[fits[0]] = true
		}
	}
}

func lockNeed(ctx context.Context, reader Reader, workOrder id.ID) (*Need, error) {
	return known(reader.LockWorkOrder(ctx, workOrder))
}

func known(need *Need, err error) (*Need, error) {
	if err == nil && need == nil {
		err = unknownWorkOrder()
	}
	return need, err
}

func unknownWorkOrder() error {
	return apperror.NewValidation("Выберите заказ-наряд, который вам доступен").WithDetail("field", "workOrderId")
}

func hasOrder(ctx context.Context, order id.ID) error {
	name, err := orderName(ctx, order)
	if err != nil {
		return err
	}
	return apperror.NewBusinessRule(CodeSupplied, name+" по этому наряду уже есть. Добавьте товары в него или сначала завершите его").
		WithDetail("field", "workOrderId")
}

func same(a, b *id.ID) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}
