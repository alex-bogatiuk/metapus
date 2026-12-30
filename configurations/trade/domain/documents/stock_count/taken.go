package stock_count

import (
	"context"
	"fmt"
	"maps"
	"strings"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/storage_bin"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/bin_stock"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// CodeTaken refuses a document that takes more from a count than it has left.
const CodeTaken = "STOCK_COUNT_TAKEN"

// maxNamed keeps a message readable.
const maxNamed = 5

// Taking is what a document entered on the basis of a count takes from it.
type Taking struct {
	Count                   entity.TypedRef // zero: the document has no basis
	Side                    Side
	Organization, Warehouse id.ID
	Lines                   []Rest
}

// Taker is a document that may be entered on the basis of a count.
type Taker interface {
	GetID() id.ID
	CountTaking() Taking
}

// Counts reads counts and what documents have taken from them.
type Counts interface {
	// Lock returns the count as it is stored, nil when there is none, and makes
	// other documents entered on its basis wait until the transaction ends.
	Lock(ctx context.Context, count id.ID) (*StockCount, error)
	// Posted is what the posted documents of a side have taken besides one.
	Posted(ctx context.Context, side Side, count, besides id.ID) (map[Place]types.Quantity, error)
}

// CheckTaking is the check of a document before it is posted: with the other
// posted ones it takes no more than the count has found. The form fills in what
// is left, but two people may have opened it before either saved.
func CheckTaking(ctx context.Context, counts Counts, access Access, doc Taker) error {
	taking := doc.CountTaking()
	if taking.Count.IsZero() {
		return nil
	}
	count, err := counts.Lock(ctx, taking.Count.ID)
	if err != nil {
		return err
	}
	if count == nil || !count.Posted {
		return apperror.NewBusinessRule(CodeTaken, "Инвентаризация, указанная в основании, не проведена. Проведите её или очистите поле «Основание»")
	}
	if count.WarehouseID != taking.Warehouse || count.OrganizationID == nil || *count.OrganizationID != taking.Organization {
		return apperror.NewBusinessRule(CodeTaken, "Организация и склад должны быть такими же, как в инвентаризации. Исправьте их или очистите поле «Основание»")
	}
	left := amounts{
		places: map[Place]types.Quantity{}, items: map[id.ID]types.Quantity{},
		byBins: count.ByBins, byChars: count.ByCharacteristics, bySeries: count.BySeries,
	}
	for _, line := range count.Goods {
		if quantity := line.found(taking.Side); quantity.IsPositive() {
			left.add(line.place(), quantity)
		}
	}
	found := maps.Clone(left.places)
	posted, err := counts.Posted(ctx, taking.Side, count.ID, doc.GetID())
	if err != nil {
		return err
	}
	for place, quantity := range posted {
		left.add(place, -quantity)
	}
	taken := amounts{
		places: map[Place]types.Quantity{}, items: map[id.ID]types.Quantity{},
		byBins: count.ByBins, byChars: count.ByCharacteristics, bySeries: count.BySeries,
	}
	for _, line := range taking.Lines {
		taken.add(Place{
			Item:           line.ItemID,
			Characteristic: analytics.RefOf(line.CharacteristicID),
			Series:         analytics.RefOf(line.SeriesID),
			Bin:            bin_stock.BinOf(line.BinID),
		}, line.Quantity)
	}
	var excess []Rest
	for _, place := range taken.order {
		// Goods no bin is named for may be from any of them: the bins may have
		// been disabled since the count. Then only the item's total counts.
		_, counted := found[place]
		switch anywhere := place.Bin == bin_stock.Outside() && !counted; {
		case !anywhere && taken.places[place] > left.places[place]:
			excess = append(excess, Rest{
				ItemID:           place.Item,
				CharacteristicID: analytics.PtrOf(place.Characteristic),
				SeriesID:         analytics.PtrOf(place.Series),
				BinID:            &place.Bin,
				Quantity:         min(left.places[place], left.items[place.Item]),
			})
		case taken.items[place.Item] > left.items[place.Item]:
			excess = append(excess, Rest{ItemID: place.Item, BinID: new(bin_stock.Outside()), Quantity: left.items[place.Item]})
			taken.items[place.Item] = 0 // named once
		}
	}
	if len(excess) == 0 {
		return nil
	}
	return tooMuch(ctx, taking.Side, excess, access)
}

// amounts are quantities by place and by item. Disabled dimensions fold to zero.
type amounts struct {
	places   map[Place]types.Quantity
	items    map[id.ID]types.Quantity
	order    []Place // of places, as they were first added
	byBins   bool
	byChars  bool
	bySeries bool
}

func (a *amounts) add(place Place, quantity types.Quantity) {
	if !a.byBins {
		place.Bin = bin_stock.Outside()
	}
	if !a.byChars {
		place.Characteristic = id.Nil()
	}
	if !a.bySeries {
		place.Series = id.Nil()
	}
	if _, ok := a.places[place]; !ok {
		a.order = append(a.order, place)
	}
	a.places[place] += quantity
	a.items[place.Item] += quantity
}

// tooMuch names the goods and, to those who may read the count, how much of
// them is left to take. An object the user may not read is named by its kind.
func tooMuch(ctx context.Context, side Side, excess []Rest, access Access) error {
	rest := max(0, len(excess)-maxNamed)
	excess = excess[:len(excess)-rest]
	var refs []entity.TypedRef
	binned := false
	for _, line := range excess {
		refs = append(refs, entity.NewTypedRef(item.Definition.Key, line.ItemID))
		if *line.BinID != bin_stock.Outside() {
			binned = true
			refs = append(refs, entity.NewTypedRef(storage_bin.Definition.Key, *line.BinID))
		}
	}
	names, err := bin_stock.Register.Present(ctx, refs)
	if err != nil {
		return err
	}
	name := func(key string, object id.ID, kind string) string {
		if named := names[entity.NewTypedRef(key, object)].Presentation; named != "" {
			return kind + " «" + named + "»"
		}
		return kind
	}
	readable := access.MayReadCount(ctx, binned)
	lines := make([]string, len(excess))
	for i, line := range excess {
		lines[i] = name(item.Definition.Key, line.ItemID, "номенклатура")
		if *line.BinID != bin_stock.Outside() {
			lines[i] = name(storage_bin.Definition.Key, *line.BinID, "ячейка") + ", " + lines[i]
		}
		if readable {
			quantity := max(0, line.Quantity).String()
			lines[i] += ": осталось " + strings.TrimSuffix(strings.TrimRight(quantity, "0"), ".")
		}
	}
	text := "Списывается больше, чем осталось от недостачи по инвентаризации"
	if side == Surplus {
		text = "Приходуется больше, чем осталось от излишков по инвентаризации"
	}
	text += ": " + strings.Join(lines, "; ")
	if rest > 0 {
		text += fmt.Sprintf("; и ещё %d", rest)
	}
	return apperror.NewBusinessRule(CodeTaken, text+". Проверьте другие документы с этим основанием")
}
