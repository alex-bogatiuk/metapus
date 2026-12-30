package goods_issue

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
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
	if err := mayReadLines(ctx, readers, order); err != nil {
		return err
	}
	issue.CustomerID, issue.WarehouseID, issue.CurrencyID = order.CustomerID, copyReference(order.WarehouseID), order.CurrencyID
	issue.CustomerOrderID, issue.VATMode = &order.ID, order.VATMode
	issue.OrganizationID = copyReference(order.OrganizationID)
	issue.PayerID = copyReference(order.PayerID)
	issue.ContractID = copyReference(order.ContractID)

	lines, err := unshipped(ctx, order)
	if err != nil {
		return err
	}
	issue.Goods = lines
	if len(issue.Goods) == 0 {
		// One text for every reason: the status may be hidden from the reader.
		return apperror.NewValidation("По заказу покупателя нечего отгружать. Накладную можно создать, если заказ проведён, находится в работе и отгружен не полностью")
	}
	return nil
}

// UnshippedTotal is what the lines the order still awaits cost, with VAT. It
// needs a reader who may see what they await.
func UnshippedTotal(ctx context.Context, readers LineReaders, order *customer_order.CustomerOrder) (types.MinorUnits, error) {
	if err := mayReadLines(ctx, readers, order); err != nil {
		return 0, err
	}
	lines, err := unshipped(ctx, order)
	if err != nil {
		return 0, err
	}
	var total types.MinorUnits
	for _, line := range lines {
		if total += line.Total; total.IsNegative() {
			return 0, apperror.NewValidation("Сумма заказа превышает допустимое значение")
		}
	}
	return total, nil
}

func mayReadLines(ctx context.Context, readers LineReaders, order *customer_order.CustomerOrder) error {
	if order.OrganizationID == nil {
		return apperror.NewValidation("У заказа покупателя не указана организация")
	}
	may, err := readers.MayReadLines(ctx, order.ID, *order.OrganizationID)
	if err == nil && !may {
		err = apperror.NewForbidden("Нет прав видеть, что ждёт отгрузки по строкам заказа покупателя")
	}
	return err
}

// unshipped are the lines of an issue that ships everything the order still
// awaits: none unless the order is in progress. When specific batches are
// already reserved for this order in stock, each reserved batch produces its
// own line; any remaining unreserved quantity stays without a pre-selected
// batch so the user explicitly picks free batches.
func unshipped(ctx context.Context, order *customer_order.CustomerOrder) ([]GoodsLine, error) {
	awaited, err := customer_orders.Register.Balances(ctx, accumulation.Filter{"customer_order_id": order.ID})
	if err != nil {
		return nil, err
	}
	left := map[orderLine]types.Quantity{}
	for _, b := range awaited {
		left[orderLine{b.OrderLine, b.ItemID, b.CharacteristicID}] += b.Quantity
	}
	reserved, err := stock.Register.Balances(ctx, accumulation.Filter{"organization_id": *order.OrganizationID, "warehouse_id": order.Warehouse(), "customer_order_id": order.ID})
	if err != nil {
		return nil, err
	}
	type itemChar struct {
		item id.ID
		char id.ID
	}
	type reservedBatch struct {
		series id.ID
		qty    types.Quantity
	}
	byItemChar := map[itemChar][]reservedBatch{}
	for _, b := range reserved {
		if !b.Quantity.IsPositive() {
			continue
		}
		ic := itemChar{b.ItemID, b.CharacteristicID}
		byItemChar[ic] = append(byItemChar[ic], reservedBatch{series: b.SeriesID, qty: b.Quantity})
	}
	for ic := range byItemChar {
		slices.SortFunc(byItemChar[ic], func(a, b reservedBatch) int {
			return cmp.Compare(a.series.String(), b.series.String())
		})
	}

	var lines []GoodsLine
	for _, line := range order.Goods {
		if order.Status != order_state.InProgress {
			break
		}
		charID := analytics.RefOf(line.CharacteristicID)
		quantity := min(line.Quantity, left[orderLine{customer_orders.Line(line.Code), line.ItemID, charID}])
		if !quantity.IsPositive() {
			continue
		}
		amount, err := pricing.RestAmount(line.Price, line.Amount, line.Quantity, quantity)
		if err != nil {
			return nil, apperror.NewInternal(fmt.Errorf("amount left of order line %d: %w", line.Code, err))
		}
		// Saving the issue calculates the tax again from the amount.
		tax, err := proportion.Of(line.VATAmount, quantity, line.Quantity)
		if err != nil {
			return nil, apperror.NewInternal(fmt.Errorf("tax left of order line %d: %w", line.Code, err))
		}

		type slicePart struct {
			series  *id.ID
			qty     types.Quantity
			reserve types.Quantity
		}
		var parts []slicePart
		ic := itemChar{line.ItemID, charID}
		batches := byItemChar[ic]
		remQty := quantity

		if line.SeriesID != nil {
			// Order line already named a specific series: take reserve of that exact series first.
			var fromRes types.Quantity
			for i := range batches {
				if batches[i].series == *line.SeriesID && batches[i].qty.IsPositive() {
					take := min(remQty, batches[i].qty)
					batches[i].qty -= take
					fromRes += take
				}
			}
			parts = append(parts, slicePart{series: analytics.CopyPtr(line.SeriesID), qty: quantity, reserve: fromRes})
		} else {
			// Consume reserved batches (deterministic order). If multiple reserved batches
			// exist with non-nil series, emit one line per reserved batch.
			for i := range batches {
				if !remQty.IsPositive() {
					break
				}
				if !batches[i].qty.IsPositive() {
					continue
				}
				take := min(remQty, batches[i].qty)
				batches[i].qty -= take
				remQty -= take
				if !id.IsNil(batches[i].series) {
					parts = append(parts, slicePart{series: analytics.PtrOf(batches[i].series), qty: take, reserve: take})
				} else {
					// Non-series reserve: combine with any unreserved remainder into one line.
					parts = append(parts, slicePart{series: nil, qty: take + remQty, reserve: take})
					remQty = 0
				}
			}
			if remQty.IsPositive() {
				parts = append(parts, slicePart{series: nil, qty: remQty, reserve: 0})
			}
		}
		byItemChar[ic] = batches

		remAmt, remTax := amount, tax
		for idx, p := range parts {
			var pAmt, pTax types.MinorUnits
			if idx == len(parts)-1 {
				pAmt, pTax = remAmt, remTax
			} else {
				if pAmt, err = proportion.Of(amount, p.qty, quantity); err != nil {
					return nil, apperror.NewInternal(fmt.Errorf("split issue amount line %d: %w", line.Code, err))
				}
				if pTax, err = proportion.Of(tax, p.qty, quantity); err != nil {
					return nil, apperror.NewInternal(fmt.Errorf("split issue tax line %d: %w", line.Code, err))
				}
				remAmt -= pAmt
				remTax -= pTax
			}
			pTotal := pAmt
			if order.VATMode == vat.OnTop {
				pTotal += pTax
			}
			lines = append(lines, GoodsLine{
				LineID: id.New(), LineNo: len(lines) + 1,
				ItemID:           line.ItemID,
				CharacteristicID: analytics.CopyPtr(line.CharacteristicID),
				SeriesID:         p.series,
				ItemKind:         line.ItemKind, Unit: line.Unit, TimeNorm: line.TimeNorm, Tariff: line.Tariff,
				Quantity: p.qty, Reserve: p.reserve, Price: line.Price, Amount: pAmt,
				VATRateID: copyReference(line.VATRateID), VATAmount: pTax, Total: pTotal,
				OrderLine: new(line.Code),
			})
		}
	}
	return lines, nil
}

func copyReference(reference *id.ID) *id.ID {
	if reference == nil {
		return nil
	}
	return new(*reference)
}
