package work_supply

import (
	"context"
	"fmt"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	state "github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/work_order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// SaveWorkOrder runs before a work order is saved, once its status is known
// and its row is locked. It refuses a change that would leave the supplying
// order without the line it supplies and, for a work order that is closed,
// takes what that order has (Take).
func SaveWorkOrder(ctx context.Context, reader Reader, doc *work_order.WorkOrder) error {
	read := reader.Order
	if doc.Status == state.Closed {
		read = reader.LockOrder
	}
	order, err := read(ctx, doc.ID)
	if err != nil {
		return err
	}
	if order != nil && !order.Moves {
		order = nil // it holds nothing and is checked when it is posted
	}
	issued := map[int]types.Quantity{}
	if order != nil && doc.WorkshopStock {
		need, err := reader.WorkOrder(ctx, doc.ID)
		if err != nil {
			return err
		}
		if need != nil {
			for _, line := range need.Lines {
				issued[line.Code] = line.Issued
			}
		}
	}
	if err := checkWorkOrder(ctx, doc, order, issued); err != nil {
		return err
	}
	return take(ctx, doc, order)
}

// CheckDeletion refuses to mark a work order for deletion while an order
// reserves and awaits goods for it. It runs when the mark is written.
func CheckDeletion(ctx context.Context, reader Reader, doc *work_order.WorkOrder) error {
	order, err := reader.Order(ctx, doc.ID)
	if err != nil || order == nil || !order.Moves {
		return err
	}
	return stillSupplied(ctx, order.ID)
}

// issued is what the workshop has of the lines: the order may await only the
// rest.
func checkWorkOrder(ctx context.Context, doc *work_order.WorkOrder, order *Order, issued map[int]types.Quantity) error {
	if order == nil {
		return nil
	}
	if doc.Status == state.Cancelled {
		return stillSupplied(ctx, order.ID)
	}
	refuse := func(text string) error {
		name, err := orderName(ctx, order.ID)
		if err != nil {
			return err
		}
		return apperror.NewBusinessRule(CodeSupplied, name+" "+text)
	}
	if doc.OrganizationID == nil || *doc.OrganizationID != order.OrganizationID || doc.CustomerID != order.CustomerID {
		return refuse("оформлен на прежних организацию и заказчика. Сначала завершите или отмените его")
	}
	lines := make(map[int]work_order.StockLine)
	for _, line := range doc.StockLines() {
		lines[*line.Code] = line
	}
	for _, ordered := range order.Lines {
		line, ok := lines[ordered.WorkOrderLine]
		if !ok || line.ItemID != ordered.ItemID || !same(line.CharacteristicID, ordered.CharacteristicID) {
			return refuse(fmt.Sprintf("обеспечивает строку с кодом %d. Чтобы удалить её или заменить номенклатуру и характеристику, сначала измените заказ", ordered.WorkOrderLine))
		}
		if line.Quantity < issued[ordered.WorkOrderLine]+ordered.Awaited() {
			return refuse(fmt.Sprintf("обеспечивает строку с кодом %d на большее количество. Сначала уменьшите его в заказе", ordered.WorkOrderLine))
		}
	}
	return nil
}

func stillSupplied(ctx context.Context, order id.ID) error {
	name, err := orderName(ctx, order)
	if err != nil {
		return err
	}
	return apperror.NewBusinessRule(CodeSupplied, name+" ещё держит резерв и ждёт товары для этого наряда. Сначала завершите или отмените его")
}

// take writes down in the lines of a closed work order what it consumes of its
// order: as much as the order's line still awaits, from the reserve first. The
// reserve is the order's in the work order's warehouse, spread over the lines
// by their codes; what it lacks comes from the free stock, and then the order
// awaits that no more either. A work order that is not closed has taken
// nothing, so reopening one gives everything back. Neither has one whose goods
// went through the workshop: the issues took what the order had.
//
// The order's row is locked, so no receipt, supplier order or change of the
// order moves the balances read here before they are posted.
func take(ctx context.Context, doc *work_order.WorkOrder, order *Order) error {
	doc.SupplyOrderID = nil
	lines := make(map[int]work_order.StockLine)
	for _, line := range doc.StockLines() {
		*line.OrderLine, *line.Supplied, *line.Reserve = nil, 0, 0
		lines[*line.Code] = line
	}
	if doc.Status != state.Closed || doc.WorkshopStock || order == nil {
		return nil
	}
	awaited, err := customer_orders.Register.Balances(ctx, accumulation.Filter{"organization_id": order.OrganizationID, "customer_order_id": order.ID})
	if err != nil {
		return err
	}
	type key struct {
		line       string
		item, char id.ID
	}
	left := map[key]types.Quantity{}
	for _, b := range awaited {
		left[key{b.OrderLine, b.ItemID, b.CharacteristicID}] += b.Quantity
	}
	reserved, err := stock.Register.Balances(ctx, accumulation.Filter{
		"organization_id": order.OrganizationID, "warehouse_id": doc.Warehouse(), "customer_order_id": order.ID,
	})
	if err != nil {
		return err
	}
	type stockKey struct {
		item, char, series id.ID
	}
	reserve := map[stockKey]types.Quantity{}
	for _, b := range reserved {
		reserve[stockKey{b.ItemID, b.CharacteristicID, b.SeriesID}] += b.Quantity
	}
	for _, ordered := range order.Lines {
		line := lines[ordered.WorkOrderLine]
		charID := analytics.RefOf(ordered.CharacteristicID)
		supplied := min(line.Quantity, left[key{customer_orders.Line(ordered.Code), ordered.ItemID, charID}])
		if !supplied.IsPositive() {
			continue
		}
		sk := stockKey{ordered.ItemID, charID, analytics.RefOf(line.SeriesID)}
		fromReserve := max(0, min(supplied, reserve[sk]))
		reserve[sk] -= fromReserve
		*line.OrderLine, *line.Supplied, *line.Reserve = new(ordered.Code), supplied, fromReserve
		doc.SupplyOrderID = &order.ID
	}
	return nil
}
