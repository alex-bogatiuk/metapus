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

// CodeOtherOrganization is the code of the error that refuses goods of one
// organization held for an order of another.
const CodeOtherOrganization = "CUSTOMER_ORDER_OTHER_ORGANIZATION"

// StoredOrder is what the controls need of an order as it is stored.
type StoredOrder struct {
	OrganizationID id.ID
	Closed         bool
	// Supplies tells an order that supplies a work order.
	Supplies bool
}

// StoredOrders reads orders as they are stored; the configuration's storage
// implements it (infrastructure/storage/postgres/customer_order_repo).
type StoredOrders interface {
	Stored(ctx context.Context, orders []id.ID) (map[id.ID]StoredOrder, error)
}

// holding is what a posting left an order with in an organization.
type holding struct{ order, organization id.ID }

// ControlAwaited is the control of the customer orders register
// (Register.Control). A closed order awaits nothing: closing cancels what is
// left (ApplyState), so no posting may leave it awaiting anything again,
// such as an issue unposted, marked for deletion or reposted with less.
func ControlAwaited(orders StoredOrders) func(context.Context, posting.Postable, []customer_orders.Movement) error {
	return func(ctx context.Context, doc posting.Postable, balances []customer_orders.Movement) error {
		var held []holding
		for _, b := range balances {
			if b.Quantity != 0 {
				held = append(held, holding{b.CustomerOrderID, b.OrganizationID})
			}
		}
		return checkHeld(ctx, orders, doc, held)
	}
}

// ControlReserve is the control of the stock register: a closed order holds
// no reserve, as closing releases it, so no posting may give it some again.
// An order ships its own organization's stock, so it holds no other's.
func ControlReserve(orders StoredOrders) func(context.Context, posting.Postable, []stock.Movement) error {
	return func(ctx context.Context, doc posting.Postable, balances []stock.Movement) error {
		var held []holding
		for _, b := range balances {
			if b.CustomerOrderID != stock.Free() && b.Quantity != 0 {
				held = append(held, holding{b.CustomerOrderID, b.OrganizationID})
			}
		}
		return checkHeld(ctx, orders, doc, held)
	}
}

// checkHeld refuses the posting of doc when an order of held is closed or is
// another organization's. The order doc closes itself is closed by doc, whose
// row is written after the registers: what it is left with is what changed
// while it was closing, counted under its locks.
func checkHeld(ctx context.Context, orders StoredOrders, doc posting.Postable, held []holding) error {
	self, _ := doc.(*CustomerOrder)
	var others []id.ID
	seen := map[id.ID]bool{}
	for _, h := range held {
		if self == nil || h.order != self.ID {
			if !seen[h.order] {
				seen[h.order] = true
				others = append(others, h.order)
			}
			continue
		}
		if self.Status.Closed() {
			return apperror.NewBusinessRule(CodeClosed, "Пока заказ закрывался, отгрузки или резерв по нему изменились. Закройте заказ ещё раз")
		}
		if self.OrganizationID != nil && h.organization != *self.OrganizationID {
			return apperror.NewBusinessRule(CodeOtherOrganization, "Организацию заказа нельзя изменить: по нему уже есть поступления или отгрузки")
		}
	}
	return checkStored(ctx, orders, others, held)
}

// CheckSupplied refuses goods bought in the organization for orders that take
// none: closed ones and those of another organization.
func CheckSupplied(ctx context.Context, orders StoredOrders, organization id.ID, supplied []id.ID) error {
	held := make([]holding, len(supplied))
	for i, order := range supplied {
		held[i] = holding{order, organization}
	}
	return checkStored(ctx, orders, supplied, held)
}

func checkStored(ctx context.Context, orders StoredOrders, others []id.ID, held []holding) error {
	if len(others) == 0 {
		return nil
	}
	stored, err := orders.Stored(ctx, others)
	if err != nil {
		return err
	}
	for _, h := range held {
		order, ok := stored[h.order]
		if !ok {
			continue
		}
		if order.Closed {
			return apperror.NewBusinessRule(CodeClosed, "Заказ покупателя закрыт: его отгрузки и резерв больше не меняются. Чтобы изменить их, откройте заказ снова")
		}
		if order.OrganizationID != h.organization {
			return apperror.NewBusinessRule(CodeOtherOrganization, "Заказ покупателя оформлен на другую организацию")
		}
	}
	return nil
}
