package customer_order

import (
	"context"
	"fmt"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/line_codes"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

// An order with a WorkOrderID supplies that work order (обеспечивающий заказ):
// it reserves and buys what the repair needs as any order does, and the
// work order consumes it, when it is closed or through the workshop (package work_supply). The customer owes for the
// work order, so the order itself has no prices, takes no payments and is not
// shipped by a goods issue.

// CodeForWorkOrder is the code of the error that refuses to ship or to pay for
// an order that supplies a work order.
const CodeForWorkOrder = "CUSTOMER_ORDER_FOR_WORK_ORDER"

// validateSupply checks what an order that supplies a work order says of its
// lines; whether the work order has them is work_supply's check.
func (e *CustomerOrder) validateSupply() error {
	if e.WorkOrderID != nil && id.IsNil(*e.WorkOrderID) {
		return apperror.NewValidation("Выберите заказ-наряд или оставьте поле пустым").WithDetail("field", "workOrderId")
	}
	supplied := make(map[int]bool, len(e.Goods))
	for i, line := range e.Goods {
		field := func(name string) string { return fmt.Sprintf("goods[%d].%s", i, name) }
		switch {
		case e.WorkOrderID == nil && line.WorkOrderLine == nil:
			continue
		case e.WorkOrderID == nil:
			return apperror.NewValidation(fmt.Sprintf("Строка %d: строку наряда можно указать только в заказе с заказ-нарядом", line.LineNo)).WithDetail("field", field("workOrderLine"))
		case line.WorkOrderLine == nil:
			return apperror.NewValidation(fmt.Sprintf("Строка %d: укажите код строки товара или материала из заказ-наряда", line.LineNo)).WithDetail("field", field("workOrderLine"))
		case supplied[*line.WorkOrderLine]:
			return apperror.NewValidation(fmt.Sprintf("Строка %d: строка наряда %d уже есть в заказе. Объедините строки", line.LineNo, *line.WorkOrderLine)).WithDetail("field", field("workOrderLine"))
		case !line.Price.IsZero() || !line.Amount.IsZero() || !line.Tariff.IsZero():
			return apperror.NewValidation(fmt.Sprintf("Строка %d: очистите цену и сумму. Покупатель платит по заказ-наряду", line.LineNo)).WithDetail("field", field("price"))
		}
		supplied[*line.WorkOrderLine] = true
	}
	return nil
}

// SaveSupply is BeforeSave of an order that supplies a work order: its lines
// have codes and its state moves it as any order's, but it has no prices.
func SaveSupply(ctx context.Context, statuses order_state.Statuses, codes line_codes.Source, order *CustomerOrder) error {
	if err := AssignCodes(ctx, codes, order); err != nil {
		return err
	}
	if err := ApplyState(ctx, statuses, order); err != nil {
		return err
	}
	return RecordState(ctx, order, time.Now())
}

// CheckNotSupplying refuses to ship an order that supplies a work order:
// the work order takes its goods, and an issue would take them twice.
func CheckNotSupplying(ctx context.Context, orders StoredOrders, order *id.ID) error {
	if order == nil {
		return nil
	}
	stored, err := orders.Stored(ctx, []id.ID{*order})
	if err != nil {
		return err
	}
	if stored[*order].Supplies {
		return apperror.NewBusinessRule(CodeForWorkOrder, "Заказ обеспечивает заказ-наряд: его товары заберёт сам наряд. Расходная накладная по нему не нужна").
			WithDetail("field", "customerOrderId")
	}
	return nil
}

// RefusePayment refuses to settle such an order with the customer.
func RefusePayment() error {
	return apperror.NewBusinessRule(CodeForWorkOrder, "Заказ обеспечивает заказ-наряд. Оплату покупателя введите по самому наряду")
}
