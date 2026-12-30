package stock_count

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/bin_stock"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Side is what a document entered on the basis of a count takes from it.
type Side int

const (
	// Shortage is what is missing: a write-off takes it.
	Shortage Side = iota
	// Surplus is what is found besides the books.
	Surplus
)

// Entered reads what the documents entered on the basis of a count already
// have of it, posted or not, unless they are marked for deletion.
type Entered func(ctx context.Context, count id.ID) (map[Place]types.Quantity, error)

// Rest is a quantity of a count no document has been entered for.
type Rest struct {
	ItemID           id.ID
	CharacteristicID *id.ID
	SeriesID         *id.ID
	BinID            *id.ID
	Quantity         types.Quantity
}

// found is what the line differs by on one side, negative on the other.
func (l GoodsLine) found(side Side) types.Quantity {
	switch {
	case l.Actual == nil:
		return 0
	case side == Shortage:
		return l.Book - *l.Actual
	default:
		return *l.Actual - l.Book
	}
}

// Rest is what is left to enter on one side of the count. CheckTaking holds
// the documents to it when they are posted.
func (e *StockCount) Rest(ctx context.Context, access Access, entered Entered, side Side) ([]Rest, error) {
	if !access.MayReadCount(ctx, e.ByBins) {
		return nil, apperror.NewForbidden("Нет прав видеть строки инвентаризации")
	}
	if !e.Posted {
		return nil, apperror.NewValidation("Сначала проведите инвентаризацию: пока она черновик, результат ещё может измениться")
	}
	if err := e.Check(ctx); err != nil {
		return nil, err
	}
	taken, err := entered(ctx, e.ID)
	if err != nil {
		return nil, err
	}
	if !e.ByBins || !e.ByCharacteristics || !e.BySeries {
		folded := make(map[Place]types.Quantity, len(taken))
		for place, quantity := range taken {
			if !e.ByBins {
				place.Bin = bin_stock.Outside()
			}
			if !e.ByCharacteristics {
				place.Characteristic = id.Nil()
			}
			if !e.BySeries {
				place.Series = id.Nil()
			}
			folded[place] += quantity
		}
		taken = folded
	}
	var rest []Rest
	for _, line := range e.Goods {
		if quantity := line.found(side) - taken[line.place()]; quantity.IsPositive() {
			rest = append(rest, Rest{
				ItemID:           line.ItemID,
				CharacteristicID: analytics.CopyPtr(line.CharacteristicID),
				SeriesID:         analytics.CopyPtr(line.SeriesID),
				BinID:            analytics.CopyPtr(line.BinID),
				Quantity:         quantity,
			})
		}
	}
	return rest, nil
}
