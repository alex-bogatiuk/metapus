// Package supply_status shows how each line of a work order's goods and
// materials is supplied now: what the workshop has, what is reserved, on its way,
// free or lacking, and what a chosen warehouse can give. The quantities are those
// the issue to the workshop is filled and checked by (packages work_supply and
// workshop), so the form only shows them.
//
// It answers whole or not at all: a reader who may not see one of the sources is
// refused, as a zero in its place would look like a shortage. Documents and
// warehouses out of the reader's sight are counted without a name (Trace).
package supply_status

import (
	"cmp"
	"context"
	"slices"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item_characteristic"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/warehouse"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/work_supply"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/workshop"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// State is the one word a line is told by, and what to do about it.
type State string

const (
	Issued    State = "issued"    // the workshop has all of it
	Ready     State = "ready"     // the warehouse has all that is left
	Partly    State = "partly"    // the warehouse has a part
	Elsewhere State = "elsewhere" // other warehouses have the rest
	Coming    State = "coming"    // suppliers bring the rest
	Lacking   State = "lacking"   // nothing brings some of it
)

// Status is the supply of a work order.
type Status struct {
	// Active tells a work order that still needs goods: the rest has no lines.
	Active bool `json:"active"`
	// Workshop tells a work order whose goods are issued to the workshop.
	Workshop bool `json:"workshop"`
	// Issuable tells that goods can be issued and returned now; Reason tells
	// why not.
	Issuable bool   `json:"issuable"`
	Reason   string `json:"reason,omitempty"`
	// Warehouse is the one Line.Available is about.
	Warehouse  *Place    `json:"warehouse,omitempty"`
	Warehouses []Place   `json:"warehouses"`
	Order      *Order    `json:"order,omitempty"`
	Lines      []Line    `json:"lines"`
	Surplus    []Surplus `json:"surplus"`
}

// Place is a warehouse the reader may see.
type Place struct {
	ID   id.ID  `json:"id"`
	Name string `json:"name"`
}

// Order supplies the work order. One that does not move holds and awaits
// nothing yet.
type Order struct {
	ID    id.ID  `json:"id"`
	Name  string `json:"name"`
	URL   string `json:"url"`
	Moves bool   `json:"moves"`
}

// Line is a line of goods or materials. In every warehouse, the workshop
// included, Required = InWorkshop + Reserved + Coming + Free + Lacking, less what
// both suppliers and the free stock can give.
type Line struct {
	Code           int            `json:"code"`
	Work           *int           `json:"work,omitempty"`           // of a material
	Item           string         `json:"item"`                     // empty when the reader may not see it
	Characteristic string         `json:"characteristic,omitempty"` // empty when unused or unreadable
	Required       types.Quantity `json:"required"`
	InWorkshop types.Quantity `json:"inWorkshop"`
	Reserved   types.Quantity `json:"reserved"`
	Coming     types.Quantity `json:"coming"`
	Free       types.Quantity `json:"free"`
	Lacking    types.Quantity `json:"lacking"`
	// Unordered is what the supplying order does not await.
	Unordered types.Quantity `json:"unordered"`
	// Unplaced is what the order awaits and nobody brings yet.
	Unplaced types.Quantity `json:"unplaced"`
	// Available is what the chosen warehouse can give.
	Available types.Quantity `json:"available"`
	State     State          `json:"state"`
	Label     string         `json:"label"`
}

// Surplus is what the order holds and the work order does not need.
type Surplus struct {
	Item           string         `json:"item"`
	Characteristic string         `json:"characteristic,omitempty"`
	Reserved       types.Quantity `json:"reserved"`
	Coming         types.Quantity `json:"coming"`
}

// Access tells what the user may see. Code of the server itself may see all.
type Access interface {
	workshop.Access
	// MayReadDemand is about what the orders of an organization await, reserve and
	// are brought by suppliers.
	MayReadDemand(ctx context.Context, organization id.ID) bool
	// Names are the names of the objects of a catalog, of those the user may see.
	Names(ctx context.Context, catalog string, objects []id.ID) (map[id.ID]string, error)
	// Expected are the days the supplier orders are expected on, of those the
	// user may see.
	Expected(ctx context.Context, orders []id.ID) (map[id.ID]types.Date, error)
}

// Service reads the supply; Workshop tells whether the option of the workshop
// is enabled.
type Service struct {
	Reader   work_supply.Reader
	Access   Access
	Workshop workshop.Enabled
}

// supply is what both answers are made from.
type supply struct {
	need     *work_supply.Need
	order    *work_supply.Order
	has      work_supply.Holdings
	lines    []work_supply.Supplied
	surplus  []work_supply.Surplus
	option   bool
	workshop bool
}

func (s Service) read(ctx context.Context, workOrder id.ID) (*supply, error) {
	may, err := s.Access.MayReadWorkOrder(ctx, workOrder)
	if err != nil {
		return nil, err
	}
	if !may {
		return nil, apperror.NewForbidden("Нет прав видеть товары и материалы заказ-наряда")
	}
	need, err := s.Reader.WorkOrder(ctx, workOrder)
	if err != nil {
		return nil, err
	}
	if need == nil {
		return nil, apperror.NewNotFound("Заказ-наряд", workOrder.String())
	}
	if !s.Access.MayReadStock(ctx, need.OrganizationID) || !s.Access.MayReadDemand(ctx, need.OrganizationID) {
		return nil, apperror.NewForbidden("Чтобы видеть обеспечение наряда, нужны права на остатки складов, заказы покупателей и заказы поставщикам")
	}
	got := &supply{need: need}
	if got.option, err = s.Workshop(ctx); err != nil {
		return nil, err
	}
	got.workshop = got.option && need.Workshop
	if got.workshop && !s.Access.MayReadWorkshop(ctx, need.OrganizationID) {
		return nil, apperror.NewForbidden("Нет прав видеть детали в цехе")
	}
	if got.order, err = s.Reader.Order(ctx, workOrder); err != nil {
		return nil, err
	}
	if got.order != nil {
		may, err := s.Access.MayReadOrder(ctx, got.order.ID)
		if err != nil {
			return nil, err
		}
		if !may {
			return nil, apperror.NewForbidden("Наряд обеспечивает заказ покупателя, который вам недоступен")
		}
	}
	if !need.Active() {
		return got, nil
	}
	if got.has, err = work_supply.ReadHoldings(ctx, need, got.order); err != nil {
		return nil, err
	}
	got.lines, got.surplus = work_supply.Spread(need, got.order, got.has)
	return got, nil
}

// Status tells how the work order is supplied and what the warehouse can give:
// the work order's own unless one is chosen.
func (s Service) Status(ctx context.Context, workOrder id.ID, chosen *id.ID) (*Status, error) {
	got, err := s.read(ctx, workOrder)
	if err != nil {
		return nil, err
	}
	status := &Status{Active: got.need.Active(), Workshop: got.workshop, Warehouses: []Place{}, Lines: []Line{}, Surplus: []Surplus{}}
	if got.option || !status.Active {
		if err := workshop.NotInWork(got.need); err != nil {
			status.Reason = message(err)
		} else {
			status.Issuable = true
		}
	}
	if got.order != nil {
		ref := entity.NewTypedRef(customer_order.Definition.Key, got.order.ID)
		named, err := stock.Register.Present(ctx, []entity.TypedRef{ref})
		if err != nil {
			return nil, err
		}
		status.Order = &Order{ID: got.order.ID, Name: named[ref].Presentation, URL: named[ref].URL(), Moves: got.order.Moves}
	}
	if !status.Active {
		return status, nil
	}
	if status.Warehouses, err = s.warehouses(ctx, got, chosen); err != nil {
		return nil, err
	}
	if status.Warehouse, err = pick(status.Warehouses, got.need.WarehouseID, chosen); err != nil {
		return nil, err
	}
	available := make([]types.Quantity, len(got.lines))
	if status.Warehouse != nil {
		available = work_supply.From(got.lines, got.has, status.Warehouse.ID)
	}
	var items, chars []id.ID
	for _, l := range got.lines {
		items = append(items, l.ItemID)
		if l.CharacteristicID != nil {
			chars = append(chars, *l.CharacteristicID)
		}
	}
	for _, rest := range got.surplus {
		items = append(items, rest.ItemID)
		if rest.CharacteristicID != nil {
			chars = append(chars, *rest.CharacteristicID)
		}
	}
	names, err := s.Access.Names(ctx, item.Definition.Key, unique(items))
	if err != nil {
		return nil, err
	}
	charNames, err := s.Access.Names(ctx, item_characteristic.Definition.Key, unique(chars))
	if err != nil {
		return nil, err
	}
	for i, l := range got.lines {
		var charName string
		if l.CharacteristicID != nil {
			charName = charNames[*l.CharacteristicID]
		}
		line := Line{
			Code: l.Code, Work: l.Work, Item: names[l.ItemID], Characteristic: charName, Required: l.Quantity, InWorkshop: l.Issued, Reserved: l.Reserved,
			Coming: l.Placed, Free: l.Free, Lacking: l.Lacking, Unordered: l.Unordered, Unplaced: l.Unplaced, Available: available[i],
		}
		line.State = stateOf(l, line.Available)
		line.Label = label(line.State, status.Issuable)
		status.Lines = append(status.Lines, line)
	}
	for _, rest := range got.surplus {
		var charName string
		if rest.CharacteristicID != nil {
			charName = charNames[*rest.CharacteristicID]
		}
		status.Surplus = append(status.Surplus, Surplus{Item: names[rest.ItemID], Characteristic: charName, Reserved: rest.Reserved, Coming: rest.Placed})
	}
	return status, nil
}

// warehouses are those that can give something, the work order's and the chosen
// one. A warehouse the reader may not see is not offered, though the goods in it
// count in the supply as a whole.
func (s Service) warehouses(ctx context.Context, got *supply, chosen *id.ID) ([]Place, error) {
	var keys []id.ID
	if !id.IsNil(got.need.WarehouseID) {
		keys = append(keys, got.need.WarehouseID)
	}
	if chosen != nil {
		keys = append(keys, *chosen)
	}
	for _, m := range got.has.Stock {
		if m.Quantity.IsPositive() {
			keys = append(keys, m.WarehouseID)
		}
	}
	keys = unique(keys)
	names, err := s.Access.Names(ctx, warehouse.Definition.Key, keys)
	if err != nil {
		return nil, err
	}
	places := []Place{}
	for _, key := range keys {
		if name := names[key]; name != "" {
			places = append(places, Place{key, name})
		}
	}
	slices.SortFunc(places, func(a, b Place) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID.String(), b.ID.String()))
	})
	return places, nil
}

func unique(keys []id.ID) []id.ID {
	seen := make(map[id.ID]bool, len(keys))
	return slices.DeleteFunc(keys, func(key id.ID) bool {
		known := seen[key]
		seen[key] = true
		return known
	})
}

func pick(places []Place, own id.ID, chosen *id.ID) (*Place, error) {
	find := func(key id.ID) *Place {
		if i := slices.IndexFunc(places, func(p Place) bool { return p.ID == key }); i >= 0 {
			return &places[i]
		}
		return nil
	}
	if chosen != nil {
		if place := find(*chosen); place != nil {
			return place, nil
		}
		return nil, apperror.NewValidation("Выберите склад, который вам доступен").WithDetail("field", "warehouseId")
	}
	if place := find(own); place != nil {
		return place, nil
	}
	if len(places) > 0 {
		return &places[0], nil
	}
	return nil, nil
}

func stateOf(l work_supply.Supplied, available types.Quantity) State {
	switch {
	case l.Left.IsZero():
		return Issued
	case available >= l.Left:
		return Ready
	case available.IsPositive():
		return Partly
	case l.Lacking.IsPositive():
		return Lacking
	case (l.Reserved + l.Free).IsPositive():
		return Elsewhere
	default:
		return Coming
	}
}

// label names the state. What cannot be issued now is only told to be there.
func label(s State, issuable bool) string {
	switch s {
	case Issued:
		return "Выдано"
	case Ready:
		if issuable {
			return "Можно выдать"
		}
		return "Есть на складе"
	case Partly:
		if issuable {
			return "Можно выдать частично"
		}
		return "Есть на складе частично"
	case Elsewhere:
		return "На другом складе"
	case Coming:
		return "Едет"
	default:
		return "Не хватает"
	}
}

func message(err error) string {
	if known, ok := apperror.AsAppError(err); ok {
		return known.Message
	}
	return err.Error()
}
