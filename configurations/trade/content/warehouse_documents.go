package content

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/bins"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item_characteristic"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item_series"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/storage_bin"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/stock_count"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/stock_surplus"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/stock_transfer"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/stock_write_off"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/bin_stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock_operations"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/printforms"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/analytics_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/settlement_parties_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/stock_count_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/storage_bin_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres/catalog_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
)

// stockCounts reads counts and the documents entered on their basis.
var stockCounts = stock_count_repo.Repo{WriteOffs: stock_write_off.Definition, Surpluses: stock_surplus.Definition}

// registerWarehouseDocuments declares what happens to goods between buying
// and selling them: transfers, write-offs, surpluses and the stock count the
// last two are entered on the basis of.
func registerWarehouseDocuments(reg *registry.Registry, binsEnabled bins.Enabled, analyticsOpts analyticsOptions) {
	reg.RegisterAccumulation(stock_operations.Register)
	reg.RegisterDocument(stockTransferRegistration{registry.Document[stock_transfer.StockTransfer](registry.Presentation{
		Singular: "Перемещение товаров", Plural: "Перемещения товаров", NewLabel: "Новое перемещение товаров", Genitive: "перемещение товаров",
		GenitivePlural: "перемещений товаров",
		Description:    "Товары, которые увезли с одного склада на другой. Перемещается только свободный остаток: резервы под заказы остаются на складе заказа.",
	}).Print(printforms.StockTransfer, printforms.StockTransferForm).Configure(func(s *domain.BaseDocumentService[*stock_transfer.StockTransfer]) {
		configureStockItems(s, func(d *stock_transfer.StockTransfer) []stock_transfer.GoodsLine { return d.Goods },
			func(l *stock_transfer.GoodsLine) id.ID { return l.ItemID })
		configureSettlementHooks(s, settlement_parties_repo.Reader{})
		configureAccountingCurrency(s)
		configureBins(s, storage_bin_repo.StoredIn("doc_stock_transfers__goods", "from_bin_id", "to_bin_id"), binsEnabled)
		configureAnalytics(s, analytics_repo.StoredIn("doc_stock_transfers__goods", true, true), analyticsOpts)
	})})
	reg.RegisterDocument(stockWriteOffRegistration{registry.Document[stock_write_off.StockWriteOff](registry.Presentation{
		Singular: "Списание товаров", Plural: "Списания товаров", NewLabel: "Новое списание товаров", Genitive: "списание товаров",
		GenitivePlural: "списаний товаров",
		Description:    "Бой, порча, недостача и расход на свои нужды. Проведённое списание уменьшает свободный остаток склада.",
	}).Print(printforms.StockWriteOff, printforms.StockWriteOffForm).Configure(func(s *domain.BaseDocumentService[*stock_write_off.StockWriteOff]) {
		configureStockItems(s, func(d *stock_write_off.StockWriteOff) []stock_write_off.GoodsLine { return d.Goods },
			func(l *stock_write_off.GoodsLine) id.ID { return l.ItemID })
		configureSettlementHooks(s, settlement_parties_repo.Reader{})
		configureAccountingCurrency(s)
		configureBins(s, storage_bin_repo.StoredIn("doc_stock_write_offs__goods", "bin_id"), binsEnabled)
		configureAnalytics(s, analytics_repo.StoredIn("doc_stock_write_offs__goods", true, true), analyticsOpts)
	})})
	reg.RegisterDocument(stockSurplusRegistration{registry.Document[stock_surplus.StockSurplus](registry.Presentation{
		Singular: "Оприходование товаров", Plural: "Оприходования товаров", NewLabel: "Новое оприходование товаров", Genitive: "оприходование товаров",
		GenitivePlural: "оприходований товаров",
		Description:    "Товары, которые нашли на складе сверх учёта. Их цена войдёт в себестоимость: пустую цену подставит программа.",
	}).Configure(func(s *domain.BaseDocumentService[*stock_surplus.StockSurplus]) {
		configureStockItems(s, func(d *stock_surplus.StockSurplus) []stock_surplus.GoodsLine { return d.Goods },
			func(l *stock_surplus.GoodsLine) id.ID { return l.ItemID })
		configureSettlementHooks(s, settlement_parties_repo.Reader{})
		configureAccountingCurrency(s)
		s.GetHooks().OnBeforeCreate(stock_surplus.Complete)
		s.GetHooks().OnBeforeUpdate(stock_surplus.Complete)
		configureBins(s, storage_bin_repo.StoredIn("doc_stock_surpluses__goods", "bin_id"), binsEnabled)
		configureAnalytics(s, analytics_repo.StoredIn("doc_stock_surpluses__goods", true, true), analyticsOpts)
		configureSeriesOrigins(s, "doc_stock_surpluses__goods")
	})})
	access := stockCountAccess{}
	reg.RegisterDocument(registry.Document[stock_count.StockCount](registry.Presentation{
		Singular: "Инвентаризация", Plural: "Инвентаризации", NewLabel: "Новая инвентаризация", Genitive: "инвентаризацию",
		GenitivePlural: "инвентаризаций",
		Description:    "Сверка учётных остатков склада с фактическими. Остатки она не меняет: на её основании вводят списание недостачи и оприходование излишков.",
	}).FillPart("goods", "Заполнить по остаткам", stock_count.Fill(access, settlement_parties_repo.Reader{}, binsEnabled, analyticsOpts.charEnabled, analyticsOpts.seriesEnabled)).
		Print(printforms.StockCount, printforms.StockCountForm).Configure(func(s *domain.BaseDocumentService[*stock_count.StockCount]) {
		configureStockItems(s, func(d *stock_count.StockCount) []stock_count.GoodsLine { return d.Goods },
			func(l *stock_count.GoodsLine) id.ID { return l.ItemID })
		configureSettlementHooks(s, settlement_parties_repo.Reader{})
		configureBins(s, storage_bin_repo.StoredIn("doc_stock_counts__goods", "bin_id"), binsEnabled)
		configureAnalytics(s, analytics_repo.StoredIn("doc_stock_counts__goods", true, true), analyticsOpts)
		hook := stock_count.BeforeSave(binsEnabled, analyticsOpts.charEnabled, analyticsOpts.seriesEnabled)
		s.GetHooks().OnBeforeCreate(hook)
		s.GetHooks().OnBeforeUpdate(hook)
	}))
	reg.RegisterBasis(registry.Basis("Списание недостачи", stock_write_off.FromStockCount(access, stockCounts.EnteredIn(stock_count.Shortage))))
	reg.RegisterBasis(registry.Basis("Оприходование излишков", stock_surplus.FromStockCount(access, stockCounts.EnteredIn(stock_count.Surplus), accountingCurrency)))
}

func accountingCurrency(ctx context.Context) (id.ID, error) {
	currency, err := catalog_repo.AccountingCurrency(ctx)
	return currency.ID, err
}

// configureAccountingCurrency gives a new document the tenant's accounting
// currency, whatever the request says. A stored one keeps its own.
func configureAccountingCurrency[T any, PT interface {
	registry.DocumentModel[T]
	AccountingCurrency() *id.ID
}](s *domain.BaseDocumentService[PT]) {
	s.GetHooks().OnBeforeCreate(func(ctx context.Context, doc PT) error {
		currency, err := accountingCurrency(ctx)
		if err != nil {
			return err
		}
		*doc.AccountingCurrency() = currency
		return nil
	})
}

// stockCountAccess answers stock_count.Access by the request's read access.
type stockCountAccess struct{}

func (stockCountAccess) MayReadStock(ctx context.Context, organization id.ID, byBins bool) bool {
	reads, ok := readaccess.FromContext(ctx)
	return ok && mayReadBalances(ctx, reads, stock.Register.Key(), organization, "organization_id", "warehouse_id", "item_id", "customer_order_id", "quantity") &&
		(!byBins || mayReadBalances(ctx, reads, bin_stock.Register.Key(), organization, "organization_id", "warehouse_id", "item_id", "bin_id", "quantity"))
}

func (stockCountAccess) MayReadCount(ctx context.Context, byBins bool) bool {
	reads, ok := readaccess.FromContext(ctx)
	fields := []string{"date", "organization_id", "warehouse_id", "goods.item_id", "goods.book", "goods.actual"}
	if byBins {
		fields = append(fields, "goods.bin_id")
	}
	return ok && reads.RequireFields(ctx, stock_count.Definition.Key, fields...) == nil
}

func (stockCountAccess) Items(ctx context.Context, items []id.ID) (map[id.ID]string, error) {
	return readableNames(ctx, item.Definition.Key, items)
}

func (stockCountAccess) Characteristics(ctx context.Context, ids []id.ID) (map[id.ID]string, error) {
	return readableNames(ctx, item_characteristic.Definition.Key, ids)
}

func (stockCountAccess) Series(ctx context.Context, ids []id.ID) (map[id.ID]string, error) {
	return readableNames(ctx, item_series.Definition.Key, ids)
}

func (stockCountAccess) Bins(ctx context.Context, places []id.ID) (map[id.ID]string, error) {
	return readableNames(ctx, storage_bin.Definition.Key, places)
}

// readableNames names those of the objects the user may read, marked for
// deletion too: such goods may still be at the warehouse.
func readableNames(ctx context.Context, key string, objects []id.ID) (map[id.ID]string, error) {
	names := make(map[id.ID]string, len(objects))
	if len(objects) == 0 {
		return names, nil
	}
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return nil, apperror.NewForbidden("Не удалось проверить права на чтение справочников")
	}
	rows, err := reads.ReadIDsWithDeletionMarked(ctx, key, objects)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		names[row.ID], _ = row.Fields["name"].(string)
	}
	return names, nil
}

var _ stock_count.Access = stockCountAccess{}

// The registrations below declare the fields behind the movements, as
// goodsReceiptRegistration does for the receipt. The kind of an operation is
// the document itself, and only the month closing writes the cost of a transfer
// and a write-off.
type stockTransferRegistration struct {
	*registry.AutoDocument[stock_transfer.StockTransfer, *stock_transfer.StockTransfer]
}

func (stockTransferRegistration) MovementSources() map[string][]string {
	return map[string][]string{
		"organization_id": {"organization_id"}, "warehouse_id": {"from_warehouse_id", "to_warehouse_id"}, "to_warehouse_id": {"to_warehouse_id"},
		"item_id": {"goods.item_id"}, "characteristic_id": {"goods.characteristic_id"}, "series_id": {"goods.series_id"},
		"quantity": {"goods.quantity"}, "bin_id": {"goods.from_bin_id", "goods.to_bin_id"},
		"currency_id": {"currency_id"}, "customer_order_id": {}, "work_order_id": {}, "work_code": {}, "kind": {}, "cost": {},
	}
}

type stockWriteOffRegistration struct {
	*registry.AutoDocument[stock_write_off.StockWriteOff, *stock_write_off.StockWriteOff]
}

func (stockWriteOffRegistration) MovementSources() map[string][]string {
	return map[string][]string{
		"organization_id": {"organization_id"}, "warehouse_id": {"warehouse_id"}, "to_warehouse_id": {},
		"item_id": {"goods.item_id"}, "characteristic_id": {"goods.characteristic_id"}, "series_id": {"goods.series_id"},
		"quantity": {"goods.quantity"}, "bin_id": {"goods.bin_id"},
		"currency_id": {"currency_id"}, "customer_order_id": {}, "work_order_id": {}, "work_code": {}, "kind": {}, "cost": {},
	}
}

type stockSurplusRegistration struct {
	*registry.AutoDocument[stock_surplus.StockSurplus, *stock_surplus.StockSurplus]
}

func (stockSurplusRegistration) MovementSources() map[string][]string {
	return map[string][]string{
		"organization_id": {"organization_id"}, "warehouse_id": {"warehouse_id"}, "to_warehouse_id": {},
		"item_id": {"goods.item_id"}, "characteristic_id": {"goods.characteristic_id"}, "series_id": {"goods.series_id"},
		"quantity": {"goods.quantity"}, "bin_id": {"goods.bin_id"},
		"currency_id": {"currency_id"}, "customer_order_id": {}, "work_order_id": {}, "work_code": {}, "kind": {}, "cost": {"goods.amount", "goods.price", "total_amount"},
	}
}

var (
	_ registry.MovementSourceProvider = stockTransferRegistration{}
	_ registry.MovementSourceProvider = stockWriteOffRegistration{}
	_ registry.MovementSourceProvider = stockSurplusRegistration{}
)
