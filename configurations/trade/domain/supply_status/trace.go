package supply_status

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/warehouse"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/supplier_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/work_in_progress"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/work_supply"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Trace tells what the quantities of a line are made of.
type Trace struct {
	Code int    `json:"code"`
	Item string `json:"item"`
	// ItemID opens the item in other reports, for a reader who may see it.
	ItemID   *id.ID `json:"itemId,omitempty"`
	Workshop Source `json:"workshop"`
	Reserved Source `json:"reserved"`
	Coming   Source `json:"coming"`
	Free     Source `json:"free"`
}

// Source is a quantity of the line and where it comes from. The order holds
// goods by item, not by line, so Total, which the documents and the places add up
// to, may be more than the line's Quantity.
type Source struct {
	Quantity  types.Quantity `json:"quantity"`
	Total     types.Quantity `json:"total"`
	Documents []Document     `json:"documents"`
	Places    []PlaceTotal   `json:"places"`
}

// Document added the quantity, or took it away when it is negative. Those the
// reader may not see are told as one without a name.
type Document struct {
	Name      string         `json:"name"`
	URL       string         `json:"url,omitempty"`
	Date      *time.Time     `json:"date,omitempty"`
	Expected  *types.Date    `json:"expected,omitempty"` // of a supplier order
	Warehouse string         `json:"warehouse"`
	Quantity  types.Quantity `json:"quantity"`
}

// PlaceTotal is what lies in a warehouse; those out of the reader's sight are
// told as one without a name.
type PlaceTotal struct {
	ID       *id.ID         `json:"id,omitempty"`
	Name     string         `json:"name"`
	Quantity types.Quantity `json:"quantity"`
}

// part is a quantity a document or, without one, the balance has in a warehouse.
type part struct {
	document  entity.TypedRef
	warehouse id.ID
	date      time.Time
	quantity  types.Quantity
}

// Trace tells it for the line with the code.
func (s Service) Trace(ctx context.Context, workOrder id.ID, code int) (*Trace, error) {
	got, err := s.read(ctx, workOrder)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(got.lines, func(l work_supply.Supplied) bool { return l.Code == code })
	if i < 0 {
		return nil, apperror.NewValidation("Этой строки в наряде уже нет. Обновите обеспечение").WithDetail("field", "code")
	}
	line := got.lines[i]
	var issued, reserved, held, coming, free []part
	if got.workshop {
		moved, err := work_in_progress.Register.MovementsBetween(ctx, time.Time{}, time.Time{},
			accumulation.Filter{"work_order_id": workOrder, "line_code": work_in_progress.Line(code)})
		if err != nil {
			return nil, err
		}
		for _, m := range moved {
			issued = append(issued, moving(m.MovementBase, m.WarehouseID, m.Quantity))
		}
	}
	lineChar := analytics.RefOf(line.CharacteristicID)
	for _, m := range got.has.Stock {
		switch {
		case m.ItemID != line.ItemID || m.CharacteristicID != lineChar:
		case m.CustomerOrderID == stock.Free():
			free = append(free, part{warehouse: m.WarehouseID, quantity: m.Quantity})
		default:
			held = append(held, part{warehouse: m.WarehouseID, quantity: m.Quantity})
		}
	}
	if len(held) > 0 {
		moved, err := stock.Register.MovementsBetween(ctx, time.Time{}, time.Time{},
			accumulation.Filter{"organization_id": got.need.OrganizationID, "item_id": line.ItemID, "characteristic_id": lineChar, "customer_order_id": got.order.ID})
		if err != nil {
			return nil, err
		}
		for _, m := range moved {
			reserved = append(reserved, moving(m.MovementBase, m.WarehouseID, m.Quantity))
		}
	}
	for _, m := range got.has.Placed {
		if m.ItemID == line.ItemID && m.CharacteristicID == lineChar {
			coming = append(coming, part{document: entity.NewTypedRef(supplier_order.Definition.Key, m.SupplierOrderID), warehouse: m.WarehouseID, quantity: m.Quantity})
		}
	}
	names, err := s.present(ctx, line.ItemID, issued, reserved, held, coming, free)
	if err != nil {
		return nil, err
	}
	trace := &Trace{
		Code: code, Workshop: names.source(line.Issued, issued, nil), Reserved: names.source(line.Reserved, reserved, held),
		Coming: names.source(line.Placed, coming, nil), Free: names.source(line.Free, nil, free),
	}
	if name := names.items[line.ItemID]; name != "" {
		trace.Item, trace.ItemID = name, &line.ItemID
	}
	return trace, nil
}

func moving(m entity.MovementBase, warehouse id.ID, q types.Quantity) part {
	if m.RecordType == entity.RecordTypeExpense {
		q = q.Neg()
	}
	return part{document: entity.NewTypedRef(m.RecorderType, m.RecorderID), warehouse: warehouse, date: m.Period, quantity: q}
}

// source tells the parts by documents and by places. A document moves an item
// in several lines and bins, so its parts of one warehouse are one.
func (n names) source(share types.Quantity, documents, places []part) Source {
	result := Source{Quantity: share, Documents: []Document{}, Places: []PlaceTotal{}}
	var unseen types.Quantity
	type moved struct {
		document  entity.TypedRef
		warehouse id.ID
	}
	at := map[moved]int{}
	for _, p := range documents {
		if len(places) == 0 {
			result.Total += p.quantity
		}
		named := n.documents[p.document]
		if named.Presentation == "" {
			unseen += p.quantity
			continue
		}
		key := moved{p.document, p.warehouse}
		if i, known := at[key]; known {
			result.Documents[i].Quantity += p.quantity
			continue
		}
		at[key] = len(result.Documents)
		document := Document{Name: named.Presentation, URL: named.URL(), Warehouse: n.warehouses[p.warehouse], Quantity: p.quantity}
		if !p.date.IsZero() {
			document.Date = &p.date
		}
		if day, ok := n.expected[p.document.ID]; ok {
			document.Expected = &day
		}
		result.Documents = append(result.Documents, document)
	}
	result.Documents = slices.DeleteFunc(result.Documents, func(d Document) bool { return d.Quantity.IsZero() })
	if !unseen.IsZero() {
		result.Documents = append(result.Documents, Document{Quantity: unseen})
	}
	unseen = 0
	for _, p := range places {
		result.Total += p.quantity
		name := n.warehouses[p.warehouse]
		if name == "" {
			unseen += p.quantity
			continue
		}
		if i := slices.IndexFunc(result.Places, func(t PlaceTotal) bool { return *t.ID == p.warehouse }); i >= 0 {
			result.Places[i].Quantity += p.quantity
			continue
		}
		result.Places = append(result.Places, PlaceTotal{ID: &p.warehouse, Name: name, Quantity: p.quantity})
	}
	slices.SortFunc(result.Places, func(a, b PlaceTotal) int { return cmp.Compare(a.Name, b.Name) })
	if !unseen.IsZero() {
		result.Places = append(result.Places, PlaceTotal{Quantity: unseen})
	}
	return result
}

// names are the objects of the parts as the reader may see them.
type names struct {
	items, warehouses map[id.ID]string
	documents         map[entity.TypedRef]domain.RefResolveResult
	expected          map[id.ID]types.Date
}

func (s Service) present(ctx context.Context, needed id.ID, sources ...[]part) (names, error) {
	var documents []entity.TypedRef
	var warehouses, orders []id.ID
	seen := map[entity.TypedRef]bool{}
	for _, parts := range sources {
		for _, p := range parts {
			warehouses = append(warehouses, p.warehouse)
			if p.document.IsZero() || seen[p.document] {
				continue
			}
			seen[p.document] = true
			documents = append(documents, p.document)
			if p.document.Type == supplier_order.Definition.Key {
				orders = append(orders, p.document.ID)
			}
		}
	}
	var n names
	var err error
	if n.items, err = s.Access.Names(ctx, item.Definition.Key, []id.ID{needed}); err != nil {
		return n, err
	}
	if n.warehouses, err = s.Access.Names(ctx, warehouse.Definition.Key, unique(warehouses)); err != nil {
		return n, err
	}
	if n.documents, err = stock.Register.Present(ctx, documents); err != nil {
		return n, err
	}
	n.expected, err = s.Access.Expected(ctx, orders)
	return n, err
}
