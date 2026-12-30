package stock_count

import (
	"cmp"
	"context"
	"slices"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/bins"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/bin_stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// books are the quantities by the books just before the document's date: all
// of the goods, whomever they are promised to. A count of the whole warehouse
// has them outside the bins, wherever they lie. No items means all of them.
func (e *StockCount) books(ctx context.Context, items []id.ID) (map[Place]types.Quantity, error) {
	filter := accumulation.Filter{"organization_id": *e.OrganizationID, "warehouse_id": e.WarehouseID}
	if items != nil {
		filter["item_id"] = items
	}
	balances, err := bin_stock.Register.BalancesAt(ctx, e.Date, filter)
	if err != nil {
		return nil, err
	}
	books := make(map[Place]types.Quantity, len(balances))
	for _, b := range balances {
		place := Place{Item: b.ItemID, Bin: bin_stock.Outside()}
		if e.ByCharacteristics {
			place.Characteristic = b.CharacteristicID
		}
		if e.BySeries {
			place.Series = b.SeriesID
		}
		if e.ByBins {
			place.Bin = b.BinID
		}
		books[place] += b.Quantity
	}
	return books, nil
}

func (e *StockCount) lineBooks(ctx context.Context) (map[Place]types.Quantity, error) {
	if len(e.Goods) == 0 {
		return nil, nil
	}
	items := make([]id.ID, len(e.Goods))
	for i, line := range e.Goods {
		items[i] = line.ItemID
	}
	return e.books(ctx, items)
}

// BeforeSave writes the book quantities of the document's date into its lines
// and what the found ones differ by.
func BeforeSave(binsOn bins.Enabled, charsOn, seriesOn analytics.Enabled) func(context.Context, *StockCount) error {
	return func(ctx context.Context, e *StockCount) error {
		var err error
		if e.ByBins, err = binsOn(ctx); err != nil {
			return err
		}
		if e.ByCharacteristics, err = charsOn(ctx); err != nil {
			return err
		}
		if e.BySeries, err = seriesOn(ctx); err != nil {
			return err
		}
		if !e.ByBins {
			for i := range e.Goods {
				e.Goods[i].BinID = nil
			}
		}
		if !e.ByCharacteristics {
			for i := range e.Goods {
				e.Goods[i].CharacteristicID = nil
			}
		}
		if !e.BySeries {
			for i := range e.Goods {
				e.Goods[i].SeriesID = nil
			}
		}
		if err := e.validateLines(); err != nil {
			return err
		}
		books, err := e.lineBooks(ctx)
		if err != nil {
			return err
		}
		for i := range e.Goods {
			line := &e.Goods[i]
			line.Book, line.Difference = books[line.place()], nil
			if line.Actual != nil {
				line.Difference = new(*line.Actual - line.Book)
			}
		}
		return nil
	}
}

// Check refuses a count whose books have changed since it was saved: what it
// calls missing may have been sold. Saving it again takes the new quantities.
func (e *StockCount) Check(ctx context.Context) error {
	books, err := e.lineBooks(ctx)
	if err != nil {
		return err
	}
	for _, line := range e.Goods {
		if line.Book != books[line.place()] {
			return apperror.NewBusinessRule(CodeBookChanged, "Учётные остатки изменились после записи инвентаризации: проведён или исправлен документ с более ранней датой. Запишите инвентаризацию ещё раз")
		}
	}
	return nil
}

// Access tells what a user may see of the stock and its count.
type Access interface {
	// MayReadStock is about the stock of an organization, by bins too when the
	// count is by bins.
	MayReadStock(ctx context.Context, organization id.ID, byBins bool) bool
	// MayReadCount is about the lines of a count.
	MayReadCount(ctx context.Context, byBins bool) bool
	// Items, Characteristics, Series and Bins name those of the objects the user may read.
	Items(ctx context.Context, items []id.ID) (map[id.ID]string, error)
	Characteristics(ctx context.Context, ids []id.ID) (map[id.ID]string, error)
	Series(ctx context.Context, ids []id.ID) (map[id.ID]string, error)
	Bins(ctx context.Context, bins []id.ID) (map[id.ID]string, error)
}

// Fill puts all the goods the books have at the warehouse at the document's
// date into its lines, not counted yet, bin by bin in the order one walks
// them. What the user may not read is left out.
func Fill(access Access, organizations settlement_parties.Reader, binsOn bins.Enabled, charsOn, seriesOn analytics.Enabled) func(context.Context, *StockCount) error {
	return func(ctx context.Context, e *StockCount) error {
		var err error
		if e.OrganizationID == nil {
			if e.OrganizationID, err = settlement_parties.DefaultOrganization(ctx, organizations); err != nil {
				return err
			}
		}
		if id.IsNil(e.WarehouseID) {
			return apperror.NewValidation("Выберите склад, чтобы заполнить товары по остаткам").WithDetail("field", "warehouseId")
		}
		if e.ByBins, err = binsOn(ctx); err != nil {
			return err
		}
		if e.ByCharacteristics, err = charsOn(ctx); err != nil {
			return err
		}
		if e.BySeries, err = seriesOn(ctx); err != nil {
			return err
		}
		if !access.MayReadStock(ctx, *e.OrganizationID, e.ByBins) {
			return apperror.NewForbidden("Нет прав видеть остатки склада")
		}
		books, err := e.books(ctx, nil)
		if err != nil {
			return err
		}
		var items, chars, series, places []id.ID
		for place := range books {
			items = append(items, place.Item)
			if !id.IsNil(place.Characteristic) {
				chars = append(chars, place.Characteristic)
			}
			if !id.IsNil(place.Series) {
				series = append(series, place.Series)
			}
			if place.Bin != bin_stock.Outside() {
				places = append(places, place.Bin)
			}
		}
		itemNames, err := access.Items(ctx, items)
		if err != nil {
			return err
		}
		charNames, err := access.Characteristics(ctx, chars)
		if err != nil {
			return err
		}
		seriesNames, err := access.Series(ctx, series)
		if err != nil {
			return err
		}
		binNames, err := access.Bins(ctx, places)
		if err != nil {
			return err
		}
		e.Goods = []GoodsLine{}
		for place, book := range books {
			_, readable := itemNames[place.Item]
			line := GoodsLine{LineID: id.New(), ItemID: place.Item, Book: book}
			if !id.IsNil(place.Characteristic) {
				_, charReadable := charNames[place.Characteristic]
				readable, line.CharacteristicID = readable && charReadable, analytics.PtrOf(place.Characteristic)
			}
			if !id.IsNil(place.Series) {
				_, seriesReadable := seriesNames[place.Series]
				readable, line.SeriesID = readable && seriesReadable, analytics.PtrOf(place.Series)
			}
			if place.Bin != bin_stock.Outside() {
				_, binReadable := binNames[place.Bin]
				readable, line.BinID = readable && binReadable, analytics.PtrOf(place.Bin)
			}
			if readable && !book.IsZero() {
				e.Goods = append(e.Goods, line)
			}
		}
		slices.SortFunc(e.Goods, func(a, b GoodsLine) int {
			ap, bp := a.place(), b.place()
			return cmp.Or(
				cmp.Compare(binNames[ap.Bin], binNames[bp.Bin]),
				cmp.Compare(itemNames[a.ItemID], itemNames[b.ItemID]),
				cmp.Compare(a.ItemID.String(), b.ItemID.String()),
				cmp.Compare(charNames[ap.Characteristic], charNames[bp.Characteristic]),
				cmp.Compare(ap.Characteristic.String(), bp.Characteristic.String()),
				cmp.Compare(seriesNames[ap.Series], seriesNames[bp.Series]),
				cmp.Compare(ap.Series.String(), bp.Series.String()),
			)
		})
		for i := range e.Goods {
			e.Goods[i].LineNo = i + 1
		}
		return nil
	}
}
