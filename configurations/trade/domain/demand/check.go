package demand

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_orders"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// CodeSupplied refuses a document that supplies a customer order with more
// than it awaits.
const CodeSupplied = "CUSTOMER_ORDER_SUPPLIED"

// maxNamed keeps a message readable.
const maxNamed = 5

// Supplier is a document that supplies customer orders: a supplier order places
// their demand, a goods receipt reserves what has arrived.
type Supplier interface {
	GetID() id.ID
	// Supplies is what the posted document adds to the supply of customer
	// orders in its organization; a receipt takes from Placed what it brings.
	Supplies() (organization id.ID, supplies map[Key]Supply)
}

// Lock makes the other documents that supply the same customer orders, and
// changes of the orders, wait until the transaction ends. It comes before the
// document locks its register balances: a customer order locks its own row
// before its balances too, so nobody waits in a circle.
func Lock(ctx context.Context, reader Reader, doc Supplier) error {
	_, supplies := doc.Supplies()
	changed, err := addedTo(ctx, doc.GetID(), supplies)
	if err != nil || len(changed) == 0 {
		return err
	}
	return reader.Lock(ctx, ordersOf(changed))
}

func ordersOf(supplies map[Key]Supply) []id.ID {
	orders := make([]id.ID, 0, len(supplies))
	for key := range supplies {
		orders = append(orders, key.Order)
	}
	slices.SortFunc(orders, compare)
	return slices.Compact(orders)
}

// Check is the check of a document before it is posted, once it holds Lock:
// with the others it
// supplies no customer order with more than the order awaits. The forms fill in
// what is lacking, but two people may have opened them before either saved.
//
// Only a document that supplies more than before is refused. The customer
// order may have been cut since, which nobody asks the buyer about: what was
// ordered for it is on the way and arrives free.
func Check(ctx context.Context, reader Reader, stored customer_order.StoredOrders, access Access, doc Supplier) error {
	organization, supplies := doc.Supplies()
	added, err := addedTo(ctx, doc.GetID(), supplies)
	if err != nil {
		return err
	}
	maps.DeleteFunc(added, func(_ Key, s Supply) bool {
		return !s.Reserved.IsPositive() && !(s.Reserved + s.Placed).IsPositive()
	})
	if len(added) == 0 {
		return nil
	}
	now, err := reader.Supply(ctx, organization, ordersOf(added)...)
	if err != nil {
		return err
	}
	var excess []Line
	for key, more := range added {
		s := now[key]
		left := s.Awaited - s.Reserved
		if more.Reserved.IsPositive() && more.Reserved > left {
			excess = append(excess, Line{Order: key.Order, Item: key.Item, Characteristic: key.Characteristic, Quantity: max(0, left)})
			continue
		}
		if left -= s.Placed; (more.Reserved + more.Placed).IsPositive() && more.Reserved+more.Placed > left {
			excess = append(excess, Line{Order: key.Order, Item: key.Item, Characteristic: key.Characteristic, Quantity: max(0, left)})
		}
	}
	if len(excess) == 0 {
		return nil
	}
	// A closed order and one of another organization await nothing here: that is
	// what the user is told.
	refused := make([]id.ID, len(excess))
	for i, line := range excess {
		refused[i] = line.Order
	}
	if err := customer_order.CheckSupplied(ctx, stored, organization, refused); err != nil {
		return err
	}
	return tooMuch(ctx, access, organization, excess)
}

// addedTo is what posting the document changes: supplies less what its current
// movements supply.
func addedTo(ctx context.Context, doc id.ID, supplies map[Key]Supply) (map[Key]Supply, error) {
	added := maps.Clone(supplies)
	if added == nil {
		added = map[Key]Supply{}
	}
	reserved, err := stock.Register.Movements(ctx, doc)
	if err != nil {
		return nil, err
	}
	for _, m := range reserved {
		if m.CustomerOrderID != stock.Free() {
			key := Key{Order: m.CustomerOrderID, Item: m.ItemID, Characteristic: m.CharacteristicID}
			s := added[key]
			s.Reserved -= signed(m.RecordType, m.Quantity)
			added[key] = s
		}
	}
	placed, err := supplier_orders.Register.Movements(ctx, doc)
	if err != nil {
		return nil, err
	}
	for _, m := range placed {
		if m.CustomerOrderID != supplier_orders.ForStock() {
			key := Key{Order: m.CustomerOrderID, Item: m.ItemID, Characteristic: m.CharacteristicID}
			s := added[key]
			s.Placed -= signed(m.RecordType, m.Quantity)
			added[key] = s
		}
	}
	return added, nil
}

func signed(kind entity.RecordType, q types.Quantity) types.Quantity {
	if kind == entity.RecordTypeExpense {
		return -q
	}
	return q
}

func compare(a, b id.ID) int { return strings.Compare(a.String(), b.String()) }

// tooMuch names the orders and the items and, to those who may see the demand,
// how much is lacking. An object the user may not read is named by its kind.
func tooMuch(ctx context.Context, access Access, organization id.ID, excess []Line) error {
	slices.SortFunc(excess, func(a, b Line) int {
		if c := compare(a.Order, b.Order); c != 0 {
			return c
		}
		return compare(a.Item, b.Item)
	})
	rest := max(0, len(excess)-maxNamed)
	excess = excess[:len(excess)-rest]
	var refs []entity.TypedRef
	for _, line := range excess {
		refs = append(refs, entity.NewTypedRef(customer_order.Definition.Key, line.Order), entity.NewTypedRef(item.Definition.Key, line.Item))
	}
	names, err := customer_orders.Register.Present(ctx, refs)
	if err != nil {
		return err
	}
	name := func(key string, object id.ID, kind string) string {
		if named := names[entity.NewTypedRef(key, object)].Presentation; named != "" {
			return "«" + named + "»"
		}
		return kind
	}
	readable := access.MayRead(ctx, organization)
	lines := make([]string, len(excess))
	for i, line := range excess {
		lines[i] = name(customer_order.Definition.Key, line.Order, "заказ покупателя") + ", " + name(item.Definition.Key, line.Item, "номенклатура")
		if readable {
			lines[i] += ": не хватает " + strings.TrimSuffix(strings.TrimRight(line.Quantity.String(), "0"), ".")
		}
	}
	text := "Под заказ покупателя закупается больше, чем ему не хватает: " + strings.Join(lines, "; ")
	if rest > 0 {
		text += fmt.Sprintf("; и ещё %d", rest)
	}
	return apperror.NewBusinessRule(CodeSupplied, text+". Уменьшите количество или перенесите лишнее в строку без заказа покупателя")
}
