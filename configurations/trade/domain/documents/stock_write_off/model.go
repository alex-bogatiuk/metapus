// Package stock_write_off is the write-off (Списание товаров): goods that are
// broken, spoiled, missing or used up, taken from a warehouse for good. Only the
// free stock is written off: whose reserve is lost is for a person to decide,
// in the order. The month closing costs it at the month's average.
package stock_write_off

import (
	"context"
	"fmt"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/bins"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/stock_count"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/bin_stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/inventory_cost"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock_operations"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Definition is shared by persistence, service, registration and wire contracts.
var Definition = entity.Definition{
	Key: "stock_write_off", Name: "StockWriteOff", Route: "stock-write-offs", Table: "doc_stock_write_offs",
	Kind: entity.DocumentKind, RLSDimensions: map[string]string{settlement_parties.OrganizationDimension: "organization_id"},
	// A document without a number gets the next one of its yearly series (СТ-2026-00001).
	Number: entity.NumberRule{Prefix: "СТ"},
	Parts:  []entity.Part{{Key: "goods", Field: "goods"}},
	// A write-off changed in a closed month moves the cost sequence back.
	Sequence: entity.SequenceRule{In: []string{inventory_cost.Sequence}, By: inventory_cost.SequenceBy},
}

// StockWriteOff takes goods from a warehouse for good.
type StockWriteOff struct {
	entity.Document
	Basis          entity.TypedRef `db:"basis" json:"basis" meta:"label:Основание,refs:stock_count,copy:false"`
	OrganizationID *id.ID          `db:"organization_id" json:"organizationId,omitempty" meta:"label:Организация,ref:organization"`
	WarehouseID    id.ID           `db:"warehouse_id" json:"warehouseId" meta:"label:Склад,ref:warehouse" binding:"required"`
	// CurrencyID is the accounting currency the month closing writes the cost
	// of the write-off in, as it was when the document was created.
	CurrencyID id.ID       `db:"currency_id" json:"currencyId" meta:"label:Валюта учёта,ref:currency,readOnly:true"`
	Goods      []GoodsLine `db:"-" json:"goods" meta:"label:Товары"`
}

// GoodsLine is a row of the goods table part (doc_stock_write_offs__goods).
type GoodsLine struct {
	LineID           id.ID          `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo           int            `db:"line_no" json:"lineNo" meta:"label:№"`
	ItemID           id.ID          `db:"item_id" json:"itemId" meta:"label:Номенклатура,ref:item" binding:"required"`
	CharacteristicID *id.ID         `db:"characteristic_id" json:"characteristicId,omitempty" meta:"label:Характеристика,ref:item_characteristic,ownedBy:itemId,clearOn:itemId,option:item_characteristics"`
	SeriesID         *id.ID         `db:"series_id" json:"seriesId,omitempty" meta:"label:Серия / партия,ref:item_series,ownedBy:itemId,clearOn:itemId|characteristicId,option:item_series"`
	MarkingCodes     string         `db:"marking_codes" json:"markingCodes" meta:"label:Коды Data Matrix,copy:false,clearOn:itemId|characteristicId|seriesId"`
	Quantity         types.Quantity `db:"quantity" json:"quantity" meta:"label:Количество"`
	// BinID is the bin the goods are taken from; without one they lie outside the bins.
	BinID *id.ID `db:"bin_id" json:"binId,omitempty" meta:"label:Ячейка,ref:storage_bin,ownedBy:warehouseId,option:storage_bins"`
}

func (StockWriteOff) EntityDefinition() entity.Definition { return Definition }

func (e *StockWriteOff) GetDocumentType() string { return Definition.Name }

func (e *StockWriteOff) GetRLSDimensions() map[string]string {
	return settlement_parties.OrganizationDimensions(e.OrganizationID)
}

// SettlementParties names the organization to check; a write-off settles
// nothing.
func (e *StockWriteOff) SettlementParties() settlement_parties.Parties {
	return settlement_parties.Parties{OrganizationID: e.OrganizationID}
}

// SetOrganizationID assigns the default organization by value.
func (e *StockWriteOff) SetOrganizationID(organization id.ID) { e.OrganizationID = &organization }

// AccountingCurrency is the field a new document takes the accounting currency in.
func (e *StockWriteOff) AccountingCurrency() *id.ID { return &e.CurrencyID }

// BinPlaces are the bins the lines name.
func (e *StockWriteOff) BinPlaces() []bins.Place {
	places := make([]bins.Place, len(e.Goods))
	for i := range e.Goods {
		places[i] = bins.Place{LineNo: e.Goods[i].LineNo, Warehouse: e.WarehouseID, Bin: &e.Goods[i].BinID}
	}
	return places
}

// AnalyticsLines exposes line characteristics and series for validation.
func (e *StockWriteOff) AnalyticsLines() []analytics.Line {
	lines := make([]analytics.Line, len(e.Goods))
	for i := range e.Goods {
		l := &e.Goods[i]
		lines[i] = analytics.Line{
			LineNo:         l.LineNo,
			ItemID:         l.ItemID,
			Quantity:       l.Quantity,
			Characteristic: &l.CharacteristicID,
			Series:         &l.SeriesID,
			RequireSeries:  true,
			CheckSerialQty: true,
		}
	}
	return lines
}

// CountTaking is what the document takes from the count it is entered on the
// basis of.
func (e *StockWriteOff) CountTaking() stock_count.Taking {
	taking := stock_count.Taking{Count: e.Basis, Side: stock_count.Shortage, Warehouse: e.WarehouseID, Lines: make([]stock_count.Rest, len(e.Goods))}
	if e.OrganizationID != nil {
		taking.Organization = *e.OrganizationID
	}
	for i, line := range e.Goods {
		taking.Lines[i] = stock_count.Rest{
			ItemID: line.ItemID, CharacteristicID: line.CharacteristicID, SeriesID: line.SeriesID,
			BinID: line.BinID, Quantity: line.Quantity,
		}
	}
	return taking
}

func (e *StockWriteOff) Validate(ctx context.Context) error {
	if err := e.Document.Validate(ctx); err != nil {
		return err
	}
	if err := settlement_parties.ValidateOrganizationReference(e.OrganizationID); err != nil {
		return err
	}
	for _, line := range e.Goods {
		if !line.Quantity.IsPositive() {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: количество должно быть больше нуля", line.LineNo))
		}
	}
	return nil
}

// CanPost checks the document before posting; whether the warehouse has the
// goods free is the register's check.
func (e *StockWriteOff) CanPost(ctx context.Context) error {
	if err := e.Document.CanPost(ctx); err != nil {
		return err
	}
	if id.IsNil(e.WarehouseID) {
		return apperror.NewValidation("Укажите склад")
	}
	if len(e.Goods) == 0 {
		return apperror.NewValidation("Добавьте в документ хотя бы одну строку")
	}
	return e.Validate(ctx)
}

// RegisterMovements takes every line's quantity from the free stock and from
// its bin.
func (e *StockWriteOff) RegisterMovements(_ context.Context, out *accumulation.Movements) error {
	if err := settlement_parties.ValidateOrganizationReference(e.OrganizationID); err != nil {
		return err
	}
	for _, line := range e.Goods {
		charID := analytics.RefOf(line.CharacteristicID)
		seriesID := analytics.RefOf(line.SeriesID)
		stock.Register.Expense(out, stock.Movement{
			OrganizationID: *e.OrganizationID, WarehouseID: e.WarehouseID,
			ItemID: line.ItemID, CharacteristicID: charID, SeriesID: seriesID,
			CustomerOrderID: stock.Free(), Quantity: line.Quantity,
		})
		bin_stock.Register.Expense(out, bin_stock.Movement{
			OrganizationID: *e.OrganizationID, WarehouseID: e.WarehouseID,
			ItemID: line.ItemID, CharacteristicID: charID, SeriesID: seriesID,
			BinID: bin_stock.BinOf(line.BinID), Quantity: line.Quantity,
		})
		stock_operations.Register.Turnover(out, stock_operations.Movement{
			OrganizationID: *e.OrganizationID, Kind: stock_operations.WriteOff, WarehouseID: e.WarehouseID,
			ItemID: line.ItemID, CharacteristicID: charID, CurrencyID: e.CurrencyID, Quantity: line.Quantity,
		})
	}
	return nil
}

var (
	_ accumulation.Source                            = (*StockWriteOff)(nil)
	_ stock_count.Taker                              = (*StockWriteOff)(nil)
	_ bins.Document                                  = (*StockWriteOff)(nil)
	_ analytics.Document                             = (*StockWriteOff)(nil)
	_ settlement_parties.DefaultOrganizationDocument = (*StockWriteOff)(nil)
)
