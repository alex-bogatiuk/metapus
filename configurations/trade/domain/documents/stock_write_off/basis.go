package stock_write_off

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/stock_count"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

// FromStockCount fills a write-off with what the count has found missing and
// no write-off has taken yet, at the moment of the count.
func FromStockCount(access stock_count.Access, entered stock_count.Entered) func(context.Context, *stock_count.StockCount, *StockWriteOff) error {
	return func(ctx context.Context, count *stock_count.StockCount, doc *StockWriteOff) error {
		rest, err := count.Rest(ctx, access, entered, stock_count.Shortage)
		if err != nil {
			return err
		}
		if len(rest) == 0 {
			return apperror.NewValidation("По инвентаризации нечего списывать: недостачи нет или она уже есть в других списаниях")
		}
		doc.Date, doc.WarehouseID, doc.OrganizationID = count.Date, count.WarehouseID, new(*count.OrganizationID)
		doc.Goods = make([]GoodsLine, len(rest))
		for i, r := range rest {
			doc.Goods[i] = GoodsLine{
				LineID: id.New(), LineNo: i + 1,
				ItemID: r.ItemID, CharacteristicID: r.CharacteristicID, SeriesID: r.SeriesID,
				BinID: r.BinID, Quantity: r.Quantity,
			}
		}
		return nil
	}
}
