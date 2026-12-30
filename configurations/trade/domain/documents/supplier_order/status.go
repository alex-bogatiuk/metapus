package supplier_order

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/line_codes"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_orders"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/posting"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// CodeClosed refuses a posting that would change what a closed order awaits.
const CodeClosed = "SUPPLIER_ORDER_CLOSED"

// BeforeSave is the order service's last before-create and before-update hook:
// new lines get their codes, and a closed order works out what it cancels.
func BeforeSave(codes line_codes.Source) func(context.Context, *SupplierOrder) error {
	return func(ctx context.Context, order *SupplierOrder) error {
		lines := make([]*int, len(order.Goods))
		for i := range order.Goods {
			lines[i] = &order.Goods[i].Code
		}
		if err := line_codes.Assign(ctx, codes, lines); err != nil {
			return err
		}
		return ApplyStatus(ctx, order)
	}
}

// awaitedLine is what the register awaits by within an order.
type awaitedLine struct {
	line              string
	item, char, order id.ID
}

// ApplyStatus works out from the register how much of each line a closed order
// cancels, so that after its posting it awaits nothing more. RegisterMovements
// then stays a function of the document. An order that is not closed cancels
// nothing, so reopening one awaits the rest again.
func ApplyStatus(ctx context.Context, order *SupplierOrder) error {
	for i := range order.Goods {
		order.Goods[i].Cancelled = 0
	}
	if !order.Status.Closed() {
		return nil
	}
	// Left over once the order is reposted with nothing cancelled: the balance
	// now, less the current posting, plus the new one.
	left := map[awaitedLine]types.Quantity{}
	balances, err := supplier_orders.Register.Balances(ctx, accumulation.Filter{"supplier_order_id": order.ID})
	if err != nil {
		return err
	}
	for _, b := range balances {
		left[awaitedLine{b.OrderLine, b.ItemID, b.CharacteristicID, b.CustomerOrderID}] += b.Quantity
	}
	own, err := supplier_orders.Register.Movements(ctx, order.ID)
	if err != nil {
		return err
	}
	for _, m := range own {
		quantity := m.Quantity
		if m.RecordType == entity.RecordTypeExpense {
			quantity = -quantity
		}
		left[awaitedLine{m.OrderLine, m.ItemID, m.CharacteristicID, m.CustomerOrderID}] -= quantity
	}
	for i := range order.Goods {
		line := &order.Goods[i]
		awaited := line.Awaited()
		rest := awaited + left[awaitedLine{supplier_orders.Line(line.Code), line.ItemID, analytics.RefOf(line.CharacteristicID), supplier_orders.OrderOf(line.CustomerOrderID)}]
		line.Cancelled = max(min(rest, awaited), 0)
	}
	return nil
}

// StoredOrders tells which of the orders are closed as they are stored; the
// configuration's storage implements it
// (infrastructure/storage/postgres/supplier_order_repo).
type StoredOrders interface {
	Closed(ctx context.Context, orders []id.ID) (map[id.ID]bool, error)
}

// ControlAwaited is the control of the supplier orders register
// (Register.Control). A closed order awaits nothing: closing cancels what is
// left, so no posting may leave it awaiting anything again, such as a receipt
// unposted or reposted with less. The order doc closes itself is closed by doc,
// whose row is written after the registers.
func ControlAwaited(orders StoredOrders) func(context.Context, posting.Postable, []supplier_orders.Movement) error {
	return func(ctx context.Context, doc posting.Postable, balances []supplier_orders.Movement) error {
		self, _ := doc.(*SupplierOrder)
		var others []id.ID
		seen := map[id.ID]bool{}
		for _, b := range balances {
			switch {
			case b.Quantity == 0:
			case self != nil && b.SupplierOrderID == self.ID:
				if self.Status.Closed() {
					return apperror.NewBusinessRule(CodeClosed, "Пока заказ закрывался, поступления по нему изменились. Закройте заказ ещё раз")
				}
			case !seen[b.SupplierOrderID]:
				seen[b.SupplierOrderID] = true
				others = append(others, b.SupplierOrderID)
			}
		}
		if len(others) == 0 {
			return nil
		}
		closed, err := orders.Closed(ctx, others)
		if err != nil {
			return err
		}
		if len(closed) > 0 {
			return apperror.NewBusinessRule(CodeClosed, "Заказ поставщику закрыт: поступления по нему больше не меняются. Чтобы изменить их, откройте заказ снова")
		}
		return nil
	}
}
