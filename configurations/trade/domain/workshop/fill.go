package workshop

import (
	"context"
	"slices"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/work_in_progress"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/work_supply"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Filled is a line of goods a fill offers.
type Filled struct {
	Code     int
	ItemID   id.ID
	Quantity types.Quantity
	BinID    *id.ID
}

// Draft is what a fill completes. Warehouse points at the document's field: an
// empty one is chosen.
type Draft struct {
	WorkOrder    *id.ID
	Warehouse    *id.ID
	Organization **id.ID
	// Fill puts the lines into the document.
	Fill func([]Filled)
}

// Filler fills an issue or a return for its work order.
type Filler func(ctx context.Context, draft Draft) error

// FillIssue offers what the lines still need and the warehouse can give: the
// reserve of the supplying order, then the free stock.
func FillIssue(reader Reader, access Access) Filler {
	return func(ctx context.Context, draft Draft) error {
		need, err := readNeed(ctx, reader, access, draft)
		if err != nil {
			return err
		}
		if id.IsNil(*draft.Warehouse) {
			*draft.Warehouse = need.WarehouseID
		}
		remaining := false
		for _, line := range need.Lines {
			remaining = remaining || line.Quantity > line.Issued
		}
		if !remaining {
			return apperror.NewBusinessRule(CodeOverIssued, "Всё, что нужно по наряду, уже в цехе")
		}
		available, err := availableStock(ctx, reader, access, need, *draft.WorkOrder, *draft.Warehouse)
		if err != nil {
			return err
		}
		var lines []Filled
		for _, needed := range need.Lines {
			q := needed.Quantity - needed.Issued
			if available != nil {
				q = min(q, available(needed))
			}
			if !q.IsPositive() {
				continue
			}
			line := Filled{Code: needed.Code, ItemID: needed.ItemID, Quantity: q}
			if *draft.Warehouse == need.WarehouseID {
				line.BinID = needed.BinID
			}
			lines = append(lines, line)
		}
		if len(lines) == 0 {
			return apperror.NewBusinessRule(CodeOverIssued, "На складе нет того, что осталось выдать по наряду: ни в резерве его заказа, ни в свободном остатке")
		}
		draft.Fill(lines)
		return nil
	}
}

// availableStock tells how much of a line the warehouse can give, less what the
// lines before it have taken; nil for a user who may not see the stock.
func availableStock(ctx context.Context, reader Reader, access Access, need *work_supply.Need, workOrder, warehouse id.ID) (func(work_supply.NeedLine) types.Quantity, error) {
	if !access.MayReadStock(ctx, need.OrganizationID) {
		return nil, nil
	}
	items := make([]id.ID, len(need.Lines))
	for i, line := range need.Lines {
		items[i] = line.ItemID
	}
	holders := []id.ID{stock.Free()}
	awaited := map[int]types.Quantity{}
	order, err := reader.Order(ctx, workOrder)
	if err != nil {
		return nil, err
	}
	if order != nil && order.Moves {
		holders = append(holders, order.ID)
		for _, line := range order.Lines {
			awaited[line.WorkOrderLine] = line.Awaited()
		}
	}
	balances, err := stock.Register.Balances(ctx, accumulation.Filter{
		"organization_id": need.OrganizationID, "warehouse_id": warehouse, "item_id": items, "customer_order_id": holders,
	})
	if err != nil {
		return nil, err
	}
	free, reserved := map[id.ID]types.Quantity{}, map[id.ID]types.Quantity{}
	for _, b := range balances {
		if b.CustomerOrderID == stock.Free() {
			free[b.ItemID] += b.Quantity
		} else {
			reserved[b.ItemID] += b.Quantity
		}
	}
	return func(line work_supply.NeedLine) types.Quantity {
		left := line.Quantity - line.Issued
		under := max(0, min(left, awaited[line.Code], reserved[line.ItemID]))
		reserved[line.ItemID] -= under
		beside := max(0, min(left-under, free[line.ItemID]))
		free[line.ItemID] -= beside
		return under + beside
	}, nil
}

// FillReturn offers all the workshop has from the warehouse.
func FillReturn(reader Reader, access Access) Filler {
	return func(ctx context.Context, draft Draft) error {
		need, err := readNeed(ctx, reader, access, draft)
		if err != nil {
			return err
		}
		if !access.MayReadWorkshop(ctx, need.OrganizationID) {
			return apperror.NewForbidden("Нет прав видеть детали в цехе")
		}
		has, err := issued(ctx, *draft.WorkOrder)
		if err != nil {
			return err
		}
		if len(has) == 0 {
			return apperror.NewBusinessRule(CodeOverReturned, "По наряду в цехе ничего нет: возвращать нечего")
		}
		if id.IsNil(*draft.Warehouse) {
			*draft.Warehouse = has[0].WarehouseID
			if slices.ContainsFunc(has, func(m work_in_progress.Movement) bool { return m.WarehouseID == need.WarehouseID }) {
				*draft.Warehouse = need.WarehouseID
			}
		}
		var lines []Filled
		for _, m := range has {
			if m.WarehouseID != *draft.Warehouse {
				continue
			}
			code, err := codeOf(m)
			if err != nil {
				return err
			}
			if last := len(lines) - 1; last >= 0 && lines[last].Code == code {
				lines[last].Quantity += m.Quantity
				continue
			}
			lines = append(lines, Filled{Code: code, ItemID: m.ItemID, Quantity: m.Quantity})
		}
		if len(lines) == 0 {
			return apperror.NewBusinessRule(CodeOverReturned, "С этого склада по наряду ничего не выдавали. Выберите склад, с которого выдали детали")
		}
		draft.Fill(lines)
		return nil
	}
}

// FromWorkOrder fills a new document on the basis of a work order.
func FromWorkOrder[PT interface{ Draft() Draft }](fill Filler) func(context.Context, *work_order.WorkOrder, PT) error {
	return func(ctx context.Context, _ *work_order.WorkOrder, target PT) error { return fill(ctx, target.Draft()) }
}

// FillLines fills the lines of a document in its form.
func FillLines[PT interface{ Draft() Draft }](fill Filler) func(context.Context, PT) error {
	return func(ctx context.Context, doc PT) error { return fill(ctx, doc.Draft()) }
}

func readNeed(ctx context.Context, reader Reader, access Access, draft Draft) (*work_supply.Need, error) {
	if draft.WorkOrder == nil || id.IsNil(*draft.WorkOrder) {
		return nil, apperror.NewValidation("Выберите заказ-наряд, чтобы заполнить товары").WithDetail("field", "workOrderId")
	}
	may, err := access.MayReadWorkOrder(ctx, *draft.WorkOrder)
	if err != nil {
		return nil, err
	}
	if !may {
		return nil, apperror.NewForbidden("Нет прав видеть товары и материалы заказ-наряда")
	}
	need, err := reader.WorkOrder(ctx, *draft.WorkOrder)
	if err != nil {
		return nil, err
	}
	if need == nil {
		return nil, unknownWorkOrder()
	}
	if err := notInWork(need); err != nil {
		return nil, err
	}
	*draft.Organization = &need.OrganizationID
	return need, nil
}
