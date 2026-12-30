// Package stock_count is the stock count (Инвентаризация): what a warehouse
// should hold at a moment by the books and what was found there. It moves
// nothing: what is missing is written off and what is found is put on the books
// by documents entered on its basis, which other people may be in charge of.
package stock_count

import (
	"context"
	"fmt"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/bins"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/bin_stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Definition is shared by persistence, service, registration and wire contracts.
var Definition = entity.Definition{
	Key: "stock_count", Name: "StockCount", Route: "stock-counts", Table: "doc_stock_counts",
	Kind: entity.DocumentKind, RLSDimensions: map[string]string{settlement_parties.OrganizationDimension: "organization_id"},
	// A document without a number gets the next one of its yearly series (ИН-2026-00001).
	Number: entity.NumberRule{Prefix: "ИН"},
	Parts:  []entity.Part{{Key: "goods", Field: "goods"}},
}

// CodeBookChanged refuses a count whose book quantities are no longer those of
// its date: a document has been entered or changed before it.
const CodeBookChanged = "STOCK_COUNT_BOOK_CHANGED"

// StockCount compares what a warehouse holds with the books.
type StockCount struct {
	entity.Document
	OrganizationID *id.ID `db:"organization_id" json:"organizationId,omitempty" meta:"label:Организация,ref:organization"`
	WarehouseID    id.ID  `db:"warehouse_id" json:"warehouseId" meta:"label:Склад,ref:warehouse" binding:"required"`
	// ByBins, ByCharacteristics and BySeries snapshot which options were active
	// when the count was saved, so an older count keeps its own granularity.
	ByBins            bool        `db:"by_bins" json:"byBins" meta:"label:По ячейкам,readOnly:true,copy:false,option:storage_bins"`
	ByCharacteristics bool        `db:"by_characteristics" json:"byCharacteristics" meta:"label:По характеристикам,readOnly:true,copy:false,option:item_characteristics"`
	BySeries          bool        `db:"by_series" json:"bySeries" meta:"label:По сериям,readOnly:true,copy:false,option:item_series"`
	Goods             []GoodsLine `db:"-" json:"goods" meta:"label:Товары"`
}

// GoodsLine is a row of the goods table part (doc_stock_counts__goods): an
// item, optionally broken down by characteristic, series and bin.
type GoodsLine struct {
	LineID           id.ID  `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo           int    `db:"line_no" json:"lineNo" meta:"label:№"`
	ItemID           id.ID  `db:"item_id" json:"itemId" meta:"label:Номенклатура,ref:item" binding:"required"`
	CharacteristicID *id.ID `db:"characteristic_id" json:"characteristicId,omitempty" meta:"label:Характеристика,ref:item_characteristic,ownedBy:itemId,clearOn:itemId,option:item_characteristics"`
	SeriesID         *id.ID `db:"series_id" json:"seriesId,omitempty" meta:"label:Серия / партия,ref:item_series,ownedBy:itemId,clearOn:itemId|characteristicId,option:item_series"`
	BinID            *id.ID `db:"bin_id" json:"binId,omitempty" meta:"label:Ячейка,ref:storage_bin,ownedBy:warehouseId,option:storage_bins"`
	// Book is the quantity by the books just before the document's date. The
	// server writes it each time the document is saved.
	Book types.Quantity `db:"book" json:"book" meta:"label:По учёту,readOnly:true,copy:false"`
	// Actual is nil until somebody has counted: a shelf that was passed by
	// must not look like one that agrees with the books, nor like an empty one.
	Actual     *types.Quantity `db:"actual" json:"actual,omitempty" meta:"label:Факт,copy:false"`
	Difference *types.Quantity `db:"difference" json:"difference,omitempty" meta:"label:Отклонение,calc:actual-book,copy:false"`
}

func (StockCount) EntityDefinition() entity.Definition { return Definition }

func (e *StockCount) GetDocumentType() string { return Definition.Name }

func (e *StockCount) GetRLSDimensions() map[string]string {
	return settlement_parties.OrganizationDimensions(e.OrganizationID)
}

// SettlementParties names the organization to check; a count settles nothing.
func (e *StockCount) SettlementParties() settlement_parties.Parties {
	return settlement_parties.Parties{OrganizationID: e.OrganizationID}
}

// SetOrganizationID assigns the default organization by value.
func (e *StockCount) SetOrganizationID(organization id.ID) { e.OrganizationID = &organization }

// BinPlaces are the bins the lines name.
func (e *StockCount) BinPlaces() []bins.Place {
	places := make([]bins.Place, len(e.Goods))
	for i := range e.Goods {
		places[i] = bins.Place{LineNo: e.Goods[i].LineNo, Warehouse: e.WarehouseID, Bin: &e.Goods[i].BinID}
	}
	return places
}

// AnalyticsLines exposes line characteristics and series for validation.
func (e *StockCount) AnalyticsLines() []analytics.Line {
	lines := make([]analytics.Line, len(e.Goods))
	for i := range e.Goods {
		l := &e.Goods[i]
		var qty types.Quantity
		if l.Actual != nil {
			qty = *l.Actual
		}
		lines[i] = analytics.Line{
			LineNo:               l.LineNo,
			ItemID:               l.ItemID,
			Quantity:             qty,
			Characteristic:       &l.CharacteristicID,
			Series:               &l.SeriesID,
			RequireSeries:        true,
			AllowZeroOrOneSerial: l.Actual != nil,
		}
	}
	return lines
}

func (e *StockCount) Validate(ctx context.Context) error {
	if err := e.Document.Validate(ctx); err != nil {
		return err
	}
	if err := settlement_parties.ValidateOrganizationReference(e.OrganizationID); err != nil {
		return err
	}
	return e.validateLines()
}

func (e *StockCount) validateLines() error {
	counted := make(map[Place]int, len(e.Goods))
	for _, line := range e.Goods {
		if line.Actual != nil && line.Actual.IsNegative() {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: фактическое количество не может быть отрицательным", line.LineNo))
		}
		place := line.place()
		if first, ok := counted[place]; ok {
			return apperror.NewValidation(fmt.Sprintf("Строка %d повторяет строку %d. Объедините их: номенклатура в одном месте считается один раз", line.LineNo, first))
		}
		counted[place] = line.LineNo
	}
	return nil
}

// CanPost checks the document before posting; Check compares it with the
// books in the posting's transaction.
func (e *StockCount) CanPost(ctx context.Context) error {
	if err := e.Document.CanPost(ctx); err != nil {
		return err
	}
	if id.IsNil(e.WarehouseID) {
		return apperror.NewValidation("Укажите склад")
	}
	if len(e.Goods) == 0 {
		return apperror.NewValidation("Добавьте в документ хотя бы одну строку")
	}
	for _, line := range e.Goods {
		if line.Actual == nil {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: укажите фактическое количество. Если товара нет, введите 0", line.LineNo))
		}
	}
	return e.Validate(ctx)
}

// Place is an item where it is counted: with optional characteristic, series and bin.
type Place struct{ Item, Characteristic, Series, Bin id.ID }

func (l GoodsLine) place() Place {
	return Place{
		Item:           l.ItemID,
		Characteristic: analytics.RefOf(l.CharacteristicID),
		Series:         analytics.RefOf(l.SeriesID),
		Bin:            bin_stock.BinOf(l.BinID),
	}
}

var (
	_ bins.Document                                  = (*StockCount)(nil)
	_ analytics.Document                             = (*StockCount)(nil)
	_ settlement_parties.DefaultOrganizationDocument = (*StockCount)(nil)
)
