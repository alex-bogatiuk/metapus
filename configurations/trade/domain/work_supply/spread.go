package work_supply

import (
	"cmp"
	"context"
	"slices"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_orders"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Holdings are what the organization has for a work order: the free stock and
// the reserve of its order in every warehouse, and what suppliers bring for the
// order. The reserve of other orders is not among them.
type Holdings struct {
	Stock  []stock.Movement
	Placed []supplier_orders.Movement
}

// ReadHoldings reads the holdings of the items the work order needs and of
// those its order holds. An order that does not move holds nothing.
func ReadHoldings(ctx context.Context, need *Need, order *Order) (Holdings, error) {
	var has Holdings
	if len(need.Lines) > 0 {
		items := make([]id.ID, len(need.Lines))
		for i, line := range need.Lines {
			items[i] = line.ItemID
		}
		free, err := stock.Register.Balances(ctx, accumulation.Filter{
			"organization_id": need.OrganizationID, "item_id": items, "customer_order_id": stock.Free(),
		})
		if err != nil {
			return has, err
		}
		has.Stock = free
	}
	if order == nil || !order.Moves {
		return has, nil
	}
	reserved, err := stock.Register.Balances(ctx, accumulation.Filter{"organization_id": need.OrganizationID, "customer_order_id": order.ID})
	if err != nil {
		return has, err
	}
	has.Stock = append(has.Stock, reserved...)
	has.Placed, err = supplier_orders.Register.Balances(ctx, accumulation.Filter{"organization_id": need.OrganizationID, "customer_order_id": order.ID})
	return has, err
}

// Of tells how much of an item is free and how much the order holds, in one
// warehouse or, without it, in all.
func (h Holdings) Of(warehouse *id.ID) (free, reserved map[id.ID]types.Quantity) {
	free, reserved = map[id.ID]types.Quantity{}, map[id.ID]types.Quantity{}
	for _, m := range h.Stock {
		switch {
		case warehouse != nil && m.WarehouseID != *warehouse:
		case m.CustomerOrderID == stock.Free():
			free[m.ItemID] += m.Quantity
		default:
			reserved[m.ItemID] += m.Quantity
		}
	}
	return free, reserved
}

// Supplied is where the rest of a line comes from. Nothing is counted twice:
// two lines of one item share what there is of it.
type Supplied struct {
	NeedLine
	// Left is what the workshop was not given yet.
	Left types.Quantity
	// Unordered is the part of Left the order does not await.
	Unordered types.Quantity
	// Reserved is held by the order in any warehouse, and Placed is on its way
	// from suppliers.
	Reserved, Placed types.Quantity
	// Free is what the free stock of all warehouses can give beside the reserve.
	// It may replace what is on the way.
	Free types.Quantity
	// Unplaced is awaited by the order and neither reserved nor on its way.
	Unplaced types.Quantity
	// Lacking has no source at all.
	Lacking types.Quantity
}

// Surplus is what the order holds of an item and no line needs.
type Surplus struct {
	ItemID           id.ID
	Reserved, Placed types.Quantity
}

// Spread shares the holdings between the lines in the order of their codes, as
// the closing of the work order takes them. The free stock goes first to the
// lines nothing else supplies, then to those that wait for suppliers. The lines
// stay in the order of the document.
func Spread(need *Need, order *Order, has Holdings) ([]Supplied, []Surplus) {
	lines := make([]Supplied, len(need.Lines))
	for i, line := range need.Lines {
		lines[i] = Supplied{NeedLine: line, Left: max(0, line.Quantity-line.Issued)}
	}
	awaited := map[int]types.Quantity{}
	if order != nil && order.Moves {
		for _, line := range order.Lines {
			awaited[line.WorkOrderLine] = line.Awaited()
		}
	}
	free, reserved := has.Of(nil)
	placed := map[id.ID]types.Quantity{}
	for _, m := range has.Placed {
		placed[m.ItemID] += m.Quantity
	}
	queue := byCodes(lines)
	for _, line := range queue {
		waits := min(line.Left, awaited[line.Code])
		line.Unordered = line.Left - waits
		line.Reserved = share(reserved, line.ItemID, waits)
		line.Placed = share(placed, line.ItemID, waits-line.Reserved)
		line.Unplaced = waits - line.Reserved - line.Placed
	}
	for _, line := range queue {
		line.Free = share(free, line.ItemID, line.Left-line.Reserved-line.Placed)
		line.Lacking = line.Left - line.Reserved - line.Placed - line.Free
	}
	for _, line := range queue {
		line.Free += share(free, line.ItemID, line.Placed)
	}
	return lines, surplus(reserved, placed)
}

func surplus(reserved, placed map[id.ID]types.Quantity) []Surplus {
	var rest []Surplus
	for item, q := range reserved {
		if q.IsPositive() || placed[item].IsPositive() {
			rest = append(rest, Surplus{item, max(0, q), max(0, placed[item])})
		}
	}
	for item, q := range placed {
		if _, known := reserved[item]; !known && q.IsPositive() {
			rest = append(rest, Surplus{ItemID: item, Placed: q})
		}
	}
	slices.SortFunc(rest, func(a, b Surplus) int { return cmp.Compare(a.ItemID.String(), b.ItemID.String()) })
	return rest
}

// From tells what one warehouse can give each of the lines, in their order: the
// reserve it holds, then its free stock. The free stock keeps the shares of
// Spread, and what is left of it may replace a reserve that lies elsewhere.
func From(lines []Supplied, has Holdings, warehouse id.ID) []types.Quantity {
	free, reserved := has.Of(&warehouse)
	given := make(map[int]types.Quantity, len(lines))
	queue := byCodes(slices.Clone(lines))
	for _, line := range queue {
		given[line.Code] = share(reserved, line.ItemID, line.Reserved)
	}
	for _, line := range queue {
		given[line.Code] += share(free, line.ItemID, min(line.Free, line.Left-given[line.Code]))
	}
	for _, line := range queue {
		given[line.Code] += share(free, line.ItemID, line.Left-given[line.Code])
	}
	quantities := make([]types.Quantity, len(lines))
	for i, line := range lines {
		quantities[i] = given[line.Code]
	}
	return quantities
}

func byCodes(lines []Supplied) []*Supplied {
	queue := make([]*Supplied, len(lines))
	for i := range lines {
		queue[i] = &lines[i]
	}
	slices.SortFunc(queue, func(a, b *Supplied) int { return cmp.Compare(a.Code, b.Code) })
	return queue
}

// share gives at most what is asked of an item and leaves the rest.
func share(has map[id.ID]types.Quantity, item id.ID, asked types.Quantity) types.Quantity {
	given := max(0, min(asked, has[item]))
	has[item] -= given
	return given
}
