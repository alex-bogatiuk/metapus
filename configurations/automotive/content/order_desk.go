package content

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	binauto "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/storage_bin_automotive"
	soauto "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/supplier_order_automotive"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/order_desk"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/order_line_statuses"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/order_desk_repo"
	trade "github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/storage_bin"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/supplier_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/metadata"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

const _orderDesk = "order_desk"

// StorageBinExtension adds storage zones, coordinates and bin barcodes to trade's storage bins.
var StorageBinExtension = registry.Extend[storage_bin.StorageBin, binauto.StorageBinAutomotive](Name, Group).
	Search("barcode", binauto.NormalizeBarcode).
	MassEdit("zone", "rack", "row", "shelf")

// SupplierOrderGoodsExtension adds external portal tracking fields to trade's supplier order lines.
var SupplierOrderGoodsExtension = registry.ExtendPart[supplier_order.SupplierOrder, supplier_order.GoodsLine, soauto.GoodsLineAutomotive](Name, "goods")

type orderDeskParams struct {
	// Board filters
	OrganizationID  *id.ID `json:"organizationId,omitempty" meta:"label:Организация,ref:organization"`
	WarehouseID     *id.ID `json:"warehouseId,omitempty" meta:"label:Склад,ref:warehouse"`
	CustomerID      *id.ID `json:"customerId,omitempty" meta:"label:Покупатель,ref:counterparty"`
	CustomerOrderID *id.ID `json:"customerOrderId,omitempty" meta:"label:Заказ покупателя,ref:customer_order"`
	SupplierID      *id.ID `json:"supplierId,omitempty" meta:"label:Поставщик,ref:counterparty"`
	Readiness       string `json:"readiness,omitempty" meta:"label:Готовность"`
	Query           string `json:"query,omitempty" meta:"label:Поиск" binding:"max=200"`
	IncludeClosed   bool   `json:"includeClosed,omitempty" meta:"label:Включая закрытые"`

	// Line targeting
	CustomerOrderVersion int    `json:"customerOrderVersion,omitempty" meta:"label:Версия заказа покупателя"`
	OrderLine            int    `json:"orderLine,omitempty" meta:"label:Код строки заказа"`
	SupplierOrderID      *id.ID `json:"supplierOrderId,omitempty" meta:"label:Заказ поставщику,ref:supplier_order"`
	SupplierOrderVersion int    `json:"supplierOrderVersion,omitempty" meta:"label:Версия заказа поставщику"`
	SupplierLineCode     int    `json:"supplierLineCode,omitempty" meta:"label:Код строки поставщика"`

	// Tracking / refusal / reorder fields
	ExternalNumber string            `json:"externalNumber,omitempty" meta:"label:Внешний номер" binding:"max=120"`
	ExpectedDate   *types.Date       `json:"expectedDate,omitempty" meta:"label:Ожидаемая дата"`
	SupplierStatus soauto.LineStatus `json:"supplierStatus,omitempty" meta:"label:Статус поставщика"`
	RefusalReason  string            `json:"refusalReason,omitempty" meta:"label:Причина отказа" binding:"max=300"`
	Comment        string            `json:"comment,omitempty" meta:"label:Комментарий" binding:"max=300"`
	Quantity       types.Quantity    `json:"quantity,omitempty" meta:"label:Количество"`
	ContractID     *id.ID            `json:"contractId,omitempty" meta:"label:Договор,ref:contract"`
	CurrencyID     *id.ID            `json:"currencyId,omitempty" meta:"label:Валюта,ref:currency"`
	Price          *types.MinorUnits `json:"price,omitempty" meta:"label:Цена"`
	Post           bool              `json:"post,omitempty" meta:"label:Провести сразу"`

	// Substitution fields
	NewItemID      *id.ID `json:"newItemId,omitempty" meta:"label:Новый товар,ref:item"`
	NewBrandID     *id.ID `json:"newBrandId,omitempty" meta:"label:Бренд замены,ref:part_brand"`
	NewArticle     string `json:"newArticle,omitempty" meta:"label:Артикул замены" binding:"max=120"`
	NewName        string `json:"newName,omitempty" meta:"label:Наименование замены" binding:"max=250"`
	FitmentChecked bool   `json:"fitmentChecked,omitempty" meta:"label:Применимость проверена"`

	// Issue / label fields
	OnlyReady bool   `json:"onlyReady,omitempty" meta:"label:Только готовые позиции"`
	ReceiptID *id.ID `json:"receiptId,omitempty" meta:"label:Приходная накладная,ref:goods_receipt"`
	Copies    int    `json:"copies,omitempty" meta:"label:Экземпляров"`
}

type orderDeskService struct {
	binsEnabled    func(context.Context) (bool, error)
	createItem     func(context.Context, *item.Item) error
	customerOrders registry.DocumentOutput[customer_order.CustomerOrder, *customer_order.CustomerOrder]
	supplierOrders registry.DocumentOutput[supplier_order.SupplierOrder, *supplier_order.SupplierOrder]
	goodsIssues    registry.DocumentOutput[goods_issue.GoodsIssue, *goods_issue.GoodsIssue]
}

func registerOrderDesk(reg *registry.Registry) {
	registerStorageBinZones()
	registerSupplierLineStatuses()
	registerOrderLineEventKinds()

	reg.RegisterExtension(StorageBinExtension)
	reg.RegisterExtension(SupplierOrderGoodsExtension)
	reg.RegisterInformation(order_line_statuses.Register)

	binsEnabled := registry.HoldOption(reg, trade.StorageBins)
	registry.ReplacePoint(reg, trade.ReceiptPosted, func(next trade.ReceiptObserver) trade.ReceiptObserver {
		return receiptReadyObserver{next: next, binsEnabled: binsEnabled}
	})
	registry.ReplacePoint(reg, trade.IssueDrafts, func(next trade.IssueDraftCompleter) trade.IssueDraftCompleter {
		return issueBinPicker{next: next, binsEnabled: binsEnabled}
	})

	svc := &orderDeskService{
		binsEnabled:    binsEnabled,
		createItem:     registry.CatalogCreator[item.Item](reg, _orderDesk),
		customerOrders: registry.DocumentOutputs[customer_order.CustomerOrder](reg, nil),
		supplierOrders: registry.DocumentOutputs[supplier_order.SupplierOrder](reg, nil),
		goodsIssues:    registry.DocumentOutputs[goods_issue.GoodsIssue](reg, nil),
	}

	reg.RegisterProcessing(registry.Processing[orderDeskParams]{
		Key: _orderDesk, Label: "Стол заказов", Subsystem: "Продажи",
		Description: "Контроль строк заказов: внешние номера и сроки поставщиков, отказы, замены с сохранением исходного запроса, перезаказ, готовность, этикетки и подбор по зонам хранения при выдаче.",
		Commands: []processing.Command[orderDeskParams]{
			{Key: "board", Label: "Показать стол заказов", Preview: svc.board},
			{Key: "history", Label: "История строки", Preview: svc.history},
			{Key: "update_line", Label: "Обновить статус и срок", Restricted: true, Run: svc.updateLine},
			{Key: "refuse", Label: "Зафиксировать отказ поставщика", Restricted: true, Run: svc.refuse},
			{Key: "reorder", Label: "Перезаказать у поставщика", Restricted: true, Run: svc.reorder},
			{Key: "substitute", Label: "Заменить артикул", Restricted: true, Run: svc.substitute},
			{Key: "pick_issue", Label: "Подобрать к выдаче", Preview: svc.pickIssue},
			{Key: "create_issue", Label: "Оформить выдачу", Restricted: true, Run: svc.createIssue},
			{Key: "labels", Label: "Этикетка заказа", Preview: svc.labels},
			{Key: "notify_ready", Label: "Уведомить о готовности", Restricted: true, Run: svc.notifyReady},
		},
	})
}

func registerStorageBinZones() {
	values := make([]metadata.EnumValue, len(binauto.Zones))
	for i, z := range binauto.Zones {
		values[i] = metadata.EnumValue{Value: string(z.Value), Label: z.Label}
	}
	metadata.RegisterEnum[binauto.Zone](values)
}

func registerSupplierLineStatuses() {
	values := make([]metadata.EnumValue, len(soauto.Statuses))
	for i, s := range soauto.Statuses {
		values[i] = metadata.EnumValue{Value: string(s.Value), Label: s.Label}
	}
	metadata.RegisterEnum[soauto.LineStatus](values)
}

func registerOrderLineEventKinds() {
	values := make([]metadata.EnumValue, len(order_line_statuses.Events))
	for i, e := range order_line_statuses.Events {
		values[i] = metadata.EnumValue{Value: string(e.Value), Label: e.Label}
	}
	metadata.RegisterEnum[order_line_statuses.EventKind](values)
}

type orderDeskBoard struct {
	BinsEnabled bool             `json:"binsEnabled"`
	Summary     orderDeskSummary `json:"summary"`
	Rows        []orderDeskRow   `json:"rows"`
}

type orderDeskSummary struct {
	Total      int `json:"total"`
	NeedsOrder int `json:"needsOrder"`
	InSupply   int `json:"inSupply"`
	Ready      int `json:"ready"`
	Refused    int `json:"refused"`
	Shipped    int `json:"shipped"`
}

type orderDeskRow struct {
	CustomerOrderID      id.ID                    `json:"customerOrderId"`
	CustomerOrderNumber  string                   `json:"customerOrderNumber"`
	CustomerOrderDate    time.Time                `json:"customerOrderDate"`
	CustomerOrderVersion int                      `json:"customerOrderVersion"`
	OrganizationID       id.ID                    `json:"organizationId"`
	WarehouseID          id.ID                    `json:"warehouseId"`
	WarehouseName        string                   `json:"warehouseName,omitempty"`
	CustomerID           id.ID                    `json:"customerId"`
	CustomerName         string                   `json:"customerName,omitempty"`
	VehicleDisplay       string                   `json:"vehicleDisplay,omitempty"`
	OrderReadiness       order_desk.OrderReadiness `json:"orderReadiness"`
	OrderReadinessLabel  string                   `json:"orderReadinessLabel"`

	LineID           id.ID                `json:"lineId"`
	LineNo           int                  `json:"lineNo"`
	LineCode         int                  `json:"lineCode"`
	ItemID           id.ID                `json:"itemId"`
	ItemName         string               `json:"itemName"`
	BrandName        string               `json:"brandName,omitempty"`
	Article          string               `json:"article,omitempty"`
	RequestedArticle string               `json:"requestedArticle,omitempty"`
	OriginLineCode   int                  `json:"originLineCode,omitempty"`
	FitmentChecked   bool                 `json:"fitmentChecked"`
	Unit             string               `json:"unit,omitempty"`
	Price            string               `json:"price,omitempty"`
	CurrencyCode     string               `json:"currencyCode,omitempty"`

	Ordered        types.Quantity       `json:"ordered"`
	Shipped        types.Quantity       `json:"shipped"`
	Awaited        types.Quantity       `json:"awaited"`
	Reserved       types.Quantity       `json:"reserved"`
	Placed         types.Quantity       `json:"placed"`
	Received       types.Quantity       `json:"received"`
	Lacking        types.Quantity       `json:"lacking"`
	Readiness      order_desk.Readiness `json:"readiness"`
	ReadinessLabel string               `json:"readinessLabel"`

	LastStatus     string                   `json:"lastStatus,omitempty"`
	LastStatusCode string                   `json:"lastStatusCode,omitempty"`
	LastEventAt    *time.Time               `json:"lastEventAt,omitempty"`
	LastReason     string                   `json:"lastReason,omitempty"`
	ExternalNumber string                   `json:"externalNumber,omitempty"`
	ExpectedDate   string                   `json:"expectedDate,omitempty"`
	Allocations    []supplierAllocationView `json:"allocations"`
	PickBins       []pickBinView            `json:"pickBins"`
}

type supplierAllocationView struct {
	SupplierOrderID     id.ID             `json:"supplierOrderId"`
	SupplierOrderNumber string            `json:"supplierOrderNumber"`
	Version             int               `json:"version"`
	Posted              bool              `json:"posted"`
	Status              string            `json:"status"`
	SupplierID          id.ID             `json:"supplierId"`
	SupplierName        string            `json:"supplierName,omitempty"`
	SupplierLineID      id.ID             `json:"supplierLineId"`
	SupplierLineCode    int               `json:"supplierLineCode"`
	Quantity            types.Quantity    `json:"quantity"`
	Refused             types.Quantity    `json:"refused"`
	Cancelled           types.Quantity    `json:"cancelled"`
	Awaited             types.Quantity    `json:"awaited"`
	Received            types.Quantity    `json:"received"`
	ExternalNumber      string            `json:"externalNumber,omitempty"`
	ExpectedDate        string            `json:"expectedDate,omitempty"`
	SupplierStatus      soauto.LineStatus `json:"supplierStatus,omitempty"`
	SupplierStatusLabel string            `json:"supplierStatusLabel,omitempty"`
	SubstituteArticle   string            `json:"substituteArticle,omitempty"`
	RefusalReason       string            `json:"refusalReason,omitempty"`
}

type pickBinView struct {
	BinID     *id.ID         `json:"binId,omitempty"`
	BinCode   string         `json:"binCode,omitempty"`
	BinName   string         `json:"binName"`
	Zone      binauto.Zone   `json:"zone,omitempty"`
	ZoneLabel string         `json:"zoneLabel,omitempty"`
	Location  string         `json:"location,omitempty"`
	Barcode   string         `json:"barcode,omitempty"`
	Quantity  types.Quantity `json:"quantity"`
}

type historyEntryView struct {
	Period            time.Time                   `json:"period"`
	OrderLine         string                      `json:"orderLine"`
	Status            order_line_statuses.EventKind `json:"status"`
	StatusLabel       string                      `json:"statusLabel"`
	SupplierOrderID   *id.ID                      `json:"supplierOrderId,omitempty"`
	SupplierOrderNum  string                      `json:"supplierOrderNumber,omitempty"`
	SupplierLine      string                      `json:"supplierLine,omitempty"`
	ExternalNumber    string                      `json:"externalNumber,omitempty"`
	ExpectedDate      string                      `json:"expectedDate,omitempty"`
	OriginalArticle   string                      `json:"originalArticle,omitempty"`
	SubstituteArticle string                      `json:"substituteArticle,omitempty"`
	ItemID            *id.ID                      `json:"itemId,omitempty"`
	ItemName          string                      `json:"itemName,omitempty"`
	RefusalReason     string                      `json:"refusalReason,omitempty"`
	Author            string                      `json:"author,omitempty"`
}

func (s *orderDeskService) board(ctx context.Context, p orderDeskParams) (processing.Result, error) {
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return processing.Result{}, apperror.NewForbidden("Нет доступа к столу заказов")
	}
	if err := reads.RequireFields(ctx, "customer_order", "number", "date", "organization_id", "warehouse_id", "customer_id", "currency_id", "goods.item_id", "goods.code", "goods.quantity", "goods.reserve"); err != nil {
		return processing.Result{}, err
	}
	if err := reads.RequireFields(ctx, "item", "name", "article"); err != nil {
		return processing.Result{}, err
	}
	if !canReadOrderDeskRegisters(ctx, reads) {
		return processing.Result{}, apperror.NewForbidden("Нет прав на чтение регистров заказов и запасов")
	}
	binsOn, err := s.binsEnabled(ctx)
	if err != nil {
		return processing.Result{}, err
	}
	canReadBins := binsOn && canReadBinRegisters(ctx, reads)

	candidates, err := order_desk_repo.CustomerOrderIDs(ctx, order_desk_repo.BoardFilter{
		OrganizationID:  p.OrganizationID,
		WarehouseID:     p.WarehouseID,
		CustomerID:      p.CustomerID,
		CustomerOrderID: p.CustomerOrderID,
		SupplierID:      p.SupplierID,
		IncludeClosed:   p.IncludeClosed,
	})
	if err != nil {
		return processing.Result{}, err
	}
	readableOrders, err := readableIDs(ctx, reads, "customer_order", candidates)
	if err != nil {
		return processing.Result{}, err
	}
	if len(readableOrders) == 0 {
		return processing.Output("Активных заказов нет", orderDeskBoard{BinsEnabled: binsOn, Rows: []orderDeskRow{}})
	}

	headers, linesByOrder, err := order_desk_repo.OrdersData(ctx, readableOrders)
	if err != nil {
		return processing.Result{}, err
	}
	snap, err := order_desk_repo.SupplyBalances(ctx, readableOrders)
	if err != nil {
		return processing.Result{}, err
	}
	rawAllocs, err := order_desk_repo.SupplierAllocations(ctx, readableOrders)
	if err != nil {
		return processing.Result{}, err
	}
	latestEvents, err := order_desk_repo.LatestEvents(ctx, readableOrders)
	if err != nil {
		return processing.Result{}, err
	}

	// Filter supplier orders through readaccess.
	canReadSO := reads.RequireFields(ctx, "supplier_order", "number", "supplier_id", "goods.item_id", "goods.code", "goods.quantity", "goods.refused") == nil
	visibleSO := map[id.ID]bool{}
	if canReadSO && len(rawAllocs) > 0 {
		soIDs := make([]id.ID, 0, len(rawAllocs))
		for _, a := range rawAllocs {
			soIDs = append(soIDs, a.SupplierOrderID)
		}
		allowedSO, err := readableIDs(ctx, reads, "supplier_order", uniqueIDs(soIDs))
		if err == nil {
			for _, oid := range allowedSO {
				visibleSO[oid] = true
			}
		}
	}

	// Collect display names via readaccess (customers, warehouses, suppliers, vehicles, currencies).
	var customerIDs, warehouseIDs, supplierIDs, vehicleIDs, currencyIDs []id.ID
	for _, h := range headers {
		customerIDs = append(customerIDs, h.CustomerID)
		if !id.IsNil(h.WarehouseID) {
			warehouseIDs = append(warehouseIDs, h.WarehouseID)
		}
		if h.VehicleID != nil {
			vehicleIDs = append(vehicleIDs, *h.VehicleID)
		}
		if !id.IsNil(h.CurrencyID) {
			currencyIDs = append(currencyIDs, h.CurrencyID)
		}
	}
	for _, a := range rawAllocs {
		if visibleSO[a.SupplierOrderID] {
			supplierIDs = append(supplierIDs, a.SupplierID)
		}
	}
	customerNames := safeReadableNames(ctx, reads, "counterparty", uniqueIDs(customerIDs))
	supplierNames := safeReadableNames(ctx, reads, "counterparty", uniqueIDs(supplierIDs))
	warehouseNames := safeReadableNames(ctx, reads, "warehouse", uniqueIDs(warehouseIDs))
	vehicleNames := safeReadableNames(ctx, reads, "vehicle", uniqueIDs(vehicleIDs))
	currencyUnits, err := postgres.CurrencyUnits(ctx, uniqueIDs(currencyIDs))
	if err != nil {
		return processing.Result{}, err
	}

	// Field policy checks for optional fields via readaccess.
	showPrices := reads.RequireFields(ctx, "customer_order", "goods.price") == nil
	showRequested := reads.RequireFields(ctx, "customer_order", "goods.requested_article") == nil
	showVehicle := reads.RequireFields(ctx, "customer_order", "vehicle_id") == nil
	showVIN := reads.RequireFields(ctx, "customer_order", "vin") == nil

	// Group visible supplier allocations by (customer_order_id, item_id).
	allocsByKey := make(map[order_desk_repo.ItemKey][]supplierAllocationView)
	for _, a := range rawAllocs {
		if !visibleSO[a.SupplierOrderID] {
			continue
		}
		if p.SupplierID != nil && a.SupplierID != *p.SupplierID {
			continue
		}
		expected := ""
		if a.ExpectedDate != nil {
			expected = a.ExpectedDate.String()
		} else if a.HeaderExpected != nil {
			expected = a.HeaderExpected.String()
		}
		key := order_desk_repo.ItemKey{OrderID: a.CustomerOrderID, ItemID: a.ItemID}
		allocsByKey[key] = append(allocsByKey[key], supplierAllocationView{
			SupplierOrderID:     a.SupplierOrderID,
			SupplierOrderNumber: a.Number,
			Version:             a.Version,
			Posted:              a.Posted,
			Status:              a.Status,
			SupplierID:          a.SupplierID,
			SupplierName:        supplierNames[a.SupplierID],
			SupplierLineID:      a.LineID,
			SupplierLineCode:    a.LineCode,
			Quantity:            a.Quantity,
			Refused:             a.Refused,
			Cancelled:           a.Cancelled,
			Awaited:             a.Awaited,
			Received:            a.Received,
			ExternalNumber:      a.ExternalNumber,
			ExpectedDate:        expected,
			SupplierStatus:      a.SupplierStatus,
			SupplierStatusLabel: a.SupplierStatus.Label(),
			SubstituteArticle:   a.SubstituteArticle,
			RefusalReason:       a.RefusalReason,
		})
	}

	// Preload bin stocks grouped by (org, warehouse).
	type orgWh struct{ org, wh id.ID }
	binItemsByWh := make(map[orgWh][]id.ID)
	if canReadBins {
		for _, h := range headers {
			if id.IsNil(h.OrganizationID) || id.IsNil(h.WarehouseID) {
				continue
			}
			k := orgWh{h.OrganizationID, h.WarehouseID}
			for _, l := range linesByOrder[h.ID] {
				binItemsByWh[k] = append(binItemsByWh[k], l.ItemID)
			}
		}
	}
	binStocksByWh := make(map[orgWh]map[id.ID][]order_desk.BinStock, len(binItemsByWh))
	for k, items := range binItemsByWh {
		st, err := order_desk_repo.BinStocks(ctx, k.org, k.wh, uniqueIDs(items))
		if err != nil {
			return processing.Result{}, err
		}
		binStocksByWh[k] = st
	}

	query := strings.ToLower(strings.TrimSpace(p.Query))
	filterReadiness := strings.TrimSpace(p.Readiness)

	board := orderDeskBoard{BinsEnabled: binsOn, Rows: make([]orderDeskRow, 0, len(headers)*2)}
	for _, h := range headers {
		orderLines := linesByOrder[h.ID]
		if len(orderLines) == 0 {
			continue
		}
		inputs := make([]order_desk.LineInput, len(orderLines))
		reservedByItem := make(map[id.ID]types.Quantity)
		placedByItem := make(map[id.ID]types.Quantity)
		for i, l := range orderLines {
			bk := order_desk_repo.BalanceKey{OrderID: h.ID, Code: l.Code, ItemID: l.ItemID}
			ik := order_desk_repo.ItemKey{OrderID: h.ID, ItemID: l.ItemID}
			inputs[i] = order_desk.LineInput{
				Code:      l.Code,
				ItemID:    l.ItemID,
				Ordered:   l.Quantity,
				Cancelled: l.Cancelled,
				Awaited:   snap.Awaited[bk],
			}
			reservedByItem[l.ItemID] = snap.Reserved[ik]
			placedByItem[l.ItemID] = snap.Placed[ik]
		}
		distributed := order_desk.DistributeSupply(inputs, reservedByItem, placedByItem)
		supplyByCode := make(map[int]order_desk.LineSupply, len(distributed))
		for _, d := range distributed {
			supplyByCode[d.Code] = d
		}
		orderReadiness := order_desk.EvaluateOrder(distributed)

		vehicleDisplay := formatVehicleDisplay(showVehicle, showVIN, h.VehicleID, vehicleNames, h.VIN)
		currencyCode := ""
		if u, ok := currencyUnits[h.CurrencyID]; ok {
			currencyCode = u.Code
		}

		for _, l := range orderLines {
			sup := supplyByCode[l.Code]
			ik := order_desk_repo.ItemKey{OrderID: h.ID, ItemID: l.ItemID}
			allocs := allocsByKey[ik]
			if allocs == nil {
				allocs = []supplierAllocationView{}
			}
			hk := order_desk_repo.HistoryKey{OrderID: h.ID, OrderLine: order_line_statuses.OrderLineKey(l.Code)}
			lastEv, hasEv := latestEvents[hk]

			extNum := ""
			expDate := ""
			hasRefusal := false
			hasDelay := false
			for _, a := range allocs {
				if extNum == "" && a.ExternalNumber != "" {
					extNum = a.ExternalNumber
				}
				if expDate == "" && a.ExpectedDate != "" {
					expDate = a.ExpectedDate
				}
				if a.Refused.IsPositive() || a.SupplierStatus == soauto.StatusRefused {
					hasRefusal = true
				}
				if a.SupplierStatus == soauto.StatusDelayed {
					hasDelay = true
				}
			}
			if hasEv {
				if extNum == "" {
					extNum = lastEv.ExternalNumber
				}
				if expDate == "" {
					expDate = lastEv.ExpectedDate
				}
				if lastEv.Status == order_line_statuses.EventRefused {
					hasRefusal = true
				}
				if lastEv.Status == order_line_statuses.EventDelayed {
					hasDelay = true
				}
			}

			var pickBins []pickBinView
			if canReadBins {
				if itemBins := binStocksByWh[orgWh{h.OrganizationID, h.WarehouseID}][l.ItemID]; len(itemBins) > 0 {
					sortedBins := order_desk.SortPickBins(itemBins)
					pickBins = make([]pickBinView, 0, len(sortedBins))
					for _, b := range sortedBins {
						name := b.BinName
						if b.BinID == nil {
							name = "Вне ячеек"
						}
						pickBins = append(pickBins, pickBinView{
							BinID:     b.BinID,
							BinCode:   b.BinCode,
							BinName:   name,
							Zone:      b.Zone,
							ZoneLabel: b.Zone.Label(),
							Location:  formatBinLocation(b.Rack, b.Row, b.Shelf),
							Barcode:   b.Barcode,
							Quantity:  b.Quantity,
						})
					}
				}
			}
			if pickBins == nil {
				pickBins = []pickBinView{}
			}

			row := orderDeskRow{
				CustomerOrderID:      h.ID,
				CustomerOrderNumber:  h.Number,
				CustomerOrderDate:    h.Date,
				CustomerOrderVersion: h.Version,
				OrganizationID:       h.OrganizationID,
				WarehouseID:          h.WarehouseID,
				WarehouseName:        warehouseNames[h.WarehouseID],
				CustomerID:           h.CustomerID,
				CustomerName:         customerNames[h.CustomerID],
				VehicleDisplay:       vehicleDisplay,
				OrderReadiness:       orderReadiness,
				OrderReadinessLabel:  orderReadiness.Label(),
				LineID:               l.LineID,
				LineNo:               l.LineNo,
				LineCode:             l.Code,
				ItemID:               l.ItemID,
				ItemName:             l.ItemName,
				BrandName:            l.BrandName,
				Article:              l.Article,
				OriginLineCode:       l.OriginLineCode,
				FitmentChecked:       l.FitmentChecked,
				Unit:                 l.Unit,
				CurrencyCode:         currencyCode,
				Ordered:              sup.Ordered,
				Shipped:              sup.Shipped,
				Awaited:              sup.Awaited,
				Reserved:             sup.Reserved,
				Placed:               sup.Placed,
				Received:             snap.Received[ik],
				Lacking:              sup.Lacking,
				Readiness:            sup.Readiness,
				ReadinessLabel:       sup.Readiness.Label(),
				ExternalNumber:       extNum,
				ExpectedDate:         expDate,
				Allocations:          allocs,
				PickBins:             pickBins,
			}
			if showRequested {
				row.RequestedArticle = l.RequestedArticle
			}
			if showPrices {
				row.Price = strconv.FormatInt(l.Price.MinorUnitsValue(), 10)
			}
			if hasEv {
				row.LastStatus = lastEv.Status.Label()
				row.LastStatusCode = string(lastEv.Status)
				at := lastEv.Period
				row.LastEventAt = &at
				row.LastReason = lastEv.RefusalReason
			}

			if query != "" && !matchesBoardQuery(row, query) {
				continue
			}

			// Summary counts across all query-matched rows before readiness chip filter.
			board.Summary.Total++
			switch row.Readiness {
			case order_desk.ReadinessNeedsOrder, order_desk.ReadinessPartialSupply:
				board.Summary.NeedsOrder++
			case order_desk.ReadinessInSupply:
				board.Summary.InSupply++
			case order_desk.ReadinessReady, order_desk.ReadinessPartialReady:
				board.Summary.Ready++
			case order_desk.ReadinessShipped:
				board.Summary.Shipped++
			}
			if hasRefusal {
				board.Summary.Refused++
			}

			if !matchesReadinessFilter(row, filterReadiness, hasRefusal, hasDelay) {
				continue
			}
			board.Rows = append(board.Rows, row)
		}
	}
	return processing.Output("Строк в столе заказов: "+strconv.Itoa(len(board.Rows)), board)
}

func (s *orderDeskService) history(ctx context.Context, p orderDeskParams) (processing.Result, error) {
	if p.CustomerOrderID == nil || id.IsNil(*p.CustomerOrderID) {
		return processing.Result{}, apperror.NewValidation("Укажите заказ покупателя").WithDetail("field", "customerOrderId")
	}
	if p.OrderLine <= 0 {
		return processing.Result{}, apperror.NewValidation("Укажите код строки заказа").WithDetail("field", "orderLine")
	}
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return processing.Result{}, apperror.NewForbidden("Нет доступа к истории строки")
	}
	if _, err := reads.ReadOne(ctx, "customer_order", *p.CustomerOrderID); err != nil {
		return processing.Result{}, err
	}
	_, linesByOrder, err := order_desk_repo.OrdersData(ctx, []id.ID{*p.CustomerOrderID})
	if err != nil {
		return processing.Result{}, err
	}
	lineKeys := []string{order_line_statuses.OrderLineKey(p.OrderLine)}
	// Walk origin chain so partial substitutions keep full lineage back to the original request.
	seenCodes := map[int]bool{p.OrderLine: true}
	cur := p.OrderLine
	for {
		var next int
		for _, l := range linesByOrder[*p.CustomerOrderID] {
			if l.Code == cur && l.OriginLineCode > 0 && !seenCodes[l.OriginLineCode] {
				next = l.OriginLineCode
				break
			}
		}
		if next == 0 {
			break
		}
		seenCodes[next] = true
		lineKeys = append(lineKeys, order_line_statuses.OrderLineKey(next))
		cur = next
	}

	records, err := order_desk_repo.History(ctx, *p.CustomerOrderID, lineKeys)
	if err != nil {
		return processing.Result{}, err
	}
	var itemIDs, soIDs, authorIDs []id.ID
	for _, r := range records {
		if !id.IsNil(r.ItemID) {
			itemIDs = append(itemIDs, r.ItemID)
		}
		if !id.IsNil(r.SupplierOrderID) {
			soIDs = append(soIDs, r.SupplierOrderID)
		}
		if !id.IsNil(r.AuthorID) {
			authorIDs = append(authorIDs, r.AuthorID)
		}
	}
	itemNames := safeReadableNames(ctx, reads, "item", uniqueIDs(itemIDs))
	soNumbers := safeReadableDocNumbers(ctx, reads, "supplier_order", uniqueIDs(soIDs))
	users, err := postgres.UserCards(ctx, uniqueIDs(authorIDs))
	if err != nil {
		return processing.Result{}, err
	}

	entries := make([]historyEntryView, 0, len(records))
	for _, r := range records {
		entry := historyEntryView{
			Period:            r.Period,
			OrderLine:         r.OrderLine,
			Status:            r.Status,
			StatusLabel:       r.Status.Label(),
			SupplierLine:      r.SupplierLine,
			ExternalNumber:    r.ExternalNumber,
			ExpectedDate:      r.ExpectedDate,
			OriginalArticle:   r.OriginalArticle,
			SubstituteArticle: r.SubstituteArticle,
			RefusalReason:     r.RefusalReason,
		}
		if !id.IsNil(r.SupplierOrderID) {
			so := r.SupplierOrderID
			entry.SupplierOrderID = &so
			entry.SupplierOrderNum = soNumbers[so]
		}
		if !id.IsNil(r.ItemID) {
			it := r.ItemID
			entry.ItemID = &it
			entry.ItemName = itemNames[it]
		}
		if card, ok := users[r.AuthorID]; ok {
			entry.Author = card.DisplayName
		}
		entries = append(entries, entry)
	}
	return processing.Output("Записей в истории: "+strconv.Itoa(len(entries)), struct {
		Entries []historyEntryView `json:"entries"`
	}{Entries: entries})
}

func matchesBoardQuery(r orderDeskRow, q string) bool {
	fields := []string{
		r.CustomerOrderNumber, r.CustomerName, r.VehicleDisplay,
		r.ItemName, r.BrandName, r.Article, r.RequestedArticle,
		r.ExternalNumber, r.LastReason,
	}
	for _, a := range r.Allocations {
		fields = append(fields, a.SupplierOrderNumber, a.SupplierName, a.ExternalNumber, a.SubstituteArticle, a.RefusalReason)
	}
	for _, f := range fields {
		if strings.Contains(strings.ToLower(f), q) {
			return true
		}
	}
	return false
}

func matchesReadinessFilter(r orderDeskRow, filter string, hasRefusal, hasDelay bool) bool {
	switch filter {
	case "", "all":
		return true
	case "needs_order":
		return r.Readiness == order_desk.ReadinessNeedsOrder || r.Readiness == order_desk.ReadinessPartialSupply
	case "in_supply":
		return r.Readiness == order_desk.ReadinessInSupply
	case "ready":
		return r.Readiness == order_desk.ReadinessReady || r.Readiness == order_desk.ReadinessPartialReady
	case "shipped":
		return r.Readiness == order_desk.ReadinessShipped
	case "refused":
		return hasRefusal
	case "delayed":
		return hasDelay
	default:
		return string(r.Readiness) == filter
	}
}

func canReadOrderDeskRegisters(ctx context.Context, reads *readaccess.Service) bool {
	for key, fields := range map[string][]string{
		"customer_orders": {"organization_id", "customer_order_id", "order_line", "item_id", "quantity"},
		"stock":           {"organization_id", "warehouse_id", "customer_order_id", "item_id", "quantity"},
		"supplier_orders": {"organization_id", "supplier_order_id", "customer_order_id", "item_id", "quantity"},
	} {
		if reads.RequireFields(ctx, key, fields...) != nil {
			return false
		}
		if len(security.GetApplicableRules(ctx, key, "read")) > 0 {
			return false
		}
	}
	return true
}

func canReadBinRegisters(ctx context.Context, reads *readaccess.Service) bool {
	if reads.RequireFields(ctx, "bin_stock", "organization_id", "warehouse_id", "item_id", "bin_id", "quantity") != nil {
		return false
	}
	if len(security.GetApplicableRules(ctx, "bin_stock", "read")) > 0 {
		return false
	}
	return reads.RequireFields(ctx, "storage_bin", "code", "name", "zone") == nil
}

func readableIDs(ctx context.Context, reads *readaccess.Service, entityKey string, ids []id.ID) ([]id.ID, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := reads.ReadIDs(ctx, entityKey, ids)
	if apperror.IsForbidden(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := make([]id.ID, len(rows))
	for i, row := range rows {
		out[i] = row.ID
	}
	return out, nil
}

func safeReadableNames(ctx context.Context, reads *readaccess.Service, entityKey string, ids []id.ID) map[id.ID]string {
	out := make(map[id.ID]string, len(ids))
	if len(ids) == 0 {
		return out
	}
	rows, err := reads.ReadIDsWithDeletionMarked(ctx, entityKey, ids)
	if err != nil {
		return out
	}
	for _, row := range rows {
		if name, ok := row.Fields["name"].(string); ok {
			out[row.ID] = name
		}
	}
	return out
}

func safeReadableDocNumbers(ctx context.Context, reads *readaccess.Service, entityKey string, ids []id.ID) map[id.ID]string {
	out := make(map[id.ID]string, len(ids))
	if len(ids) == 0 {
		return out
	}
	rows, err := reads.ReadIDsWithDeletionMarked(ctx, entityKey, ids)
	if err != nil {
		return out
	}
	for _, row := range rows {
		if num, ok := row.Fields["number"].(string); ok {
			out[row.ID] = num
		}
	}
	return out
}

func uniqueIDs(in []id.ID) []id.ID {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[id.ID]bool, len(in))
	out := make([]id.ID, 0, len(in))
	for _, v := range in {
		if id.IsNil(v) || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func formatBinLocation(rack, row, shelf string) string {
	var parts []string
	if rack != "" {
		parts = append(parts, "ст. "+rack)
	}
	if row != "" {
		parts = append(parts, "р. "+row)
	}
	if shelf != "" {
		parts = append(parts, "п. "+shelf)
	}
	return strings.Join(parts, ", ")
}

func formatVehicleDisplay(showVehicle, showVIN bool, vehicleID *id.ID, vehicleNames map[id.ID]string, vin string) string {
	var parts []string
	if showVehicle && vehicleID != nil {
		if name := strings.TrimSpace(vehicleNames[*vehicleID]); name != "" {
			parts = append(parts, name)
		}
	}
	if showVIN && strings.TrimSpace(vin) != "" {
		parts = append(parts, vin)
	}
	return strings.Join(parts, " · ")
}

func currentAuthorID(ctx context.Context) id.ID {
	raw := strings.TrimSpace(ctxUserID(ctx))
	if parsed, err := id.Parse(raw); err == nil {
		return parsed
	}
	return id.Nil()
}

var _ = slices.Contains[[]id.ID, id.ID]
