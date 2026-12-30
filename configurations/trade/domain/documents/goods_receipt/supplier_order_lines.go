package goods_receipt

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/demand"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_orders"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// CodeOtherOrder refuses a receipt by a supplier order of another supplier,
// warehouse or organization.
const CodeOtherOrder = "SUPPLIER_ORDER_MISMATCH"

// LineReaders tells whether the reader of the context may see what the lines
// of a supplier order of the organization await. The configuration implements
// it over the platform's read access.
type LineReaders interface {
	MayReadLines(ctx context.Context, order, organization id.ID) (bool, error)
}

// orderedLine is a line of a supplier order as the register has it.
type orderedLine struct {
	code     int
	item     id.ID
	char     id.ID
	customer *id.ID
	left     types.Quantity
}

// PickSupplierOrderLines runs before the receipt is saved. A line that names a
// supplier order without its line, or with one of another item, takes a line of
// the item that awaits the whole quantity: first the one bought for the
// customer order the receipt's line names, then the first by code. What the
// receipt itself has brought counts as awaited, and named lines take theirs
// first. Where no line awaits that much the code stays empty and the receipt is
// not posted.
//
// Every line learns whom it was bought for, and one that has just taken its
// line arrives reserved for that customer order, if the order needs all of it.
//
// The pick shows what the order's lines await, so for a reader who may not see
// that the lines are saved as they came, and posting checks them.
func PickSupplierOrderLines(readers LineReaders, supply demand.Reader) func(context.Context, *GoodsReceipt) error {
	return func(ctx context.Context, receipt *GoodsReceipt) error {
		byOrder := map[id.ID][]*GoodsLine{}
		var orders []id.ID
		for i := range receipt.Goods {
			line := &receipt.Goods[i]
			if line.SupplierOrderID == nil {
				line.SupplierOrderLine, line.PlacedOrderID = nil, nil
				continue
			}
			if byOrder[*line.SupplierOrderID] == nil {
				orders = append(orders, *line.SupplierOrderID)
			}
			byOrder[*line.SupplierOrderID] = append(byOrder[*line.SupplierOrderID], line)
		}
		if receipt.OrganizationID == nil {
			return nil
		}
		var picked []*GoodsLine
		for _, order := range orders {
			if may, err := readers.MayReadLines(ctx, order, *receipt.OrganizationID); err != nil {
				return err
			} else if !may {
				continue
			}
			ordered, err := orderedLines(ctx, order, receipt.ID)
			if err != nil {
				return err
			}
			picked = append(picked, pickLines(byOrder[order], ordered)...)
		}
		return receipt.reservePicked(ctx, supply, picked)
	}
}

// pickLines gives the receipt's lines of one supplier order their lines and
// returns those that had none.
func pickLines(lines []*GoodsLine, ordered []*orderedLine) []*GoodsLine {
	var empty, picked []*GoodsLine
	for _, line := range lines {
		charID := analytics.RefOf(line.CharacteristicID)
		at := slices.IndexFunc(ordered, func(o *orderedLine) bool {
			return line.SupplierOrderLine != nil && o.code == *line.SupplierOrderLine && o.item == line.ItemID && o.char == charID
		})
		if at < 0 {
			line.SupplierOrderLine, line.PlacedOrderID = nil, nil
			empty = append(empty, line)
			continue
		}
		line.PlacedOrderID = ordered[at].customer
		ordered[at].left -= line.Quantity
	}
	for _, line := range empty {
		charID := analytics.RefOf(line.CharacteristicID)
		var found *orderedLine
		for _, o := range ordered {
			if o.item != line.ItemID || o.char != charID || o.left < line.Quantity {
				continue
			}
			same := line.CustomerOrderID != nil && o.customer != nil && *o.customer == *line.CustomerOrderID
			if found == nil || same {
				found = o
			}
			if same {
				break
			}
		}
		if found == nil {
			continue
		}
		line.SupplierOrderLine, line.PlacedOrderID = new(found.code), found.customer
		found.left -= line.Quantity
		picked = append(picked, line)
	}
	return picked
}

// orderedLines are the lines of the posted supplier order with what they await
// besides the receipt's own posting, by code.
func orderedLines(ctx context.Context, order, receipt id.ID) ([]*orderedLine, error) {
	movements, err := supplier_orders.Register.Movements(ctx, order)
	if err != nil {
		return nil, err
	}
	byLine := map[string]*orderedLine{}
	var lines []*orderedLine
	for _, m := range movements {
		code, err := strconv.Atoi(m.OrderLine)
		if err != nil {
			return nil, apperror.NewInternal(fmt.Errorf("order line %q of the supplier orders register: %w", m.OrderLine, err))
		}
		line := &orderedLine{code: code, item: m.ItemID, char: m.CharacteristicID}
		if m.CustomerOrderID != supplier_orders.ForStock() {
			line.customer = new(m.CustomerOrderID)
		}
		byLine[m.OrderLine] = line
		lines = append(lines, line)
	}
	awaited, err := supplier_orders.Register.Balances(ctx, accumulation.Filter{"supplier_order_id": order})
	if err != nil {
		return nil, err
	}
	own, err := supplier_orders.Register.Movements(ctx, receipt)
	if err != nil {
		return nil, err
	}
	for _, m := range slices.Concat(awaited, own) {
		if line := byLine[m.OrderLine]; line != nil && m.SupplierOrderID == order {
			line.left += m.Quantity
		}
	}
	slices.SortFunc(lines, func(a, b *orderedLine) int { return cmp.Compare(a.code, b.code) })
	return lines, nil
}

// reservePicked reserves the lines for the customer orders they were bought for.
func (e *GoodsReceipt) reservePicked(ctx context.Context, reader demand.Reader, picked []*GoodsLine) error {
	picked = slices.DeleteFunc(picked, func(l *GoodsLine) bool { return l.CustomerOrderID != nil || l.PlacedOrderID == nil })
	if len(picked) == 0 {
		return nil
	}
	orders := make([]id.ID, len(picked))
	for i, line := range picked {
		orders[i] = *line.PlacedOrderID
	}
	supply, err := reader.Supply(ctx, *e.OrganizationID, orders...)
	if err != nil {
		return err
	}
	for _, line := range picked {
		key := demand.Key{Order: *line.PlacedOrderID, Item: line.ItemID, Characteristic: analytics.RefOf(line.CharacteristicID)}
		if s := supply[key]; s.Unreserved() >= line.Quantity {
			line.CustomerOrderID = line.PlacedOrderID
			s.Reserved += line.Quantity
			supply[key] = s
		}
	}
	return nil
}

// CheckSupplierOrders is the check of a receipt before it is posted: the
// supplier orders it brings goods by are ordered by the same organization from
// the same supplier to the same warehouse.
func CheckSupplierOrders(ctx context.Context, receipt *GoodsReceipt) error {
	checked := map[id.ID]bool{}
	for _, line := range receipt.Goods {
		if line.SupplierOrderID == nil || checked[*line.SupplierOrderID] {
			continue
		}
		checked[*line.SupplierOrderID] = true
		ordered, err := supplier_orders.Register.Movements(ctx, *line.SupplierOrderID)
		if err != nil {
			return err
		}
		if len(ordered) == 0 {
			return apperror.NewBusinessRule(CodeOtherOrder, fmt.Sprintf("Строка %d: по заказу поставщику нечего принимать. Он не проведён или закрыт", line.LineNo))
		}
		if o := ordered[0]; o.OrganizationID != *receipt.OrganizationID || o.SupplierID != receipt.SupplierID || o.WarehouseID != receipt.WarehouseID {
			return apperror.NewBusinessRule(CodeOtherOrder, fmt.Sprintf("Строка %d: организация, поставщик и склад накладной должны быть такими же, как в заказе поставщику", line.LineNo))
		}
	}
	return nil
}
