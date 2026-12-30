package workshop

import (
	"context"
	"slices"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/work_in_progress"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/work_supply"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Filled is a line of goods a fill offers.
type Filled struct {
	Code             int
	ItemID           id.ID
	CharacteristicID *id.ID
	SeriesID         *id.ID
	Quantity         types.Quantity
	BinID            *id.ID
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
		for i, needed := range need.Lines {
			q := needed.Quantity - needed.Issued
			if available != nil {
				q = available[i]
			}
			if !q.IsPositive() {
				continue
			}
			line := Filled{Code: needed.Code, ItemID: needed.ItemID, CharacteristicID: analytics.CopyPtr(needed.CharacteristicID), Quantity: q}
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

// availableStock tells how much of each line the warehouse can give; nil for a
// user who may not see the stock.
func availableStock(ctx context.Context, reader Reader, access Access, need *work_supply.Need, workOrder, warehouse id.ID) ([]types.Quantity, error) {
	if !access.MayReadStock(ctx, need.OrganizationID) {
		return nil, nil
	}
	order, err := reader.Order(ctx, workOrder)
	if err != nil {
		return nil, err
	}
	has, err := work_supply.ReadHoldings(ctx, need, order)
	if err != nil {
		return nil, err
	}
	lines, _ := work_supply.Spread(need, order, has)
	return work_supply.From(lines, has, warehouse), nil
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
			if last := len(lines) - 1; last >= 0 && lines[last].Code == code &&
				analytics.RefOf(lines[last].CharacteristicID) == m.CharacteristicID &&
				analytics.RefOf(lines[last].SeriesID) == m.SeriesID {
				lines[last].Quantity += m.Quantity
				continue
			}
			lines = append(lines, Filled{
				Code:             code,
				ItemID:           m.ItemID,
				CharacteristicID: analytics.PtrOf(m.CharacteristicID),
				SeriesID:         analytics.PtrOf(m.SeriesID),
				Quantity:         m.Quantity,
			})
		}
		if len(lines) == 0 {
			return apperror.NewBusinessRule(CodeOverReturned, "С этого склада по наряду ничего не выдавали. Выберите склад, с которого выдали детали")
		}
		draft.Fill(lines)
		return nil
	}
}

// DraftCompleter completes the header of an issue or a return that is entered
// on the basis of a work order; an add-on may wrap it (content.WorkshopDrafts).
type DraftCompleter interface {
	CompleteDraft(ctx context.Context, order *work_order.WorkOrder, doc Document) error
}

// Performer names the only employee who performs the work order as the one who
// takes the goods or brings them back. Of several, or of a crew, the user
// chooses.
type Performer struct{}

// CompleteDraft implements DraftCompleter.
func (Performer) CompleteDraft(_ context.Context, order *work_order.WorkOrder, doc Document) error {
	var only *id.ID
	for _, p := range order.Performers {
		if p.EmployeeID == nil || only != nil && *only != *p.EmployeeID {
			return nil
		}
		only = p.EmployeeID
	}
	if person := doc.Person().Employee; *person == nil && only != nil {
		*person = new(*only)
	}
	return nil
}

// FromWorkOrder fills a new document on the basis of a work order.
func FromWorkOrder[PT interface {
	Document
	Draft() Draft
}](fill Filler, completer func() DraftCompleter) func(context.Context, *work_order.WorkOrder, PT) error {
	return func(ctx context.Context, order *work_order.WorkOrder, target PT) error {
		if err := fill(ctx, target.Draft()); err != nil {
			return err
		}
		return completer().CompleteDraft(ctx, order, target)
	}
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
	if err := NotInWork(need); err != nil {
		return nil, err
	}
	*draft.Organization = &need.OrganizationID
	return need, nil
}
