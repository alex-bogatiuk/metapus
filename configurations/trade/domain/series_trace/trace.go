// Package series_trace provides batch/lot traceability (from origin receipt or
// surplus through every warehouse, bin, customer order reserve, work order and
// return) and available stock/batch picking for document forms and POS.
package series_trace

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item_characteristic"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item_series"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/storage_bin"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/warehouse"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/domain"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// DocumentRef is a link to a document resolved under the caller's read access.
type DocumentRef struct {
	Type string `json:"type"`
	ID   id.ID  `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
}

// SeriesCard describes the traced series/batch and its origin document.
type SeriesCard struct {
	ID                 id.ID        `json:"id"`
	Code               string       `json:"code"`
	Name               string       `json:"name"`
	BatchNumber        string       `json:"batchNumber,omitempty"`
	ItemID             id.ID        `json:"itemId"`
	ItemName           string       `json:"itemName"`
	CharacteristicID   *id.ID       `json:"characteristicId,omitempty"`
	CharacteristicName string       `json:"characteristicName,omitempty"`
	ProductionDate     *types.Date  `json:"productionDate,omitempty"`
	ExpiryDate         *types.Date  `json:"expiryDate,omitempty"`
	SerialNumber       bool         `json:"serialNumber"`
	OriginDocument     *DocumentRef `json:"originDocument,omitempty"`
}

// WarehouseBalance is a current stock balance (free or reserved under an order).
type WarehouseBalance struct {
	OrganizationID    id.ID          `json:"organizationId"`
	OrganizationName  string         `json:"organizationName,omitempty"`
	WarehouseID       id.ID          `json:"warehouseId"`
	WarehouseName     string         `json:"warehouseName"`
	CustomerOrderID   *id.ID         `json:"customerOrderId,omitempty"`
	CustomerOrderName string         `json:"customerOrderName,omitempty"`
	CustomerOrderURL  string         `json:"customerOrderUrl,omitempty"`
	Quantity          types.Quantity `json:"quantity"`
}

// BinBalance is a current balance in a storage bin (or outside bins when BinID is nil).
type BinBalance struct {
	OrganizationID id.ID          `json:"organizationId"`
	WarehouseID    id.ID          `json:"warehouseId"`
	WarehouseName  string         `json:"warehouseName"`
	BinID          *id.ID         `json:"binId,omitempty"`
	BinName        string         `json:"binName"`
	Quantity       types.Quantity `json:"quantity"`
}

// WorkshopBalance is a current balance held in workshop WIP for a work order line.
type WorkshopBalance struct {
	OrganizationID id.ID          `json:"organizationId"`
	WorkOrderID    id.ID          `json:"workOrderId"`
	WorkOrderName  string         `json:"workOrderName"`
	WorkOrderURL   string         `json:"workOrderUrl,omitempty"`
	LineCode       string         `json:"lineCode"`
	WarehouseID    id.ID          `json:"warehouseId"`
	WarehouseName  string         `json:"warehouseName"`
	Quantity       types.Quantity `json:"quantity"`
}

// HistoryEntry is one chronological movement of a traced series/batch.
type HistoryEntry struct {
	Period           time.Time         `json:"period"`
	Register         string            `json:"register"`
	RegisterLabel    string            `json:"registerLabel"`
	RecordType       entity.RecordType `json:"recordType"`
	Document         DocumentRef       `json:"document"`
	OrganizationID   id.ID             `json:"organizationId"`
	OrganizationName string            `json:"organizationName,omitempty"`
	WarehouseID      id.ID             `json:"warehouseId"`
	WarehouseName    string            `json:"warehouseName"`
	OrderRef         *DocumentRef      `json:"orderRef,omitempty"`
	LineCode         string            `json:"lineCode,omitempty"`
	Delta            types.Quantity    `json:"delta"`
	StockBalance     types.Quantity    `json:"stockBalance"`
	WorkshopBalance  types.Quantity    `json:"workshopBalance"`
}

// TraceResult is the complete history and current location of one series/batch.
type TraceResult struct {
	Series        SeriesCard         `json:"series"`
	TotalStock    types.Quantity     `json:"totalStock"`
	TotalWorkshop types.Quantity     `json:"totalWorkshop"`
	Warehouses    []WarehouseBalance `json:"warehouses"`
	Bins          []BinBalance       `json:"bins"`
	Workshop      []WorkshopBalance  `json:"workshop"`
	History       []HistoryEntry     `json:"history"`
}

// DocumentBatch summarizes one series/batch moved by a specific document.
type DocumentBatch struct {
	SeriesID           id.ID          `json:"seriesId"`
	Code               string         `json:"code"`
	Name               string         `json:"name"`
	BatchNumber        string         `json:"batchNumber,omitempty"`
	ItemID             id.ID          `json:"itemId"`
	ItemName           string         `json:"itemName"`
	CharacteristicID   *id.ID         `json:"characteristicId,omitempty"`
	CharacteristicName string         `json:"characteristicName,omitempty"`
	ProductionDate     *types.Date    `json:"productionDate,omitempty"`
	ExpiryDate         *types.Date    `json:"expiryDate,omitempty"`
	SerialNumber       bool           `json:"serialNumber"`
	OriginDocument     *DocumentRef   `json:"originDocument,omitempty"`
	MovedQty           types.Quantity `json:"movedQty"`
	RemainingStock     types.Quantity `json:"remainingStock"`
	RemainingWorkshop  types.Quantity `json:"remainingWorkshop"`
}

// DocumentBatchesResult lists every batch touched by a document.
type DocumentBatchesResult struct {
	Document DocumentRef     `json:"document"`
	Batches  []DocumentBatch `json:"batches"`
}

// AvailableRequest queries available stock by item, warehouse and optional filters.
type AvailableRequest struct {
	OrganizationID   id.ID
	WarehouseID      id.ID
	ItemID           id.ID
	CharacteristicID *id.ID
	CustomerOrderID  *id.ID
	BinID            *id.ID
}

// AvailableRow is one selectable stock slice (characteristic + series + bin)
// showing free and order-reserved quantities.
type AvailableRow struct {
	CharacteristicID   *id.ID         `json:"characteristicId,omitempty"`
	CharacteristicName string         `json:"characteristicName,omitempty"`
	SeriesID           *id.ID         `json:"seriesId,omitempty"`
	SeriesName         string         `json:"seriesName,omitempty"`
	BatchNumber        string         `json:"batchNumber,omitempty"`
	ProductionDate     *types.Date    `json:"productionDate,omitempty"`
	ExpiryDate         *types.Date    `json:"expiryDate,omitempty"`
	SerialNumber       bool           `json:"serialNumber,omitempty"`
	BinID              *id.ID         `json:"binId,omitempty"`
	BinName            string         `json:"binName,omitempty"`
	FreeQty            types.Quantity `json:"freeQty"`
	ReservedQty        types.Quantity `json:"reservedQty"`
	TotalAvailable     types.Quantity `json:"totalAvailable"`
}

// AvailableResult is the picker answer for a warehouse and item.
type AvailableResult struct {
	OrganizationID     id.ID          `json:"organizationId"`
	WarehouseID        id.ID          `json:"warehouseId"`
	ItemID             id.ID          `json:"itemId"`
	ItemName           string         `json:"itemName"`
	UseCharacteristics bool           `json:"useCharacteristics"`
	UseSeries          bool           `json:"useSeries"`
	SerialNumbers      bool           `json:"serialNumbers"`
	UseBins            bool           `json:"useBins"`
	TotalFree          types.Quantity `json:"totalFree"`
	TotalReserved      types.Quantity `json:"totalReserved"`
	Rows               []AvailableRow `json:"rows"`
}

// OrgScope restricts queries to the caller's allowed organizations.
type OrgScope struct {
	Unrestricted bool
	OrgIDs       []id.ID
}

// RawSeries is the stored metadata of a series/batch read from Postgres.
type RawSeries struct {
	ID               id.ID
	Code             string
	Name             string
	BatchNumber      string
	ItemID           id.ID
	CharacteristicID *id.ID
	ProductionDate   *types.Date
	ExpiryDate       *types.Date
	SerialNumber     bool
	OriginType       *string
	OriginID         *id.ID
}

// RawStockBalance is one balance row from reg_stock_balances.
type RawStockBalance struct {
	OrganizationID   id.ID
	WarehouseID      id.ID
	CharacteristicID id.ID
	SeriesID         id.ID
	CustomerOrderID  id.ID
	Quantity         types.Quantity
}

// RawBinBalance is one balance row from reg_bin_stock_balances.
type RawBinBalance struct {
	OrganizationID   id.ID
	WarehouseID      id.ID
	CharacteristicID id.ID
	SeriesID         id.ID
	BinID            id.ID
	Quantity         types.Quantity
}

// RawWorkshopBalance is one balance row from reg_work_in_progress_balances.
type RawWorkshopBalance struct {
	OrganizationID id.ID
	WorkOrderID    id.ID
	LineCode       string
	WarehouseID    id.ID
	Quantity       types.Quantity
}

// RawMovement is one chronological movement from stock or work_in_progress.
type RawMovement struct {
	Period          time.Time
	LineID          id.ID
	Register        string // "stock" or "work_in_progress"
	RecordType      entity.RecordType
	RecorderType    string
	RecorderID      id.ID
	OrganizationID  id.ID
	WarehouseID     id.ID
	CustomerOrderID id.ID
	WorkOrderID     id.ID
	LineCode        string
	Quantity        types.Quantity
}

// RawDocumentBatch summarizes movements of one series by a single recorder.
type RawDocumentBatch struct {
	Series            RawSeries
	MovedQty          types.Quantity
	RemainingStock    types.Quantity
	RemainingWorkshop types.Quantity
}

// RawItemFlags holds tracking flags of an item.
type RawItemFlags struct {
	UseCharacteristics bool
	UseSeries          bool
	SerialNumbers      bool
}

// Reader loads batch traceability and stock availability data from Postgres.
type Reader interface {
	SeriesMeta(ctx context.Context, seriesID id.ID) (*RawSeries, error)
	SeriesStockBalances(ctx context.Context, seriesID id.ID, scope OrgScope) ([]RawStockBalance, error)
	SeriesBinBalances(ctx context.Context, seriesID id.ID, scope OrgScope) ([]RawBinBalance, error)
	SeriesWorkshopBalances(ctx context.Context, seriesID id.ID, scope OrgScope) ([]RawWorkshopBalance, error)
	SeriesMovements(ctx context.Context, seriesID id.ID, scope OrgScope, includeWorkshop bool) ([]RawMovement, error)
	DocumentBatches(ctx context.Context, docID id.ID, scope OrgScope, includeWorkshop bool) ([]RawDocumentBatch, error)
	ItemFlags(ctx context.Context, itemID id.ID) (RawItemFlags, error)
	AvailableStock(ctx context.Context, orgID, warehouseID, itemID id.ID, customerOrderID *id.ID) ([]RawStockBalance, error)
	AvailableBinStock(ctx context.Context, orgID, warehouseID, itemID id.ID) ([]RawBinBalance, error)
	SeriesMetaBatch(ctx context.Context, ids []id.ID) (map[id.ID]RawSeries, error)
}

// Access enforces RBAC, RLS, FLS and functional options on trace & availability queries.
type Access interface {
	StockScope(ctx context.Context) (OrgScope, error)
	CanAccessOrganization(ctx context.Context, orgID id.ID) bool
	FieldAllowed(ctx context.Context, register, column string) bool
	BinsReadable(ctx context.Context) bool
	WorkshopReadable(ctx context.Context) bool
	MayReadSeries(ctx context.Context, seriesID id.ID) (bool, error)
	MayReadItem(ctx context.Context, itemID id.ID) (bool, error)
	Names(ctx context.Context, catalog string, ids []id.ID) (map[id.ID]string, error)
	Present(ctx context.Context, refs []entity.TypedRef) (map[entity.TypedRef]domain.RefResolveResult, error)
}

// Service implements batch traceability and stock/batch availability lookup.
type Service struct {
	Reader        Reader
	Access        Access
	CharEnabled   analytics.Enabled
	SeriesEnabled analytics.Enabled
	BinsEnabled   analytics.Enabled
}

// Trace builds the full origin, current location balances, and chronological
// movement timeline for one series/batch.
func (s Service) Trace(ctx context.Context, seriesID id.ID) (*TraceResult, error) {
	if err := s.requireSeriesEnabled(ctx); err != nil {
		return nil, err
	}
	if id.IsNil(seriesID) {
		return nil, apperror.NewValidation("Выберите серию (партию)").WithDetail("field", "seriesId")
	}
	mayRead, err := s.Access.MayReadSeries(ctx, seriesID)
	if err != nil {
		return nil, err
	}
	if !mayRead {
		return nil, apperror.NewForbidden("Нет прав на просмотр выбранной серии (партии)")
	}
	scope, err := s.Access.StockScope(ctx)
	if err != nil {
		return nil, err
	}
	meta, err := s.Reader.SeriesMeta(ctx, seriesID)
	if err != nil {
		return nil, err
	}
	if meta == nil {
		return nil, apperror.NewNotFound("Серия номенклатуры", seriesID.String())
	}

	charOn, err := s.CharEnabled(ctx)
	if err != nil {
		return nil, err
	}
	showChar := charOn && s.Access.FieldAllowed(ctx, "stock", "characteristic_id")
	binsOn := s.Access.BinsReadable(ctx)
	workshopOn := s.Access.WorkshopReadable(ctx)

	stockRows, err := s.Reader.SeriesStockBalances(ctx, seriesID, scope)
	if err != nil {
		return nil, err
	}
	var binRows []RawBinBalance
	if binsOn {
		if binRows, err = s.Reader.SeriesBinBalances(ctx, seriesID, scope); err != nil {
			return nil, err
		}
	}
	var wipRows []RawWorkshopBalance
	if workshopOn {
		if wipRows, err = s.Reader.SeriesWorkshopBalances(ctx, seriesID, scope); err != nil {
			return nil, err
		}
	}
	movements, err := s.Reader.SeriesMovements(ctx, seriesID, scope, workshopOn)
	if err != nil {
		return nil, err
	}

	// Collect all IDs to resolve names/presentations in bulk under caller access.
	orgIDs := make([]id.ID, 0, len(stockRows)+len(movements))
	whIDs := make([]id.ID, 0, len(stockRows)+len(binRows)+len(wipRows)+len(movements))
	binIDs := make([]id.ID, 0, len(binRows))
	refs := make([]entity.TypedRef, 0, len(movements)+len(stockRows)+len(wipRows)+1)

	if meta.OriginType != nil && meta.OriginID != nil && !id.IsNil(*meta.OriginID) {
		refs = append(refs, entity.NewTypedRef(*meta.OriginType, *meta.OriginID))
	}
	for _, r := range stockRows {
		orgIDs = append(orgIDs, r.OrganizationID)
		whIDs = append(whIDs, r.WarehouseID)
		if !id.IsNil(r.CustomerOrderID) {
			refs = append(refs, entity.NewTypedRef(customer_order.Definition.Key, r.CustomerOrderID))
		}
	}
	for _, r := range binRows {
		whIDs = append(whIDs, r.WarehouseID)
		if !id.IsNil(r.BinID) {
			binIDs = append(binIDs, r.BinID)
		}
	}
	for _, r := range wipRows {
		orgIDs = append(orgIDs, r.OrganizationID)
		whIDs = append(whIDs, r.WarehouseID)
		refs = append(refs, entity.NewTypedRef(work_order.Definition.Key, r.WorkOrderID))
	}
	for _, m := range movements {
		orgIDs = append(orgIDs, m.OrganizationID)
		whIDs = append(whIDs, m.WarehouseID)
		if m.RecorderType != "" && !id.IsNil(m.RecorderID) {
			refs = append(refs, entity.NewTypedRef(m.RecorderType, m.RecorderID))
		}
		if !id.IsNil(m.CustomerOrderID) {
			refs = append(refs, entity.NewTypedRef(customer_order.Definition.Key, m.CustomerOrderID))
		}
		if !id.IsNil(m.WorkOrderID) {
			refs = append(refs, entity.NewTypedRef(work_order.Definition.Key, m.WorkOrderID))
		}
	}

	itemNames, err := s.Access.Names(ctx, item.Definition.Key, []id.ID{meta.ItemID})
	if err != nil {
		return nil, err
	}
	var charNames map[id.ID]string
	if showChar && meta.CharacteristicID != nil {
		if charNames, err = s.Access.Names(ctx, item_characteristic.Definition.Key, []id.ID{*meta.CharacteristicID}); err != nil {
			return nil, err
		}
	}
	orgNames, err := s.Access.Names(ctx, "organization", unique(orgIDs))
	if err != nil {
		return nil, err
	}
	whNames, err := s.Access.Names(ctx, warehouse.Definition.Key, unique(whIDs))
	if err != nil {
		return nil, err
	}
	var binNames map[id.ID]string
	if len(binIDs) > 0 {
		if binNames, err = s.Access.Names(ctx, storage_bin.Definition.Key, unique(binIDs)); err != nil {
			return nil, err
		}
	}
	presented, err := s.Access.Present(ctx, uniqueRefs(refs))
	if err != nil {
		return nil, err
	}

	card := SeriesCard{
		ID:             meta.ID,
		Code:           meta.Code,
		Name:           meta.Name,
		BatchNumber:    meta.BatchNumber,
		ItemID:         meta.ItemID,
		ItemName:       itemNames[meta.ItemID],
		ProductionDate: meta.ProductionDate,
		ExpiryDate:     meta.ExpiryDate,
		SerialNumber:   meta.SerialNumber,
	}
	if showChar && meta.CharacteristicID != nil {
		card.CharacteristicID = analytics.CopyPtr(meta.CharacteristicID)
		card.CharacteristicName = charNames[*meta.CharacteristicID]
	}
	if meta.OriginType != nil && meta.OriginID != nil && !id.IsNil(*meta.OriginID) {
		ref := entity.NewTypedRef(*meta.OriginType, *meta.OriginID)
		res := presented[ref]
		card.OriginDocument = &DocumentRef{
			Type: *meta.OriginType,
			ID:   *meta.OriginID,
			Name: res.Presentation,
			URL:  res.URL(),
		}
	}

	out := &TraceResult{
		Series:     card,
		Warehouses: make([]WarehouseBalance, 0, len(stockRows)),
		Bins:       make([]BinBalance, 0, len(binRows)),
		Workshop:   make([]WorkshopBalance, 0, len(wipRows)),
		History:    make([]HistoryEntry, 0, len(movements)),
	}
	for _, r := range stockRows {
		out.TotalStock += r.Quantity
		wb := WarehouseBalance{
			OrganizationID:   r.OrganizationID,
			OrganizationName: orgNames[r.OrganizationID],
			WarehouseID:      r.WarehouseID,
			WarehouseName:    whNames[r.WarehouseID],
			Quantity:         r.Quantity,
		}
		if !id.IsNil(r.CustomerOrderID) {
			ref := entity.NewTypedRef(customer_order.Definition.Key, r.CustomerOrderID)
			res := presented[ref]
			wb.CustomerOrderID = analytics.PtrOf(r.CustomerOrderID)
			wb.CustomerOrderName = res.Presentation
			wb.CustomerOrderURL = res.URL()
		}
		out.Warehouses = append(out.Warehouses, wb)
	}
	for _, r := range binRows {
		bb := BinBalance{
			OrganizationID: r.OrganizationID,
			WarehouseID:    r.WarehouseID,
			WarehouseName:  whNames[r.WarehouseID],
			BinID:          analytics.PtrOf(r.BinID),
			BinName:        "Без ячейки",
			Quantity:       r.Quantity,
		}
		if !id.IsNil(r.BinID) {
			if name := binNames[r.BinID]; name != "" {
				bb.BinName = name
			} else {
				bb.BinName = ""
			}
		}
		out.Bins = append(out.Bins, bb)
	}
	for _, r := range wipRows {
		out.TotalWorkshop += r.Quantity
		ref := entity.NewTypedRef(work_order.Definition.Key, r.WorkOrderID)
		res := presented[ref]
		out.Workshop = append(out.Workshop, WorkshopBalance{
			OrganizationID: r.OrganizationID,
			WorkOrderID:    r.WorkOrderID,
			WorkOrderName:  res.Presentation,
			WorkOrderURL:   res.URL(),
			LineCode:       r.LineCode,
			WarehouseID:    r.WarehouseID,
			WarehouseName:  whNames[r.WarehouseID],
			Quantity:       r.Quantity,
		})
	}

	var runStock, runWorkshop types.Quantity
	for _, m := range movements {
		delta := m.Quantity
		if m.RecordType == entity.RecordTypeExpense {
			delta = delta.Neg()
		}
		regLabel := "Склад"
		if m.Register == "work_in_progress" {
			regLabel = "Цех"
			runWorkshop += delta
		} else {
			runStock += delta
		}
		docRef := DocumentRef{Type: m.RecorderType, ID: m.RecorderID}
		if m.RecorderType != "" && !id.IsNil(m.RecorderID) {
			res := presented[entity.NewTypedRef(m.RecorderType, m.RecorderID)]
			docRef.Name = res.Presentation
			docRef.URL = res.URL()
		}
		var orderRef *DocumentRef
		if !id.IsNil(m.WorkOrderID) {
			ref := entity.NewTypedRef(work_order.Definition.Key, m.WorkOrderID)
			res := presented[ref]
			orderRef = &DocumentRef{Type: work_order.Definition.Key, ID: m.WorkOrderID, Name: res.Presentation, URL: res.URL()}
		} else if !id.IsNil(m.CustomerOrderID) {
			ref := entity.NewTypedRef(customer_order.Definition.Key, m.CustomerOrderID)
			res := presented[ref]
			orderRef = &DocumentRef{Type: customer_order.Definition.Key, ID: m.CustomerOrderID, Name: res.Presentation, URL: res.URL()}
		}
		out.History = append(out.History, HistoryEntry{
			Period:           m.Period,
			Register:         m.Register,
			RegisterLabel:    regLabel,
			RecordType:       m.RecordType,
			Document:         docRef,
			OrganizationID:   m.OrganizationID,
			OrganizationName: orgNames[m.OrganizationID],
			WarehouseID:      m.WarehouseID,
			WarehouseName:    whNames[m.WarehouseID],
			OrderRef:         orderRef,
			LineCode:         m.LineCode,
			Delta:            delta,
			StockBalance:     runStock,
			WorkshopBalance:  runWorkshop,
		})
	}
	return out, nil
}

// DocumentBatches returns all series/batches moved by a specific document,
// allowing navigation from any document to each batch's origin and trace.
func (s Service) DocumentBatches(ctx context.Context, docType string, docID id.ID) (*DocumentBatchesResult, error) {
	if err := s.requireSeriesEnabled(ctx); err != nil {
		return nil, err
	}
	if id.IsNil(docID) {
		return nil, apperror.NewValidation("Укажите документ").WithDetail("field", "documentId")
	}
	scope, err := s.Access.StockScope(ctx)
	if err != nil {
		return nil, err
	}
	charOn, err := s.CharEnabled(ctx)
	if err != nil {
		return nil, err
	}
	showChar := charOn && s.Access.FieldAllowed(ctx, "stock", "characteristic_id")
	workshopOn := s.Access.WorkshopReadable(ctx)

	raw, err := s.Reader.DocumentBatches(ctx, docID, scope, workshopOn)
	if err != nil {
		return nil, err
	}

	itemIDs := make([]id.ID, 0, len(raw))
	charIDs := make([]id.ID, 0, len(raw))
	refs := make([]entity.TypedRef, 0, len(raw)+1)
	if docType != "" {
		refs = append(refs, entity.NewTypedRef(docType, docID))
	}
	for _, b := range raw {
		itemIDs = append(itemIDs, b.Series.ItemID)
		if showChar && b.Series.CharacteristicID != nil {
			charIDs = append(charIDs, *b.Series.CharacteristicID)
		}
		if b.Series.OriginType != nil && b.Series.OriginID != nil && !id.IsNil(*b.Series.OriginID) {
			refs = append(refs, entity.NewTypedRef(*b.Series.OriginType, *b.Series.OriginID))
		}
	}
	itemNames, err := s.Access.Names(ctx, item.Definition.Key, unique(itemIDs))
	if err != nil {
		return nil, err
	}
	var charNames map[id.ID]string
	if len(charIDs) > 0 {
		if charNames, err = s.Access.Names(ctx, item_characteristic.Definition.Key, unique(charIDs)); err != nil {
			return nil, err
		}
	}
	presented, err := s.Access.Present(ctx, uniqueRefs(refs))
	if err != nil {
		return nil, err
	}

	docRef := DocumentRef{Type: docType, ID: docID}
	if docType != "" {
		res := presented[entity.NewTypedRef(docType, docID)]
		docRef.Name = res.Presentation
		docRef.URL = res.URL()
	}

	out := &DocumentBatchesResult{
		Document: docRef,
		Batches:  make([]DocumentBatch, 0, len(raw)),
	}
	for _, b := range raw {
		may, err := s.Access.MayReadSeries(ctx, b.Series.ID)
		if err != nil {
			return nil, err
		}
		if !may {
			continue
		}
		entry := DocumentBatch{
			SeriesID:          b.Series.ID,
			Code:              b.Series.Code,
			Name:              b.Series.Name,
			BatchNumber:       b.Series.BatchNumber,
			ItemID:            b.Series.ItemID,
			ItemName:          itemNames[b.Series.ItemID],
			ProductionDate:    b.Series.ProductionDate,
			ExpiryDate:        b.Series.ExpiryDate,
			SerialNumber:      b.Series.SerialNumber,
			MovedQty:          b.MovedQty,
			RemainingStock:    b.RemainingStock,
			RemainingWorkshop: b.RemainingWorkshop,
		}
		if showChar && b.Series.CharacteristicID != nil {
			entry.CharacteristicID = analytics.CopyPtr(b.Series.CharacteristicID)
			entry.CharacteristicName = charNames[*b.Series.CharacteristicID]
		}
		if b.Series.OriginType != nil && b.Series.OriginID != nil && !id.IsNil(*b.Series.OriginID) {
			ref := entity.NewTypedRef(*b.Series.OriginType, *b.Series.OriginID)
			res := presented[ref]
			entry.OriginDocument = &DocumentRef{
				Type: *b.Series.OriginType,
				ID:   *b.Series.OriginID,
				Name: res.Presentation,
				URL:  res.URL(),
			}
		}
		out.Batches = append(out.Batches, entry)
	}
	return out, nil
}

// Available returns selectable free and order-reserved balances for one
// organization, warehouse and item, grouped according to enabled options and FLS.
func (s Service) Available(ctx context.Context, req AvailableRequest) (*AvailableResult, error) {
	if id.IsNil(req.OrganizationID) {
		return nil, apperror.NewValidation("Выберите организацию").WithDetail("field", "organizationId")
	}
	if id.IsNil(req.WarehouseID) {
		return nil, apperror.NewValidation("Выберите склад").WithDetail("field", "warehouseId")
	}
	if id.IsNil(req.ItemID) {
		return nil, apperror.NewValidation("Выберите номенклатуру").WithDetail("field", "itemId")
	}
	if _, err := s.Access.StockScope(ctx); err != nil {
		return nil, err
	}
	if !s.Access.CanAccessOrganization(ctx, req.OrganizationID) {
		return nil, apperror.NewForbidden("Нет прав на просмотр остатков выбранной организации")
	}
	mayItem, err := s.Access.MayReadItem(ctx, req.ItemID)
	if err != nil {
		return nil, err
	}
	if !mayItem {
		return nil, apperror.NewForbidden("Нет прав на просмотр выбранной номенклатуры")
	}

	charOn, err := s.CharEnabled(ctx)
	if err != nil {
		return nil, err
	}
	seriesOn, err := s.SeriesEnabled(ctx)
	if err != nil {
		return nil, err
	}
	binsOn, err := s.BinsEnabled(ctx)
	if err != nil {
		return nil, err
	}
	showChar := charOn && s.Access.FieldAllowed(ctx, "stock", "characteristic_id")
	showSeries := seriesOn && s.Access.FieldAllowed(ctx, "stock", "series_id")
	showBins := binsOn && s.Access.BinsReadable(ctx)

	flags, err := s.Reader.ItemFlags(ctx, req.ItemID)
	if err != nil {
		return nil, err
	}
	stockRows, err := s.Reader.AvailableStock(ctx, req.OrganizationID, req.WarehouseID, req.ItemID, req.CustomerOrderID)
	if err != nil {
		return nil, err
	}

	type sliceKey struct {
		char   id.ID
		series id.ID
		bin    id.ID
	}
	type agg struct {
		free     types.Quantity
		reserved types.Quantity
	}
	buckets := map[sliceKey]*agg{}
	var filterChar id.ID
	if showChar && req.CharacteristicID != nil {
		filterChar = *req.CharacteristicID
	}

	if showBins && req.BinID != nil && !id.IsNil(*req.BinID) {
		// When a specific bin filter is given, intersect with bin_stock balances.
		binRows, err := s.Reader.AvailableBinStock(ctx, req.OrganizationID, req.WarehouseID, req.ItemID)
		if err != nil {
			return nil, err
		}
		binCap := map[[2]id.ID]types.Quantity{}
		for _, b := range binRows {
			if b.BinID != *req.BinID {
				continue
			}
			ch, sr := id.Nil(), id.Nil()
			if showChar {
				ch = b.CharacteristicID
			}
			if showSeries {
				sr = b.SeriesID
			}
			if !id.IsNil(filterChar) && ch != filterChar {
				continue
			}
			binCap[[2]id.ID{ch, sr}] += b.Quantity
		}
		for _, r := range stockRows {
			ch, sr := id.Nil(), id.Nil()
			if showChar {
				ch = r.CharacteristicID
			}
			if showSeries {
				sr = r.SeriesID
			}
			if !id.IsNil(filterChar) && ch != filterChar {
				continue
			}
			if binCap[[2]id.ID{ch, sr}] <= 0 {
				continue
			}
			k := sliceKey{char: ch, series: sr, bin: *req.BinID}
			a := buckets[k]
			if a == nil {
				a = &agg{}
				buckets[k] = a
			}
			if id.IsNil(r.CustomerOrderID) {
				a.free += r.Quantity
			} else {
				a.reserved += r.Quantity
			}
		}
		for k, a := range buckets {
			capQty := binCap[[2]id.ID{k.char, k.series}]
			if a.reserved > capQty {
				a.reserved = capQty
			}
			if a.free > capQty-a.reserved {
				a.free = max(0, capQty-a.reserved)
			}
		}
	} else {
		for _, r := range stockRows {
			ch, sr := id.Nil(), id.Nil()
			if showChar {
				ch = r.CharacteristicID
			}
			if showSeries {
				sr = r.SeriesID
			}
			if !id.IsNil(filterChar) && ch != filterChar {
				continue
			}
			k := sliceKey{char: ch, series: sr}
			a := buckets[k]
			if a == nil {
				a = &agg{}
				buckets[k] = a
			}
			if id.IsNil(r.CustomerOrderID) {
				a.free += r.Quantity
			} else {
				a.reserved += r.Quantity
			}
		}
	}

	charIDs := make([]id.ID, 0, len(buckets))
	seriesIDs := make([]id.ID, 0, len(buckets))
	binIDs := make([]id.ID, 0, len(buckets))
	for k := range buckets {
		if !id.IsNil(k.char) {
			charIDs = append(charIDs, k.char)
		}
		if !id.IsNil(k.series) {
			seriesIDs = append(seriesIDs, k.series)
		}
		if !id.IsNil(k.bin) {
			binIDs = append(binIDs, k.bin)
		}
	}

	itemNames, err := s.Access.Names(ctx, item.Definition.Key, []id.ID{req.ItemID})
	if err != nil {
		return nil, err
	}
	var charNames map[id.ID]string
	if len(charIDs) > 0 {
		if charNames, err = s.Access.Names(ctx, item_characteristic.Definition.Key, unique(charIDs)); err != nil {
			return nil, err
		}
	}
	var seriesMeta map[id.ID]RawSeries
	if len(seriesIDs) > 0 {
		if seriesMeta, err = s.Reader.SeriesMetaBatch(ctx, unique(seriesIDs)); err != nil {
			return nil, err
		}
	}
	var binNames map[id.ID]string
	if len(binIDs) > 0 {
		if binNames, err = s.Access.Names(ctx, storage_bin.Definition.Key, unique(binIDs)); err != nil {
			return nil, err
		}
	}

	out := &AvailableResult{
		OrganizationID:     req.OrganizationID,
		WarehouseID:        req.WarehouseID,
		ItemID:             req.ItemID,
		ItemName:           itemNames[req.ItemID],
		UseCharacteristics: showChar && flags.UseCharacteristics,
		UseSeries:          showSeries && flags.UseSeries,
		SerialNumbers:      showSeries && flags.SerialNumbers,
		UseBins:            showBins,
		Rows:               make([]AvailableRow, 0, len(buckets)),
	}
	for k, a := range buckets {
		total := a.free + a.reserved
		if !total.IsPositive() {
			continue
		}
		out.TotalFree += a.free
		out.TotalReserved += a.reserved
		row := AvailableRow{
			CharacteristicID: analytics.PtrOf(k.char),
			SeriesID:         analytics.PtrOf(k.series),
			BinID:            analytics.PtrOf(k.bin),
			FreeQty:          a.free,
			ReservedQty:      a.reserved,
			TotalAvailable:   total,
		}
		if !id.IsNil(k.char) {
			row.CharacteristicName = charNames[k.char]
		}
		if !id.IsNil(k.series) {
			if m, ok := seriesMeta[k.series]; ok {
				row.SeriesName = m.Name
				row.BatchNumber = m.BatchNumber
				row.ProductionDate = m.ProductionDate
				row.ExpiryDate = m.ExpiryDate
				row.SerialNumber = m.SerialNumber
			}
		}
		if !id.IsNil(k.bin) {
			row.BinName = binNames[k.bin]
		}
		out.Rows = append(out.Rows, row)
	}
	slices.SortFunc(out.Rows, compareAvailableRows)
	return out, nil
}

func (s Service) requireSeriesEnabled(ctx context.Context) error {
	on, err := s.SeriesEnabled(ctx)
	if err != nil {
		return err
	}
	if !on {
		return apperror.NewBusinessRule(apperror.CodeOptionDisabled,
			"Включите опцию «Серии и партии номенклатуры» в настройках, чтобы просматривать историю партий")
	}
	return nil
}

func compareAvailableRows(a, b AvailableRow) int {
	// Order-reserved stock first, then earliest expiry (FEFO), then earliest production, then name.
	if a.ReservedQty.IsPositive() != b.ReservedQty.IsPositive() {
		if a.ReservedQty.IsPositive() {
			return -1
		}
		return 1
	}
	if c := compareDatePtr(a.ExpiryDate, b.ExpiryDate); c != 0 {
		return c
	}
	if c := compareDatePtr(a.ProductionDate, b.ProductionDate); c != 0 {
		return c
	}
	return cmp.Or(
		cmp.Compare(a.CharacteristicName, b.CharacteristicName),
		cmp.Compare(a.SeriesName, b.SeriesName),
		cmp.Compare(analytics.RefOf(a.CharacteristicID).String(), analytics.RefOf(b.CharacteristicID).String()),
		cmp.Compare(analytics.RefOf(a.SeriesID).String(), analytics.RefOf(b.SeriesID).String()),
	)
}

func compareDatePtr(a, b *types.Date) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return 1 // rows with expiry dates come before rows without
	case b == nil:
		return -1
	default:
		return cmp.Compare(a.String(), b.String())
	}
}

func unique(in []id.ID) []id.ID {
	if len(in) == 0 {
		return nil
	}
	out := make([]id.ID, 0, len(in))
	seen := make(map[id.ID]bool, len(in))
	for _, v := range in {
		if !id.IsNil(v) && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

func uniqueRefs(in []entity.TypedRef) []entity.TypedRef {
	if len(in) == 0 {
		return nil
	}
	out := make([]entity.TypedRef, 0, len(in))
	seen := make(map[entity.TypedRef]bool, len(in))
	for _, r := range in {
		if !r.IsZero() && !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	return out
}

var _ = item_series.Option
