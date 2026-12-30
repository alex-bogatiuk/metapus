// Package work_supply ties a work order to the customer order that supplies
// it (обеспечивающий заказ).
//
// The repair needs goods and materials; an ordinary customer order with a
// WorkOrderID reserves them, orders them from suppliers and receives them. Each
// line of the order names the one line of the work order it supplies, and no
// two lines name the same one, so an item needed by two works is demanded once
// for each and never twice. How much of a line is reserved or on the way is not
// stored: the registers hold it by order and item, and it is spread over the
// lines in the order of their codes. Closing the work order writes its share
// down in its own lines, consumes the reserve and settles what the order
// awaits (Take).
//
// A transaction that changes both takes their rows in one order: the work
// order, the customer order, then the balances of the registers.
package work_supply

import (
	"context"

	state "github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/work_order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_orders"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// CodeSupplied refuses a change of a work order that its supplying order does
// not allow, and a second supplying order.
const CodeSupplied = "WORK_ORDER_SUPPLIED"

// Need is a work order as its supply sees it.
type Need struct {
	OrganizationID, CustomerID id.ID
	WarehouseID                id.ID // zero without goods and materials
	Status                     state.Status
	Marked                     bool // for deletion
	// Workshop tells a work order whose goods go to the workshop before it is
	// closed (package workshop).
	Workshop bool
	Lines    []NeedLine // goods, then materials, in the order of the document
}

// Active tells that the work order may still consume goods: it is neither
// closed nor cancelled nor marked for deletion.
func (n Need) Active() bool {
	return !n.Marked && n.Status != state.Closed && n.Status != state.Cancelled
}

// NeedLine is a line of goods or materials.
type NeedLine struct {
	Code             int
	ItemID           id.ID
	CharacteristicID *id.ID
	Quantity         types.Quantity
	BinID            *id.ID
	// Issued is what the workshop was given for the line and has not returned,
	// the consumption of a closed work order included.
	Issued types.Quantity
	// Work is the code of the work a material is included in, nil for goods.
	Work *int
}

func (n Need) line(code int) (NeedLine, bool) {
	for _, line := range n.Lines {
		if line.Code == code {
			return line, true
		}
	}
	return NeedLine{}, false
}

// Order is a customer order that supplies a work order and is not closed.
type Order struct {
	ID, OrganizationID, CustomerID id.ID
	// Moves tells that the order reserves and awaits goods: it is posted and in
	// progress.
	Moves bool
	Lines []OrderLine // by code
}

// OrderLine is a line of the order and the line of the work order it supplies.
type OrderLine struct {
	LineID            id.ID
	Code              int
	WorkOrderLine     int
	ItemID            id.ID
	CharacteristicID  *id.ID
	Quantity, Reserve types.Quantity
	// Fulfilled is what the line awaits no more because the goods are given:
	// issued to the workshop or consumed by a closed work order.
	Fulfilled types.Quantity
}

// Awaited is what a line of an order that moves awaits yet.
func (l OrderLine) Awaited() types.Quantity { return max(0, l.Quantity-l.Fulfilled) }

// Reader reads both documents as they are stored; the configuration's storage
// implements it (infrastructure/storage/postgres/work_supply_repo).
type Reader interface {
	// WorkOrder is nil when there is none.
	WorkOrder(ctx context.Context, workOrder id.ID) (*Need, error)
	// LockWorkOrder is WorkOrder that keeps the work order from changing until
	// the transaction ends.
	LockWorkOrder(ctx context.Context, workOrder id.ID) (*Need, error)
	// Order is the work order's supplying order that is not closed or marked
	// for deletion, nil when there is none. CheckOrder keeps it the only one.
	Order(ctx context.Context, workOrder id.ID) (*Order, error)
	// LockOrder is Order that keeps the order, and whatever supplies it, from
	// changing until the transaction ends.
	LockOrder(ctx context.Context, workOrder id.ID) (*Order, error)
	// Another is an order, as Order finds it, other than the one given.
	Another(ctx context.Context, workOrder, order id.ID) (*id.ID, error)
	// OrderLines are the lines of a customer order as they are stored, also of
	// a closed one.
	OrderLines(ctx context.Context, order id.ID) ([]OrderLine, error)
}

// Access tells what the user may see. Code of the server itself may see all.
type Access interface {
	// MayReadWorkOrder is about the work order's header and its lines of goods
	// and materials.
	MayReadWorkOrder(ctx context.Context, workOrder id.ID) (bool, error)
	// MayReadOrder is about the lines of a customer order.
	MayReadOrder(ctx context.Context, order id.ID) (bool, error)
	// MayReadStock is about the balances of an organization's stock.
	MayReadStock(ctx context.Context, organization id.ID) bool
}

// orderName is «ЗП-2026-00001» or, to a user who may not read the order, its
// kind. It begins a sentence.
func orderName(ctx context.Context, order id.ID) (string, error) {
	ref := entity.NewTypedRef(customer_order.Definition.Key, order)
	names, err := customer_orders.Register.Present(ctx, []entity.TypedRef{ref})
	if err != nil {
		return "", err
	}
	if name := names[ref].Presentation; name != "" {
		return "Обеспечивающий заказ «" + name + "»", nil
	}
	return "Обеспечивающий заказ", nil
}
