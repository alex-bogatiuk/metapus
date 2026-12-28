// Package order_desk implements pure domain logic for the automotive order desk
// (Стол заказов): dynamic line/order readiness calculation from base registers
// and storage-zone-aware bin picking for customer order issue.
package order_desk

import (
	"cmp"
	"slices"

	binauto "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/storage_bin_automotive"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Readiness is the computed fulfillment state of one customer order line.
// It is never stored as a manual flag; it is derived strictly from registers.
type Readiness string

const (
	ReadinessNeedsOrder    Readiness = "needs_order"
	ReadinessPartialSupply Readiness = "partial_supply"
	ReadinessInSupply      Readiness = "in_supply"
	ReadinessPartialReady  Readiness = "partial_ready"
	ReadinessReady         Readiness = "ready"
	ReadinessShipped       Readiness = "shipped"
)

// Label returns the human-readable Russian label of a line readiness state.
func (r Readiness) Label() string {
	switch r {
	case ReadinessNeedsOrder:
		return "Требует заказа"
	case ReadinessPartialSupply:
		return "Частично заказано"
	case ReadinessInSupply:
		return "В поставке"
	case ReadinessPartialReady:
		return "Частично готово"
	case ReadinessReady:
		return "Готово к выдаче"
	case ReadinessShipped:
		return "Выдано"
	default:
		return string(r)
	}
}

// OrderReadiness is the computed aggregate readiness of a whole customer order.
type OrderReadiness string

const (
	OrderWaiting OrderReadiness = "waiting"
	OrderPartial OrderReadiness = "partial"
	OrderReady   OrderReadiness = "ready"
	OrderShipped OrderReadiness = "shipped"
)

// Label returns the human-readable Russian label of an order readiness state.
func (r OrderReadiness) Label() string {
	switch r {
	case OrderWaiting:
		return "Ожидает поставки"
	case OrderPartial:
		return "Частично готов"
	case OrderReady:
		return "Готов к выдаче"
	case OrderShipped:
		return "Выдан"
	default:
		return string(r)
	}
}

// LineInput is one goods line of a customer order with its register awaited balance.
type LineInput struct {
	Code      int
	ItemID    id.ID
	Ordered   types.Quantity
	Cancelled types.Quantity
	Awaited   types.Quantity
}

// LineSupply is the computed supply breakdown of one customer order line.
type LineSupply struct {
	Code      int
	ItemID    id.ID
	Ordered   types.Quantity
	Shipped   types.Quantity
	Awaited   types.Quantity
	Reserved  types.Quantity
	Placed    types.Quantity
	Lacking   types.Quantity
	Readiness Readiness
}

// DistributeSupply spreads per-item reserved and placed register balances across
// the order's lines in ascending line code order, matching trade's allocation
// rules so line totals never exceed register balances.
func DistributeSupply(lines []LineInput, reservedByItem, placedByItem map[id.ID]types.Quantity) []LineSupply {
	sorted := slices.Clone(lines)
	slices.SortFunc(sorted, func(a, b LineInput) int { return cmp.Compare(a.Code, b.Code) })

	remReserved := make(map[id.ID]types.Quantity, len(reservedByItem))
	for k, v := range reservedByItem {
		if v.IsPositive() {
			remReserved[k] = v
		}
	}
	remPlaced := make(map[id.ID]types.Quantity, len(placedByItem))
	for k, v := range placedByItem {
		if v.IsPositive() {
			remPlaced[k] = v
		}
	}

	out := make([]LineSupply, len(sorted))
	for i, l := range sorted {
		awaited := max(types.Quantity(0), l.Awaited)
		active := max(types.Quantity(0), l.Ordered-l.Cancelled)
		shipped := max(types.Quantity(0), active-awaited)

		reserved := min(awaited, remReserved[l.ItemID])
		remReserved[l.ItemID] -= reserved

		unreserved := max(types.Quantity(0), awaited-reserved)
		placed := min(unreserved, remPlaced[l.ItemID])
		remPlaced[l.ItemID] -= placed

		lacking := max(types.Quantity(0), unreserved-placed)

		out[i] = LineSupply{
			Code:      l.Code,
			ItemID:    l.ItemID,
			Ordered:   l.Ordered,
			Shipped:   shipped,
			Awaited:   awaited,
			Reserved:  reserved,
			Placed:    placed,
			Lacking:   lacking,
			Readiness: EvaluateLine(awaited, shipped, reserved, placed, lacking),
		}
	}
	return out
}

// EvaluateLine derives a line's readiness solely from register-backed quantities.
func EvaluateLine(awaited, shipped, reserved, placed, lacking types.Quantity) Readiness {
	if !awaited.IsPositive() {
		if shipped.IsPositive() {
			return ReadinessShipped
		}
		return ReadinessNeedsOrder
	}
	if reserved >= awaited {
		return ReadinessReady
	}
	if reserved.IsPositive() {
		return ReadinessPartialReady
	}
	if !lacking.IsPositive() && placed.IsPositive() {
		return ReadinessInSupply
	}
	if placed.IsPositive() {
		return ReadinessPartialSupply
	}
	return ReadinessNeedsOrder
}

// EvaluateOrder aggregates line readiness states into the customer order state.
func EvaluateOrder(lines []LineSupply) OrderReadiness {
	var hasAwaited, anyReady, allReady bool
	allReady = true
	for _, l := range lines {
		if !l.Awaited.IsPositive() {
			continue
		}
		hasAwaited = true
		if l.Reserved.IsPositive() {
			anyReady = true
		}
		if l.Reserved < l.Awaited {
			allReady = false
		}
	}
	if !hasAwaited {
		return OrderShipped
	}
	if allReady {
		return OrderReady
	}
	if anyReady {
		return OrderPartial
	}
	return OrderWaiting
}

// BinStock describes available quantity of one item in one storage bin
// (or outside bins when BinID is nil).
type BinStock struct {
	BinID    *id.ID
	BinCode  string
	BinName  string
	Zone     binauto.Zone
	Rack     string
	Row      string
	Shelf    string
	Barcode  string
	Quantity types.Quantity
}

// BinAllocation is one picked portion from a storage bin (or outside bins).
type BinAllocation struct {
	Bin      BinStock
	Quantity types.Quantity
}

// ZonePickPriority returns the picking order for customer issue and whether the
// zone is eligible for automatic issue picking.
// Priority: pickup -> storage -> receiving -> unassigned.
// Defect, workshop and tire storage bins are excluded from automatic customer issue.
func ZonePickPriority(zone binauto.Zone) (priority int, eligible bool) {
	switch zone {
	case binauto.ZonePickup:
		return 1, true
	case binauto.ZoneStorage:
		return 2, true
	case binauto.ZoneReceiving:
		return 3, true
	case "":
		return 4, true
	case binauto.ZoneWorkshop, binauto.ZoneDefect, binauto.ZoneTires:
		return 99, false
	default:
		return 99, false
	}
}

// SortPickBins orders eligible bins by picking priority (pickup first, outside
// bins last), returning a defensive copy containing only positive eligible stock.
func SortPickBins(available []BinStock) []BinStock {
	filtered := make([]BinStock, 0, len(available))
	for _, b := range available {
		if !b.Quantity.IsPositive() {
			continue
		}
		if b.BinID != nil {
			if _, ok := ZonePickPriority(b.Zone); !ok {
				continue
			}
		}
		filtered = append(filtered, b)
	}
	slices.SortFunc(filtered, comparePickBin)
	return filtered
}

func comparePickBin(a, b BinStock) int {
	aOutside := a.BinID == nil
	bOutside := b.BinID == nil
	if aOutside != bOutside {
		if aOutside {
			return 1
		}
		return -1
	}
	if !aOutside {
		ap, _ := ZonePickPriority(a.Zone)
		bp, _ := ZonePickPriority(b.Zone)
		if c := cmp.Compare(ap, bp); c != 0 {
			return c
		}
		if c := cmp.Compare(a.BinCode, b.BinCode); c != 0 {
			return c
		}
		return cmp.Compare(a.BinID.String(), b.BinID.String())
	}
	return 0
}

// BinPicker tracks remaining bin quantities across multiple lines of the same
// goods issue draft so that two lines of the same item never double-pick a bin.
type BinPicker struct {
	byItem map[id.ID][]BinStock
}

// NewBinPicker creates a picker from per-item bin stocks (defensively copied and sorted).
func NewBinPicker(stocks map[id.ID][]BinStock) *BinPicker {
	byItem := make(map[id.ID][]BinStock, len(stocks))
	for itemID, list := range stocks {
		byItem[itemID] = SortPickBins(list)
	}
	return &BinPicker{byItem: byItem}
}

// Pick allocates up to need units of itemID from eligible bins in priority order.
// Returns the allocations and any unallocated remainder.
func (p *BinPicker) Pick(itemID id.ID, need types.Quantity) (allocations []BinAllocation, remaining types.Quantity) {
	if !need.IsPositive() {
		return nil, 0
	}
	list := p.byItem[itemID]
	remaining = need
	for i := range list {
		if !remaining.IsPositive() {
			break
		}
		if !list[i].Quantity.IsPositive() {
			continue
		}
		take := min(remaining, list[i].Quantity)
		list[i].Quantity -= take
		remaining -= take
		picked := list[i]
		picked.Quantity = take
		allocations = append(allocations, BinAllocation{Bin: picked, Quantity: take})
	}
	p.byItem[itemID] = list
	return allocations, remaining
}
