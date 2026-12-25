package goods_issue

import (
	"context"
	"fmt"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/proportion"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// FromCustomerOrder fills a goods issue that ships the customer order: the
// order's customer, settlement references, warehouse, currency and VAT. It takes
// what each line of the order still awaits, from the order's reserve first. An order with nothing left to
// ship gives no issue, and only an order in progress awaits shipment: an
// unposted issue would leave a closed order awaiting what it had shipped,
// and a reader who may not see the status gets nothing.
// The fill shows what each line awaits, so it needs a reader who may see
// that (LineReaders).
func FromCustomerOrder(readers LineReaders) func(context.Context, *customer_order.CustomerOrder, *GoodsIssue) error {
	return func(ctx context.Context, order *customer_order.CustomerOrder, issue *GoodsIssue) error {
		return fromCustomerOrder(ctx, readers, order, issue)
	}
}

func fromCustomerOrder(ctx context.Context, readers LineReaders, order *customer_order.CustomerOrder, issue *GoodsIssue) error {
	if order.OrganizationID == nil {
		return apperror.NewValidation("У заказа покупателя не указана организация")
	}
	if may, err := readers.MayReadLines(ctx, order.ID, *order.OrganizationID); err != nil {
		return err
	} else if !may {
		return apperror.NewForbidden("Нет прав видеть, что ждёт отгрузки по строкам заказа покупателя")
	}
	issue.CustomerID, issue.WarehouseID, issue.CurrencyID = order.CustomerID, order.WarehouseID, order.CurrencyID
	issue.CustomerOrderID, issue.VATMode = &order.ID, order.VATMode
	issue.OrganizationID = copyReference(order.OrganizationID)
	issue.PayerID = copyReference(order.PayerID)
	issue.ContractID = copyReference(order.ContractID)

	awaited, err := customer_orders.Register.Balances(ctx, accumulation.Filter{"customer_order_id": order.ID})
	if err != nil {
		return err
	}
	left := map[orderLine]types.Quantity{}
	for _, b := range awaited {
		left[orderLine{b.OrderLine, b.ItemID}] += b.Quantity
	}
	reserved, err := stock.Register.Balances(ctx, accumulation.Filter{"organization_id": *order.OrganizationID, "warehouse_id": order.WarehouseID, "customer_order_id": order.ID})
	if err != nil {
		return err
	}
	reserve := map[id.ID]types.Quantity{}
	for _, b := range reserved {
		reserve[b.ItemID] += b.Quantity
	}

	for _, line := range order.Goods {
		if order.Status != order_state.InProgress {
			break
		}
		quantity := min(line.Quantity, left[orderLine{customer_orders.Line(line.Code), line.ItemID}])
		if !quantity.IsPositive() {
			continue
		}
		fromReserve := max(min(quantity, reserve[line.ItemID]), 0)
		reserve[line.ItemID] -= fromReserve
		amount, err := pricing.RestAmount(line.Price, line.Amount, line.Quantity, quantity)
		if err != nil {
			return apperror.NewInternal(fmt.Errorf("amount left of order line %d: %w", line.Code, err))
		}
		// Saving the issue calculates the tax again from the amount.
		tax, err := proportion.Of(line.VATAmount, quantity, line.Quantity)
		if err != nil {
			return apperror.NewInternal(fmt.Errorf("tax left of order line %d: %w", line.Code, err))
		}
		total := amount
		if order.VATMode == vat.OnTop {
			total += tax
		}
		issue.Goods = append(issue.Goods, GoodsLine{
			LineID: id.New(), LineNo: len(issue.Goods) + 1, ItemID: line.ItemID,
			Quantity: quantity, Reserve: fromReserve, Price: line.Price, Amount: amount,
			VATRateID: copyReference(line.VATRateID), VATAmount: tax, Total: total,
			OrderLine: new(line.Code),
		})
	}
	if len(issue.Goods) == 0 {
		// One text for every reason: the status may be hidden from the reader.
		return apperror.NewValidation("По заказу покупателя нечего отгружать. Накладную можно создать, если заказ проведён, находится в работе и отгружен не полностью")
	}
	return nil
}

func copyReference(reference *id.ID) *id.ID {
	if reference == nil {
		return nil
	}
	return new(*reference)
}
