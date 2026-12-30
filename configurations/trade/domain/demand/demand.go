// Package demand is what customer orders lack (потребность): what an order
// awaits less what is reserved for it and less what is already ordered from
// suppliers for it. It is not stored: the registers hold all three quantities,
// so any change of an order, a receipt or a shipment changes the demand.
//
// The demand is counted by order and item, as reserves are held, over all the
// organization's warehouses.
package demand

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Key is an item (and optional characteristic) a customer order awaits.
type Key struct{ Order, Item, Characteristic id.ID }

// Supply is how a customer order is supplied with an item.
type Supply struct {
	Awaited  types.Quantity // still to be shipped to the customer
	Reserved types.Quantity // in the stock, held for the order
	Placed   types.Quantity // ordered from suppliers for the order, on the way
}

// Lacking is what is neither reserved nor ordered from a supplier.
func (s Supply) Lacking() types.Quantity { return max(0, s.Awaited-s.Reserved-s.Placed) }

// Unreserved is how much more the order could hold in the stock.
func (s Supply) Unreserved() types.Quantity { return max(0, s.Awaited-s.Reserved) }

// Reader reads the supply of customer orders; the configuration's storage
// implements it (infrastructure/storage/postgres/demand_repo).
type Reader interface {
	// Supply is that of the orders in an organization, of all of them without
	// any named. All quantities are of one moment.
	Supply(ctx context.Context, organization id.ID, orders ...id.ID) (map[Key]Supply, error)
	// Lock makes other documents that supply the orders wait until the
	// transaction ends.
	Lock(ctx context.Context, orders []id.ID) error
	// InTurn leaves the orders of the warehouse, the oldest first.
	InTurn(ctx context.Context, warehouse id.ID, orders []id.ID) ([]id.ID, error)
}

// Access tells what a user may see of the demand.
type Access interface {
	// MayRead is about the balances the demand is counted from.
	MayRead(ctx context.Context, organization id.ID) bool
	// Orders are those of the customer orders the user may read, with their
	// goods; Items names those of the items the user may read.
	Orders(ctx context.Context, orders []id.ID) ([]id.ID, error)
	Items(ctx context.Context, items []id.ID) (map[id.ID]string, error)
}

// Line is a quantity of an item (and optional characteristic) that a customer order lacks.
type Line struct {
	Order, Item, Characteristic id.ID
	Quantity                    types.Quantity
}

// OfOrder is what the order lacks, in the order of its lines, an (item, characteristic) once. The
// order is as its reader sees it.
func OfOrder(ctx context.Context, reader Reader, access Access, order *customer_order.CustomerOrder) ([]Line, error) {
	if order.OrganizationID == nil {
		return nil, apperror.NewValidation("У заказа покупателя не указана организация")
	}
	if !access.MayRead(ctx, *order.OrganizationID) {
		return nil, forbidden()
	}
	supply, err := reader.Supply(ctx, *order.OrganizationID, order.ID)
	if err != nil {
		return nil, err
	}
	var lines []Line
	for _, line := range order.Goods {
		charID := analytics.RefOf(line.CharacteristicID)
		key := Key{Order: order.ID, Item: line.ItemID, Characteristic: charID}
		if quantity := supply[key].Lacking(); quantity.IsPositive() {
			lines = append(lines, Line{Order: order.ID, Item: line.ItemID, Characteristic: charID, Quantity: quantity})
		}
		delete(supply, key)
	}
	return lines, nil
}

func forbidden() error {
	return apperror.NewForbidden("Нет прав видеть, чего не хватает заказам покупателей")
}
