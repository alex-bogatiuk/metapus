package content

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/bins"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item_characteristic"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item_series"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/bin_stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/work_in_progress"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/series_trace"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/analytics_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/item_repo"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/series_trace_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/posting"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

// ItemCharacteristics is the independent functional option «Характеристики номенклатуры».
var ItemCharacteristics = registry.NewOption(
	item_characteristic.Option,
	"Характеристики номенклатуры",
	registry.OptionCanDisable(analytics.CanDisableCharacteristics(analytics_repo.OccupiedCharacteristics)),
)

// ItemSeries is the independent functional option «Серии и партии номенклатуры».
var ItemSeries = registry.NewOption(
	item_series.Option,
	"Серии и партии номенклатуры",
	registry.OptionCanDisable(analytics.CanDisableSeries(analytics_repo.OccupiedSeries)),
)

// SeriesTrace is the key of the batch traceability & stock availability processing.
const SeriesTrace = "series_trace"

type analyticsOptions struct {
	charEnabled   analytics.Enabled
	seriesEnabled analytics.Enabled
}

func registerAnalytics(reg *registry.Registry, binsEnabled bins.Enabled) analyticsOptions {
	registerMarking(reg)
	registry.DeclareOption(reg, ItemCharacteristics)
	registry.DeclareOption(reg, ItemSeries)
	charEnabled := registry.HoldOption(reg, ItemCharacteristics)
	seriesEnabled := registry.HoldOption(reg, ItemSeries)

	reg.RegisterCatalog(registry.Catalog[item_characteristic.ItemCharacteristic](registry.Presentation{
		Singular:       "Характеристика номенклатуры",
		Plural:         "Характеристики номенклатуры",
		NewLabel:       "Новая характеристика",
		Genitive:       "характеристику номенклатуры",
		GenitivePlural: "характеристик номенклатуры",
		Description:    "Варианты исполнения товара: размер, цвет, типоразмер шины или исполнение запчасти. Остатки, заказы и себестоимость ведутся раздельно.",
	}).Option(ItemCharacteristics).Configure(func(s *domain.CatalogService[*item_characteristic.ItemCharacteristic]) {
		s.Hooks().OnBeforeCreate(item_characteristic.BeforeCreate(item_repo.Reader{}))
		s.Hooks().OnBeforeUpdate(item_characteristic.BeforeUpdate(item_repo.Reader{}, analytics_repo.CharacteristicWriter{}))
	}))

	reg.RegisterCatalog(registry.Catalog[item_series.ItemSeries](registry.Presentation{
		Singular:       "Серия номенклатуры",
		Plural:         "Серии и партии номенклатуры",
		NewLabel:       "Новая серия (партия)",
		Genitive:       "серию номенклатуры",
		GenitivePlural: "серий и партий номенклатуры",
		Description:    "Партии поступления, сроки годности и уникальные серийные номера. Прослеживаются от прихода через склад, розницу и цех до расхода и возврата.",
	}).Option(ItemSeries).ListSearch(registry.ListSearchField{Path: "batchNumber"}).Configure(func(s *domain.CatalogService[*item_series.ItemSeries]) {
		s.Hooks().OnBeforeCreate(item_series.BeforeCreate(item_repo.Reader{}, analytics_repo.SeriesWriter{}, charEnabled))
		s.Hooks().OnBeforeUpdate(item_series.BeforeUpdate(item_repo.Reader{}, analytics_repo.SeriesWriter{}, charEnabled))
	}))

	registerSeriesTrace(reg, charEnabled, seriesEnabled, binsEnabled)
	return analyticsOptions{charEnabled: charEnabled, seriesEnabled: seriesEnabled}
}

// configureAnalytics validates characteristic & series lines on create, update
// and post (before register movements).
func configureAnalytics[T any, PT interface {
	registry.DocumentModel[T]
	analytics.Document
}](s *domain.BaseDocumentService[PT], stored analytics.Stored, opts analyticsOptions) {
	save := func(ctx context.Context, doc PT) error {
		return analytics.Save(ctx, item_repo.Reader{}, analytics_repo.Reader{}, stored, opts.charEnabled, opts.seriesEnabled, doc)
	}
	post := func(ctx context.Context, doc PT) error {
		return analytics.Check(ctx, item_repo.Reader{}, analytics_repo.Reader{}, opts.charEnabled, opts.seriesEnabled, doc)
	}
	s.GetHooks().OnBeforeCreate(save)
	s.GetHooks().OnBeforeUpdate(save)
	s.GetHooks().On(domain.TransactionPost, post)
	configureMarking(s)
}

// configureSeriesOrigins keeps cat_item_series.origin_document in sync when a
// receipt or surplus document is posted, reposted, unposted or deleted.
func configureSeriesOrigins[T any, PT interface {
	registry.DocumentModel[T]
	SeriesIDs() []id.ID
}](s *domain.BaseDocumentService[PT], table string) {
	stored := analytics_repo.StoredIn(table, false, true)
	sync := func(ctx context.Context, doc PT) error {
		prev, err := stored(ctx, doc.GetID())
		if err != nil {
			return err
		}
		ids := doc.SeriesIDs()
		for sid := range prev.Series {
			ids = append(ids, sid)
		}
		return analytics.SyncOrigins(ctx, analytics_repo.OriginUpdater{}, ids)
	}
	s.GetHooks().On(domain.TransactionPost, sync)
	s.GetHooks().On(domain.TransactionUnpost, sync)
	s.GetHooks().On(domain.TransactionSetDeletionMark, sync)
}

// composeControl chains two accumulation register controls so neither overwrites
// the other (Register.Control stores a single function).
func composeControl[M any](
	first func(context.Context, posting.Postable, []M) error,
	second func(context.Context, posting.Postable, []M) error,
) func(context.Context, posting.Postable, []M) error {
	return func(ctx context.Context, doc posting.Postable, balances []M) error {
		if first != nil {
			if err := first(ctx, doc, balances); err != nil {
				return err
			}
		}
		if second != nil {
			return second(ctx, doc, balances)
		}
		return nil
	}
}

func stockAnalyticsControl(opts analyticsOptions) func(context.Context, posting.Postable, []stock.Movement) error {
	return func(ctx context.Context, _ posting.Postable, balances []stock.Movement) error {
		rows := make([]analytics.BalanceRow, len(balances))
		for i, b := range balances {
			rows[i] = analytics.BalanceRow{CharacteristicID: b.CharacteristicID, SeriesID: b.SeriesID, Quantity: b.Quantity}
		}
		return analytics.CheckBalances(ctx, opts.charEnabled, opts.seriesEnabled, analytics_repo.Reader{}, rows, true)
	}
}

func binStockAnalyticsControl(opts analyticsOptions) func(context.Context, posting.Postable, []bin_stock.Movement) error {
	return func(ctx context.Context, _ posting.Postable, balances []bin_stock.Movement) error {
		rows := make([]analytics.BalanceRow, len(balances))
		for i, b := range balances {
			rows[i] = analytics.BalanceRow{CharacteristicID: b.CharacteristicID, SeriesID: b.SeriesID, Quantity: b.Quantity}
		}
		return analytics.CheckBalances(ctx, opts.charEnabled, opts.seriesEnabled, nil, rows, false)
	}
}

func workshopAnalyticsControl(opts analyticsOptions) func(context.Context, posting.Postable, []work_in_progress.Movement) error {
	return func(ctx context.Context, _ posting.Postable, balances []work_in_progress.Movement) error {
		rows := make([]analytics.BalanceRow, len(balances))
		for i, b := range balances {
			rows[i] = analytics.BalanceRow{CharacteristicID: b.CharacteristicID, SeriesID: b.SeriesID, Quantity: b.Quantity}
		}
		return analytics.CheckBalances(ctx, opts.charEnabled, opts.seriesEnabled, analytics_repo.Reader{}, rows, true)
	}
}

func customerOrdersAnalyticsControl(opts analyticsOptions) func(context.Context, posting.Postable, []customer_orders.Movement) error {
	return func(ctx context.Context, _ posting.Postable, balances []customer_orders.Movement) error {
		rows := make([]analytics.BalanceRow, len(balances))
		for i, b := range balances {
			rows[i] = analytics.BalanceRow{CharacteristicID: b.CharacteristicID, Quantity: b.Quantity}
		}
		return analytics.CheckBalances(ctx, opts.charEnabled, nil, nil, rows, false)
	}
}

func supplierOrdersAnalyticsControl(opts analyticsOptions) func(context.Context, posting.Postable, []supplier_orders.Movement) error {
	return func(ctx context.Context, _ posting.Postable, balances []supplier_orders.Movement) error {
		rows := make([]analytics.BalanceRow, len(balances))
		for i, b := range balances {
			rows[i] = analytics.BalanceRow{CharacteristicID: b.CharacteristicID, Quantity: b.Quantity}
		}
		return analytics.CheckBalances(ctx, opts.charEnabled, nil, nil, rows, false)
	}
}

type seriesTraceParams struct {
	SeriesID         *id.ID `json:"seriesId,omitempty" meta:"label:Серия (партия),ref:item_series"`
	DocumentType     string `json:"documentType,omitempty" meta:"label:Тип документа"`
	DocumentID       *id.ID `json:"documentId,omitempty" meta:"label:Документ,type:id"`
	OrganizationID   *id.ID `json:"organizationId,omitempty" meta:"label:Организация,ref:organization"`
	WarehouseID      *id.ID `json:"warehouseId,omitempty" meta:"label:Склад,ref:warehouse"`
	ItemID           *id.ID `json:"itemId,omitempty" meta:"label:Номенклатура,ref:item"`
	CharacteristicID *id.ID `json:"characteristicId,omitempty" meta:"label:Характеристика,ref:item_characteristic"`
	CustomerOrderID  *id.ID `json:"customerOrderId,omitempty" meta:"label:Заказ покупателя,ref:customer_order"`
	BinID            *id.ID `json:"binId,omitempty" meta:"label:Ячейка,ref:storage_bin"`
}

func registerSeriesTrace(reg *registry.Registry, charEnabled, seriesEnabled analytics.Enabled, binsEnabled bins.Enabled) {
	svc := series_trace.Service{
		Reader:        series_trace_repo.Reader{},
		Access:        seriesTraceAccess{},
		CharEnabled:   charEnabled,
		SeriesEnabled: seriesEnabled,
		BinsEnabled:   analytics.Enabled(binsEnabled),
	}
	reg.RegisterProcessing(registry.Processing[seriesTraceParams]{
		Key:         SeriesTrace,
		Label:       "Прослеживание партий и подбор остатков",
		Subsystem:   "Закупки и склад",
		Description: "История движения партии от документа поступления до расхода, цеха и возврата, а также подбор доступных характеристик и партий на складе.",
		Commands: []processing.Command[seriesTraceParams]{
			{
				Key:   "trace",
				Label: "Проследить партию",
				Preview: func(ctx context.Context, p seriesTraceParams) (processing.Result, error) {
					var sid id.ID
					if p.SeriesID != nil {
						sid = *p.SeriesID
					}
					res, err := svc.Trace(ctx, sid)
					if err != nil {
						return processing.Result{}, err
					}
					return processing.Output("История движения серии (партии)", res)
				},
			},
			{
				Key:   "document_batches",
				Label: "Партии документа",
				Preview: func(ctx context.Context, p seriesTraceParams) (processing.Result, error) {
					var docID id.ID
					if p.DocumentID != nil {
						docID = *p.DocumentID
					}
					res, err := svc.DocumentBatches(ctx, p.DocumentType, docID)
					if err != nil {
						return processing.Result{}, err
					}
					return processing.Output("Партии, затронутые документом", res)
				},
			},
			{
				Key:   "available",
				Label: "Подобрать по остаткам",
				Preview: func(ctx context.Context, p seriesTraceParams) (processing.Result, error) {
					req := series_trace.AvailableRequest{
						CharacteristicID: p.CharacteristicID,
						CustomerOrderID:  p.CustomerOrderID,
						BinID:            p.BinID,
					}
					if p.OrganizationID != nil {
						req.OrganizationID = *p.OrganizationID
					}
					if p.WarehouseID != nil {
						req.WarehouseID = *p.WarehouseID
					}
					if p.ItemID != nil {
						req.ItemID = *p.ItemID
					}
					res, err := svc.Available(ctx, req)
					if err != nil {
						return processing.Result{}, err
					}
					return processing.Output("Доступные остатки по характеристикам и партиям", res)
				},
			},
		},
	})
}

type seriesTraceAccess struct{}

func (seriesTraceAccess) StockScope(ctx context.Context) (series_trace.OrgScope, error) {
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return series_trace.OrgScope{Unrestricted: true}, nil
	}
	regKey := stock.Register.Key()
	if err := reads.RequireFields(ctx, regKey, "organization_id", "warehouse_id", "item_id", "customer_order_id", "quantity"); err != nil {
		return series_trace.OrgScope{}, err
	}
	if len(security.GetApplicableRules(ctx, regKey, "read")) > 0 {
		return series_trace.OrgScope{}, apperror.NewForbidden("Нет прав на сводный просмотр остатков при ограничениях на записи регистра")
	}
	scope := security.GetDataScope(ctx)
	if err := scope.CheckGranted(); err != nil {
		return series_trace.OrgScope{}, err
	}
	if scope.IsAdmin {
		return series_trace.OrgScope{Unrestricted: true}, nil
	}
	effective := scope.EffectiveDimensions(regKey)
	allowed, restricted := effective[settlement_parties.OrganizationDimension]
	if !restricted {
		return series_trace.OrgScope{Unrestricted: true}, nil
	}
	orgs := make([]id.ID, 0, len(allowed))
	for _, raw := range allowed {
		if parsed, err := id.Parse(raw); err == nil && !id.IsNil(parsed) {
			orgs = append(orgs, parsed)
		}
	}
	return series_trace.OrgScope{OrgIDs: orgs}, nil
}

func (seriesTraceAccess) CanAccessOrganization(ctx context.Context, orgID id.ID) bool {
	if _, ok := readaccess.FromContext(ctx); !ok {
		return true
	}
	return security.GetDataScope(ctx).CanAccessRecord(stock.Register.Key(), map[string]string{
		settlement_parties.OrganizationDimension: orgID.String(),
	})
}

func (seriesTraceAccess) FieldAllowed(ctx context.Context, register, column string) bool {
	p := security.GetFieldPolicy(ctx, register, "read")
	return p == nil || p.IsFieldAllowed(column)
}

func (seriesTraceAccess) BinsReadable(ctx context.Context) bool {
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return true
	}
	return reads.RequireFields(ctx, bin_stock.Register.Key(), "organization_id", "warehouse_id", "item_id", "bin_id", "quantity") == nil &&
		len(security.GetApplicableRules(ctx, bin_stock.Register.Key(), "read")) == 0
}

func (seriesTraceAccess) WorkshopReadable(ctx context.Context) bool {
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return true
	}
	return reads.RequireFields(ctx, work_in_progress.Register.Key(), "organization_id", "work_order_id", "line_code", "item_id", "warehouse_id", "quantity") == nil &&
		len(security.GetApplicableRules(ctx, work_in_progress.Register.Key(), "read")) == 0
}

func (seriesTraceAccess) MayReadSeries(ctx context.Context, seriesID id.ID) (bool, error) {
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return true, nil
	}
	rows, err := reads.ReadIDsWithDeletionMarked(ctx, item_series.Definition.Key, []id.ID{seriesID})
	if apperror.IsForbidden(err) {
		return false, nil
	}
	return len(rows) == 1, err
}

func (seriesTraceAccess) MayReadItem(ctx context.Context, itemID id.ID) (bool, error) {
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return true, nil
	}
	rows, err := reads.ReadIDsWithDeletionMarked(ctx, item.Definition.Key, []id.ID{itemID})
	if apperror.IsForbidden(err) {
		return false, nil
	}
	return len(rows) == 1, err
}

func (seriesTraceAccess) Names(ctx context.Context, catalog string, ids []id.ID) (map[id.ID]string, error) {
	if _, ok := readaccess.FromContext(ctx); !ok {
		return map[id.ID]string{}, nil
	}
	names, err := readableNames(ctx, catalog, ids)
	if apperror.IsForbidden(err) {
		return map[id.ID]string{}, nil
	}
	return names, err
}

func (seriesTraceAccess) Present(ctx context.Context, refs []entity.TypedRef) (map[entity.TypedRef]domain.RefResolveResult, error) {
	return stock.Register.Present(ctx, refs)
}

var _ series_trace.Access = seriesTraceAccess{}
