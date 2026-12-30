package goods_receipt

import (
	"context"
	"fmt"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/demand"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/supplier_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// ForCustomerOrder fills a goods receipt of what the customer order lacks, for
// a purchase made without a supplier order. Each line is under the order, so it
// arrives reserved. The supplier and purchase prices are the user's to fill.
func ForCustomerOrder(reader demand.Reader, access demand.Access) func(context.Context, *customer_order.CustomerOrder, *GoodsReceipt) error {
	return func(ctx context.Context, order *customer_order.CustomerOrder, receipt *GoodsReceipt) error {
		lines, err := demand.OfOrder(ctx, reader, access, order)
		if err != nil {
			return err
		}
		if len(lines) == 0 {
			// One text for every reason: the status may be hidden from the reader.
			return apperror.NewValidation("Под заказ покупателя нечего закупать. Накладную можно создать, если заказ проведён, находится в работе и ждёт товар, который ещё не зарезервирован и не заказан поставщику")
		}
		receipt.WarehouseID, receipt.CurrencyID, receipt.OrganizationID = order.Warehouse(), order.CurrencyID, new(*order.OrganizationID)
		for i, line := range lines {
			receipt.Goods = append(receipt.Goods, GoodsLine{
				LineID: id.New(), LineNo: i + 1,
				ItemID:           line.Item,
				CharacteristicID: analytics.PtrOf(line.Characteristic),
				Quantity:         line.Quantity,
				CustomerOrderID:  &order.ID,
			})
		}
		return nil
	}
}

// SupplierOrders reads what the user may receive by supplier orders.
type SupplierOrders interface {
	// InTurn reads the orders with their lines, the oldest first.
	InTurn(ctx context.Context, orders []id.ID) ([]*supplier_order.SupplierOrder, error)
}

// SupplierOrderAccess tells what a user may see of supplier orders.
type SupplierOrderAccess interface {
	LineReaders
	// MayReadAwaited is about what the orders of an organization await.
	MayReadAwaited(ctx context.Context, organization id.ID) bool
	// Readable are those of the orders the user may read, with their goods and
	// prices.
	Readable(ctx context.Context, orders []id.ID) ([]id.ID, error)
}

// Sources are what a receipt of ordered goods is filled from.
type Sources struct {
	Demand        demand.Reader
	Orders        SupplierOrders
	Access        SupplierOrderAccess
	Taxes         vat.Reader
	Organizations settlement_parties.Reader
}

// FromSupplierOrder fills a goods receipt with what the supplier order still
// awaits, at its prices. A line bought for a customer order arrives reserved for
// it, as much as that order still needs; the rest of the line arrives free.
func FromSupplierOrder(from Sources) func(context.Context, *supplier_order.SupplierOrder, *GoodsReceipt) error {
	return func(ctx context.Context, order *supplier_order.SupplierOrder, receipt *GoodsReceipt) error {
		if order.OrganizationID == nil {
			return apperror.NewValidation("У заказа поставщику не указана организация")
		}
		may, err := from.Access.MayReadLines(ctx, order.ID, *order.OrganizationID)
		if err != nil {
			return err
		}
		if !may {
			return errAwaitedHidden()
		}
		receipt.SupplierID, receipt.WarehouseID, receipt.CurrencyID, receipt.VATMode = order.SupplierID, order.WarehouseID, order.CurrencyID, order.VATMode
		receipt.OrganizationID = new(*order.OrganizationID)
		if order.ContractID != nil {
			receipt.ContractID = new(*order.ContractID)
		}
		awaited, err := supplier_orders.Register.Balances(ctx, accumulation.Filter{"supplier_order_id": order.ID})
		if err != nil {
			return err
		}
		if err := receipt.bring(ctx, from, []*supplier_order.SupplierOrder{order}, awaited); err != nil {
			return err
		}
		if len(receipt.Goods) == 0 {
			// One text for every reason: the status may be hidden from the reader.
			return apperror.NewValidation("По заказу поставщику нечего принимать. Накладную можно создать, если заказ проведён, находится в работе и поступил не полностью")
		}
		return nil
	}
}

// FillSupplierOrders fills the lines with everything the supplier still has to
// bring to the document's warehouse, by all its orders, the oldest first.
func FillSupplierOrders(from Sources) func(context.Context, *GoodsReceipt) error {
	return func(ctx context.Context, receipt *GoodsReceipt) error {
		if receipt.OrganizationID == nil {
			var err error
			if receipt.OrganizationID, err = settlement_parties.DefaultOrganization(ctx, from.Organizations); err != nil {
				return err
			}
		}
		if id.IsNil(receipt.SupplierID) {
			return apperror.NewValidation("Выберите поставщика, чтобы заполнить товары по его заказам").WithDetail("field", "supplierId")
		}
		if id.IsNil(receipt.WarehouseID) {
			return apperror.NewValidation("Выберите склад, чтобы заполнить товары по заказам поставщику").WithDetail("field", "warehouseId")
		}
		if !from.Access.MayReadAwaited(ctx, *receipt.OrganizationID) {
			return errAwaitedHidden()
		}
		awaited, err := supplier_orders.Register.Balances(ctx, accumulation.Filter{
			"organization_id": *receipt.OrganizationID, "supplier_id": receipt.SupplierID, "warehouse_id": receipt.WarehouseID,
		})
		if err != nil {
			return err
		}
		var ids []id.ID
		seen := map[id.ID]bool{}
		for _, b := range awaited {
			if !seen[b.SupplierOrderID] {
				seen[b.SupplierOrderID] = true
				ids = append(ids, b.SupplierOrderID)
			}
		}
		if len(ids) > 0 {
			if ids, err = from.Access.Readable(ctx, ids); err != nil {
				return err
			}
			orders, err := from.Orders.InTurn(ctx, ids)
			if err != nil {
				return err
			}
			if err := receipt.bring(ctx, from, orders, awaited); err != nil {
				return err
			}
		}
		if len(receipt.Goods) == 0 {
			return apperror.NewValidation("Этот поставщик ничего не должен привезти на выбранный склад: нет заказов в работе или всё уже поступило")
		}
		return nil
	}
}

func errAwaitedHidden() error {
	return apperror.NewForbidden("Нет прав видеть, что ещё не поступило по заказам поставщику")
}

// bring makes the receipt's lines of what the orders' lines await, then counts
// their tax. A line is split when its customer order needs only a part of it.
func (e *GoodsReceipt) bring(ctx context.Context, from Sources, orders []*supplier_order.SupplierOrder, awaited []supplier_orders.Movement) error {
	type orderLine struct {
		order id.ID
		line  string
		item  id.ID
		char  id.ID
	}
	left := map[orderLine]types.Quantity{}
	var customers []id.ID
	for _, b := range awaited {
		left[orderLine{b.SupplierOrderID, b.OrderLine, b.ItemID, b.CharacteristicID}] += b.Quantity
		if b.CustomerOrderID != supplier_orders.ForStock() {
			customers = append(customers, b.CustomerOrderID)
		}
	}
	need := map[demand.Key]demand.Supply{}
	if len(customers) > 0 {
		var err error
		if need, err = from.Demand.Supply(ctx, *e.OrganizationID, customers...); err != nil {
			return err
		}
	}
	// Prices are the order's only in its currency and with its way of VAT.
	terms := e.VATTerms()
	terms.Lines = nil
	if _, err := vat.Fill(ctx, from.Taxes, terms); err != nil {
		return err
	}
	for _, order := range orders {
		priced := order.CurrencyID == e.CurrencyID && order.VATMode == e.VATMode
		for _, line := range order.Goods {
			charID := analytics.RefOf(line.CharacteristicID)
			quantity := left[orderLine{order.ID, supplier_orders.Line(line.Code), line.ItemID, charID}]
			if !quantity.IsPositive() {
				continue
			}
			base := GoodsLine{
				ItemID:            line.ItemID,
				CharacteristicID:  analytics.CopyPtr(line.CharacteristicID),
				SupplierOrderID:   &order.ID,
				SupplierOrderLine: new(line.Code),
				PlacedOrderID:     line.CustomerOrderID,
			}
			var amount types.MinorUnits
			if priced {
				base.Price, base.VATRateID = line.UnitPrice(), line.VATRateID
				var err error
				if amount, err = pricing.RestAmount(line.UnitPrice(), line.Amount, line.Quantity, quantity); err != nil {
					return apperror.NewInternal(fmt.Errorf("amount left of supplier order line %d: %w", line.Code, err))
				}
			}
			var reserved types.Quantity
			if line.CustomerOrderID != nil {
				key := demand.Key{Order: *line.CustomerOrderID, Item: line.ItemID, Characteristic: charID}
				supply := need[key]
				reserved = min(quantity, supply.Unreserved())
				supply.Reserved += reserved
				need[key] = supply
			}
			var free types.MinorUnits
			if reserved != quantity {
				var err error
				if free, err = pricing.RestAmount(line.UnitPrice(), amount, quantity, quantity-reserved); err != nil {
					return apperror.NewInternal(fmt.Errorf("amount of supplier order line %d that arrives free: %w", line.Code, err))
				}
			}
			if reserved.IsPositive() {
				e.add(base, reserved, amount-free, line.CustomerOrderID)
			}
			if quantity > reserved {
				e.add(base, quantity-reserved, free, nil)
			}
		}
	}
	return vat.Apply(ctx, from.Taxes, e.VATTerms())
}

func (e *GoodsReceipt) add(line GoodsLine, quantity types.Quantity, amount types.MinorUnits, customerOrder *id.ID) {
	line.LineID, line.LineNo = id.New(), len(e.Goods)+1
	line.Quantity, line.Amount, line.CustomerOrderID = quantity, amount, customerOrder
	e.Goods = append(e.Goods, line)
}
