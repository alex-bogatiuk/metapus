package customer_order

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/posting"
)

// CodeClosed is the code of the error that refuses a posting which would
// change what a closed order awaits or holds.
const CodeClosed = "CUSTOMER_ORDER_CLOSED"

// ClosedOrders tells which of the orders are closed as they are stored; the
// configuration's storage implements it
// (infrastructure/storage/postgres/customer_order_repo).
type ClosedOrders interface {
	Closed(ctx context.Context, orders []id.ID) (map[id.ID]bool, error)
}

// ControlAwaited is the control of the customer orders register
// (Register.Control). A closed order awaits nothing: closing cancels what is
// left (ApplyState), so no posting may leave it awaiting anything again,
// such as an issue unposted, marked for deletion or reposted with less.
func ControlAwaited(orders ClosedOrders) func(context.Context, posting.Postable, []customer_orders.Movement) error {
	return func(ctx context.Context, doc posting.Postable, balances []customer_orders.Movement) error {
		var held []id.ID
		for _, b := range balances {
			if b.Quantity != 0 {
				held = append(held, b.CustomerOrderID)
			}
		}
		return refuseClosed(ctx, orders, doc, held)
	}
}

// ControlReserve is the control of the stock register: a closed order holds
// no reserve, as closing releases it, so no posting may give it some again.
func ControlReserve(orders ClosedOrders) func(context.Context, posting.Postable, []stock.Movement) error {
	return func(ctx context.Context, doc posting.Postable, balances []stock.Movement) error {
		var held []id.ID
		for _, b := range balances {
			if b.CustomerOrderID != stock.Free() && b.Quantity != 0 {
				held = append(held, b.CustomerOrderID)
			}
		}
		return refuseClosed(ctx, orders, doc, held)
	}
}

// refuseClosed refuses the posting of doc when an order of held is closed.
// The order doc closes itself is closed by doc, whose row is written after
// the registers: what it is left with is what changed while it was closing,
// counted under its locks.
func refuseClosed(ctx context.Context, orders ClosedOrders, doc posting.Postable, held []id.ID) error {
	self, _ := doc.(*CustomerOrder)
	var others []id.ID
	seen := map[id.ID]bool{}
	for _, order := range held {
		if self == nil || order != self.ID {
			if !seen[order] {
				seen[order] = true
				others = append(others, order)
			}
			continue
		}
		if self.Status.Closed() {
			return apperror.NewBusinessRule(CodeClosed, "Пока заказ закрывался, отгрузки или резерв по нему изменились. Закройте заказ ещё раз")
		}
	}
	if len(others) == 0 {
		return nil
	}
	closed, err := orders.Closed(ctx, others)
	if err != nil {
		return err
	}
	for _, order := range others {
		if closed[order] {
			return apperror.NewBusinessRule(CodeClosed, "Заказ покупателя закрыт: его отгрузки и резерв больше не меняются. Чтобы изменить их, откройте заказ снова")
		}
	}
	return nil
}
