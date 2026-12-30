package content

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/bins"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/storage_bin"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/bin_transfer"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/bin_stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/analytics_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/settlement_parties_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/storage_bin_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
)

// StorageBins is the option «Складские ячейки»: a shop with one room does
// without them.
var StorageBins = registry.NewOption(storage_bin.Option, "Складские ячейки",
	registry.OptionCanDisable(bins.CanDisable(storage_bin_repo.OccupiedWarehouses)))

// registerBins declares the storage bins and returns what tells the invoices
// whether they are enabled.
func registerBins(reg *registry.Registry, analyticsOpts analyticsOptions) bins.Enabled {
	registry.DeclareOption(reg, StorageBins)
	enabled := registry.HoldOption(reg, StorageBins)
	reg.RegisterCatalog(registry.Catalog[storage_bin.StorageBin](registry.Presentation{
		Singular: "Складская ячейка", Plural: "Складские ячейки", NewLabel: "Новая складская ячейка", Genitive: "складскую ячейку",
		GenitivePlural: "складских ячеек",
		Description:    "Места хранения внутри склада: стеллаж, полка, короб. В накладных выбирают ячейку, в которую кладут товар или из которой берут.",
	}).Option(StorageBins).Configure(func(s *domain.CatalogService[*storage_bin.StorageBin]) {
		s.Hooks().OnBeforeUpdate(storage_bin.BeforeUpdate(storage_bin_repo.Writer{}))
	}))
	reg.RegisterAccumulation(bin_stock.Register)
	bin_stock.Register.Control(composeControl(bins.Control(enabled), binStockAnalyticsControl(analyticsOpts)))
	reg.RegisterDocument(binTransferRegistration{registry.Document[bin_transfer.BinTransfer](registry.Presentation{
		Singular: "Перемещение по ячейкам", Plural: "Перемещения по ячейкам", NewLabel: "Новое перемещение по ячейкам", Genitive: "перемещение по ячейкам",
		GenitivePlural: "перемещений по ячейкам",
		Description:    "Раскладка товара по ячейкам склада и перекладывание между ними. Пустая ячейка в строке означает товар вне ячеек.",
	}).Option(StorageBins).Configure(func(s *domain.BaseDocumentService[*bin_transfer.BinTransfer]) {
		configureStockItems(s, func(d *bin_transfer.BinTransfer) []bin_transfer.GoodsLine { return d.Goods },
			func(l *bin_transfer.GoodsLine) id.ID { return l.ItemID })
		configureSettlementHooks(s, settlement_parties_repo.Reader{})
		// A line of a transfer is nothing without its bins, so another warehouse
		// never takes them away.
		always := func(context.Context) (bool, error) { return true, nil }
		configureBins(s, storage_bin_repo.StoredIn("doc_bin_transfers__goods", "from_bin_id", "to_bin_id"), always)
		configureAnalytics(s, analytics_repo.StoredIn("doc_bin_transfers__goods", true, true), analyticsOpts)
	})})
	return enabled
}

// configureBins checks the bins the lines of a document name (bins.Save).
func configureBins[T any, PT interface {
	registry.DocumentModel[T]
	bins.Document
}](s *domain.BaseDocumentService[PT], stored bins.Stored, enabled bins.Enabled) {
	check := func(ctx context.Context, doc PT) error {
		return bins.Save(ctx, storage_bin_repo.Reader{}, stored, enabled, doc)
	}
	s.GetHooks().OnBeforeCreate(check)
	s.GetHooks().OnBeforeUpdate(check)
}

// binTransferRegistration declares the fields behind the transfer's movements,
// as goodsReceiptRegistration does for the receipt.
type binTransferRegistration struct {
	*registry.AutoDocument[bin_transfer.BinTransfer, *bin_transfer.BinTransfer]
}

func (binTransferRegistration) MovementSources() map[string][]string {
	return map[string][]string{
		"organization_id": {"organization_id"}, "warehouse_id": {"warehouse_id"}, "item_id": {"goods.item_id"},
		"characteristic_id": {"goods.characteristic_id"}, "series_id": {"goods.series_id"},
		"bin_id": {"goods.from_bin_id", "goods.to_bin_id"}, "quantity": {"goods.quantity"},
	}
}

var _ registry.MovementSourceProvider = binTransferRegistration{}
