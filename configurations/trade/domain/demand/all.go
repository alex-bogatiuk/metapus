package demand

import (
	"cmp"
	"context"
	"slices"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

// OfWarehouse is what all the customer orders of an organization's warehouse
// lack, order by order, the oldest first. What the user may not read is left
// out.
func OfWarehouse(ctx context.Context, reader Reader, access Access, organization, warehouse id.ID) ([]Line, error) {
	if !access.MayRead(ctx, organization) {
		return nil, forbidden()
	}
	supply, err := reader.Supply(ctx, organization)
	if err != nil {
		return nil, err
	}
	byOrder := map[id.ID][]Line{}
	var orders, items []id.ID
	for key, s := range supply {
		quantity := s.Lacking()
		if !quantity.IsPositive() {
			continue
		}
		if byOrder[key.Order] == nil {
			orders = append(orders, key.Order)
		}
		byOrder[key.Order] = append(byOrder[key.Order], Line{Order: key.Order, Item: key.Item, Characteristic: key.Characteristic, Quantity: quantity})
		items = append(items, key.Item)
	}
	if len(orders) == 0 {
		return nil, nil
	}
	if orders, err = access.Orders(ctx, orders); err != nil {
		return nil, err
	}
	if orders, err = reader.InTurn(ctx, warehouse, orders); err != nil {
		return nil, err
	}
	names, err := access.Items(ctx, items)
	if err != nil {
		return nil, err
	}
	var lines []Line
	for _, order := range orders {
		start := len(lines)
		for _, line := range byOrder[order] {
			if _, readable := names[line.Item]; readable {
				lines = append(lines, line)
			}
		}
		slices.SortFunc(lines[start:], func(a, b Line) int {
			return cmp.Or(
				cmp.Compare(names[a.Item], names[b.Item]),
				cmp.Compare(a.Item.String(), b.Item.String()),
				cmp.Compare(a.Characteristic.String(), b.Characteristic.String()),
			)
		})
	}
	return lines, nil
}
