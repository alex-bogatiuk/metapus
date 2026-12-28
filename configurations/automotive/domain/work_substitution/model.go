// Package work_substitution calculates the impact of an agreed part
// substitution in a work order: what must be returned from the workshop, what
// must be reallocated in supply and supplier orders, and what must be re-agreed
// with the client, while keeping sibling lines for other works intact.
package work_substitution

import (
	"slices"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// PartKind identifies the work-order table part containing the target line.
type PartKind string

const (
	PartGoods     PartKind = "goods"
	PartMaterials PartKind = "materials"
)

// WorkOrderLine is a snapshot of a single goods or materials line of a work order.
type WorkOrderLine struct {
	LineID           id.ID
	LineNo           int
	Code             int
	Part             PartKind
	WorkCode         int
	ItemID           id.ID
	Quantity         types.Quantity
	Price            types.MinorUnits
	Amount           types.MinorUnits
	Total            types.MinorUnits
	RequestedArticle string
	FitmentChecked   bool
	OriginLineCode   int
}

// SupplyOrderLine is a snapshot of one line of the customer order supplying the work order.
type SupplyOrderLine struct {
	LineID        id.ID
	Code          int
	WorkOrderLine int
	ItemID        id.ID
	Quantity      types.Quantity
	Reserve       types.Quantity
	Fulfilled     types.Quantity
	Awaited       types.Quantity
}

// SupplyOrder is a snapshot of the active customer order supplying the work order.
type SupplyOrder struct {
	ID              id.ID
	Number          string
	Version         int
	Posted          bool
	Lines           []SupplyOrderLine
	ReservedForItem types.Quantity // total stock balance held for this order & old item
}

// SupplierOrderLine is a snapshot of one open supplier order line linked to the supplying order.
type SupplierOrderLine struct {
	SupplierOrderID id.ID
	Number          string
	Version         int
	LineID          id.ID
	LineCode        int
	SupplierID      id.ID
	Quantity        types.Quantity
	Refused         types.Quantity
	Cancelled       types.Quantity
	Received        types.Quantity
	ExternalNumber  string
	ExpectedDate    string
}

// Available returns the unreceived, unrefused, uncancelled quantity on the supplier order line.
func (l SupplierOrderLine) Available() types.Quantity {
	return max(types.Quantity(0), l.Quantity-l.Refused-l.Cancelled-l.Received)
}

// RepairRequestRef describes the repair request linked to the work order.
type RepairRequestRef struct {
	ID         id.ID
	Number     string
	Version    int
	ReasonCode int
}

// PlanInput holds all read-only inputs needed to compute a substitution impact plan.
type PlanInput struct {
	Target              WorkOrderLine
	ReplaceQty          types.Quantity
	NewItemID           id.ID
	NewPrice            types.MinorUnits
	NewTotal            types.MinorUnits
	OldTotalForReplaced types.MinorUnits
	NewFreeStock        types.Quantity
	IssuedToTarget      types.Quantity
	OtherSameItemLines  []WorkOrderLine
	SupplyOrder         *SupplyOrder
	SupplierLines       []SupplierOrderLine
	RepairRequest       *RepairRequestRef
}

// ReturnPlan describes goods already issued to the workshop for the target line.
type ReturnPlan struct {
	Required       bool
	IssuedQuantity types.Quantity
	ReturnQuantity types.Quantity
}

// SupplierRefusal describes how much to refuse on a specific supplier order line.
type SupplierRefusal struct {
	SupplierOrderID id.ID
	Number          string
	Version         int
	LineID          id.ID
	LineCode        int
	SupplierID      id.ID
	Available       types.Quantity
	RefuseQty       types.Quantity
	KeepQty         types.Quantity
	ExternalNumber  string
	ExpectedDate    string
}

// ReserveTransfer describes shifting order-own reserve from the replaced line
// to another untouched line of the same supplying order for the same item.
type ReserveTransfer struct {
	TargetSupplyLineCode int
	WorkOrderLine        int
	TransferQty          types.Quantity
}

// ReallocatePlan describes the supply, reserve, and procurement adjustments.
type ReallocatePlan struct {
	HasSupplyOrder         bool
	SupplyOrderID          *id.ID
	SupplyOrderNumber      string
	SupplyOrderLineCode    int
	SupplyOrderLineExists  bool
	OldSupplyFulfilled     types.Quantity
	ReduceOldSupplyQty     types.Quantity
	NewSupplyQty           types.Quantity
	OtherLinesNeed         types.Quantity
	OrderReserveTotal      types.Quantity
	ReassignedReserve      types.Quantity
	AutoReleasedReserve    types.Quantity
	ReceiptReserveExcess   types.Quantity
	NewReserveFromFree     types.Quantity
	NewToOrder             types.Quantity
	SupplierRefusals       []SupplierRefusal
	ReserveTransfers       []ReserveTransfer
	UntouchedSameItemLines []int
}

// ReagreePlan describes the client agreement and price impact.
type ReagreePlan struct {
	Required            bool
	RepairRequestID     *id.ID
	RepairRequestNumber string
	OldPrice            types.MinorUnits
	NewPrice            types.MinorUnits
	OldTotal            types.MinorUnits
	NewTotal            types.MinorUnits
	PriceDelta          types.MinorUnits
	Reason              string
}

// Plan is the full deterministic impact calculation for a work-order part substitution.
type Plan struct {
	ReplaceQty   types.Quantity
	KeepQty      types.Quantity
	FullReplace  bool
	Blocked      bool
	ToReturn     ReturnPlan
	ToReallocate ReallocatePlan
	ToReagree    ReagreePlan
}

// ComputePlan validates the replacement quantities and computes return,
// reallocation, and client re-agreement requirements without touching storage.
func ComputePlan(in PlanInput) (Plan, error) {
	if in.Target.Code <= 0 || id.IsNil(in.Target.ItemID) || !in.Target.Quantity.IsPositive() {
		return Plan{}, apperror.NewValidation("Укажите корректную строку заказ-наряда для замены").WithDetail("field", "lineCode")
	}
	if id.IsNil(in.NewItemID) {
		return Plan{}, apperror.NewValidation("Выберите товар замены").WithDetail("field", "newItemId")
	}
	if in.NewItemID == in.Target.ItemID {
		return Plan{}, apperror.NewValidation("Выберите другую номенклатуру для замены").WithDetail("field", "newItemId")
	}
	qty := in.ReplaceQty
	if !qty.IsPositive() {
		qty = in.Target.Quantity
	}
	if qty > in.Target.Quantity {
		return Plan{}, apperror.NewValidation("Количество замены превышает количество в строке заказ-наряда").WithDetail("field", "quantity")
	}

	keepQty := in.Target.Quantity - qty
	fullReplace := keepQty == 0

	// 1. Return check strictly for this target line code.
	returnQty := max(types.Quantity(0), in.IssuedToTarget-keepQty)
	toReturn := ReturnPlan{
		Required:       returnQty.IsPositive(),
		IssuedQuantity: in.IssuedToTarget,
		ReturnQuantity: returnQty,
	}

	// 2. Reallocation plan across supplying customer order, reserves and supplier orders.
	untouched := make([]int, 0, len(in.OtherSameItemLines))
	for _, other := range in.OtherSameItemLines {
		if other.Code != in.Target.Code && other.ItemID == in.Target.ItemID {
			untouched = append(untouched, other.Code)
		}
	}
	slices.Sort(untouched)

	realloc := ReallocatePlan{
		UntouchedSameItemLines: untouched,
		SupplierRefusals:       []SupplierRefusal{},
		ReserveTransfers:       []ReserveTransfer{},
	}

	if in.SupplyOrder != nil && !id.IsNil(in.SupplyOrder.ID) {
		soID := in.SupplyOrder.ID
		realloc.HasSupplyOrder = true
		realloc.SupplyOrderID = &soID
		realloc.SupplyOrderNumber = in.SupplyOrder.Number
		realloc.OrderReserveTotal = max(types.Quantity(0), in.SupplyOrder.ReservedForItem)

		var targetSupply *SupplyOrderLine
		otherSupplyLines := make([]SupplyOrderLine, 0, len(in.SupplyOrder.Lines))
		for i := range in.SupplyOrder.Lines {
			line := in.SupplyOrder.Lines[i]
			if line.WorkOrderLine == in.Target.Code && line.ItemID == in.Target.ItemID {
				cp := line
				targetSupply = &cp
				continue
			}
			if line.ItemID == in.Target.ItemID {
				otherSupplyLines = append(otherSupplyLines, line)
				realloc.OtherLinesNeed += max(types.Quantity(0), line.Awaited)
			}
		}

		if targetSupply != nil {
			realloc.SupplyOrderLineExists = true
			realloc.SupplyOrderLineCode = targetSupply.Code
			realloc.OldSupplyFulfilled = targetSupply.Fulfilled

			maxOldAwaitedAfter := max(types.Quantity(0), keepQty-in.IssuedToTarget)
			reduceOld := max(types.Quantity(0), targetSupply.Awaited-maxOldAwaitedAfter)
			if reduceOld > qty {
				reduceOld = qty
			}
			realloc.ReduceOldSupplyQty = reduceOld
			realloc.NewSupplyQty = reduceOld

			oldAwaitedAfter := max(types.Quantity(0), targetSupply.Awaited-reduceOld)
			remainingOldAwaited := oldAwaitedAfter + realloc.OtherLinesNeed

			// Determine how much order-own reserve leaves the target supply line.
			var freedOwnReserve types.Quantity
			if fullReplace && targetSupply.Fulfilled == 0 {
				freedOwnReserve = targetSupply.Reserve
			} else {
				keepReserve := min(targetSupply.Reserve, oldAwaitedAfter)
				freedOwnReserve = max(types.Quantity(0), targetSupply.Reserve-keepReserve)
			}

			// Shift freed reserve to untouched sibling lines of the same supplying order first.
			remainingFreed := freedOwnReserve
			for _, ol := range otherSupplyLines {
				if !remainingFreed.IsPositive() {
					break
				}
				gap := max(types.Quantity(0), ol.Awaited-ol.Reserve)
				take := min(remainingFreed, gap)
				if take.IsPositive() {
					realloc.ReserveTransfers = append(realloc.ReserveTransfers, ReserveTransfer{
						TargetSupplyLineCode: ol.Code,
						WorkOrderLine:        ol.WorkOrderLine,
						TransferQty:          take,
					})
					remainingFreed -= take
					realloc.ReassignedReserve += take
				}
			}
			realloc.AutoReleasedReserve = remainingFreed

			orderReserveAfterAuto := max(types.Quantity(0), realloc.OrderReserveTotal-realloc.AutoReleasedReserve)
			keptReserveForOld := min(orderReserveAfterAuto, remainingOldAwaited)
			realloc.ReceiptReserveExcess = max(types.Quantity(0), orderReserveAfterAuto-remainingOldAwaited)

			// Calculate supplier order refusals strictly above remaining old need.
			neededFromSuppliers := max(types.Quantity(0), remainingOldAwaited-keptReserveForOld)
			totalPlaced := types.Quantity(0)
			for _, sl := range in.SupplierLines {
				totalPlaced += sl.Available()
			}
			toRefuse := max(types.Quantity(0), totalPlaced-neededFromSuppliers)
			for _, sl := range in.SupplierLines {
				avail := sl.Available()
				if !avail.IsPositive() {
					continue
				}
				refuse := min(toRefuse, avail)
				if refuse.IsPositive() {
					realloc.SupplierRefusals = append(realloc.SupplierRefusals, SupplierRefusal{
						SupplierOrderID: sl.SupplierOrderID,
						Number:          sl.Number,
						Version:         sl.Version,
						LineID:          sl.LineID,
						LineCode:        sl.LineCode,
						SupplierID:      sl.SupplierID,
						Available:       avail,
						RefuseQty:       refuse,
						KeepQty:         avail - refuse,
						ExternalNumber:  sl.ExternalNumber,
						ExpectedDate:    sl.ExpectedDate,
					})
					toRefuse -= refuse
				}
			}

			if realloc.NewSupplyQty.IsPositive() {
				free := max(types.Quantity(0), in.NewFreeStock)
				realloc.NewReserveFromFree = min(realloc.NewSupplyQty, free)
				realloc.NewToOrder = realloc.NewSupplyQty - realloc.NewReserveFromFree
			}
		}
	}

	// 3. Client re-agreement plan.
	reagree := ReagreePlan{
		OldPrice:   in.Target.Price,
		NewPrice:   in.NewPrice,
		OldTotal:   in.OldTotalForReplaced,
		NewTotal:   in.NewTotal,
		PriceDelta: in.NewTotal - in.OldTotalForReplaced,
	}
	if in.RepairRequest != nil && !id.IsNil(in.RepairRequest.ID) {
		rrID := in.RepairRequest.ID
		reagree.RepairRequestID = &rrID
		reagree.RepairRequestNumber = in.RepairRequest.Number
	}

	switch {
	case in.Target.Part == PartMaterials:
		reagree.Required = false
		reagree.OldPrice, reagree.NewPrice, reagree.OldTotal, reagree.NewTotal, reagree.PriceDelta = 0, 0, 0, 0, 0
		reagree.Reason = "Включённый материал не меняет стоимость для клиента — пересогласование сметы не требуется"
	case reagree.RepairRequestID != nil:
		reagree.Required = true
		reagree.Reason = "Наряд связан с заявкой на ремонт: требуется согласование замены клиентом с обновлением сметы"
	case reagree.PriceDelta > 0:
		reagree.Required = true
		reagree.Reason = "Стоимость товара для клиента увеличивается: требуется подтверждение согласования с клиентом"
	default:
		reagree.Required = false
		reagree.Reason = "Стоимость для клиента не увеличивается, связанной заявки на ремонт нет"
	}

	return Plan{
		ReplaceQty:   qty,
		KeepQty:      keepQty,
		FullReplace:  fullReplace,
		Blocked:      toReturn.Required,
		ToReturn:     toReturn,
		ToReallocate: realloc,
		ToReagree:    reagree,
	}, nil
}
