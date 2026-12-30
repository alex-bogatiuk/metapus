// Package stock_surplus is the surplus (Оприходование товаров): goods found at
// a warehouse that the books do not have, put into the free stock at a price.
// The month closing takes them into the cost of the stock at that price, so a
// surplus without one is not posted: it would make all of the stock cheaper.
package stock_surplus

import (
	"context"
	"fmt"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/bins"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/stock_count"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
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
	Key: "stock_surplus", Name: "StockSurplus", Route: "stock-surpluses", Table: "doc_stock_surpluses",
	Kind: entity.DocumentKind, RLSDimensions: map[string]string{settlement_parties.OrganizationDimension: "organization_id"},
	// A document without a number gets the next one of its yearly series (ОТ-2026-00001).
	Number: entity.NumberRule{Prefix: "ОТ"},
	Parts:  []entity.Part{{Key: "goods", Field: "goods"}},
	// A surplus changed in a closed month moves the cost sequence back.
	Sequence: entity.SequenceRule{In: []string{inventory_cost.Sequence}, By: inventory_cost.SequenceBy},
}

// StockSurplus puts goods found at a warehouse on the books.
type StockSurplus struct {
	entity.Document
	Basis          entity.TypedRef `db:"basis" json:"basis" meta:"label:Основание,refs:stock_count,copy:false"`
	OrganizationID *id.ID          `db:"organization_id" json:"organizationId,omitempty" meta:"label:Организация,ref:organization"`
	WarehouseID    id.ID           `db:"warehouse_id" json:"warehouseId" meta:"label:Склад,ref:warehouse" binding:"required"`
	// CurrencyID is the accounting currency the prices are in, as it was when
	// the document was created.
	CurrencyID  id.ID            `db:"currency_id" json:"currencyId" meta:"label:Валюта учёта,ref:currency,readOnly:true"`
	TotalAmount types.MinorUnits `db:"total_amount" json:"totalAmount" meta:"label:Сумма,calc:sum(goods.amount)"`
	Goods       []GoodsLine      `db:"-" json:"goods" meta:"label:Товары"`
}

// GoodsLine is a row of the goods table part (doc_stock_surpluses__goods). A
// line without a price gets what such goods cost (FillPrices).
type GoodsLine struct {
	LineID           id.ID          `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo           int            `db:"line_no" json:"lineNo" meta:"label:№"`
	ItemID           id.ID          `db:"item_id" json:"itemId" meta:"label:Номенклатура,ref:item" binding:"required"`
	CharacteristicID *id.ID         `db:"characteristic_id" json:"characteristicId,omitempty" meta:"label:Характеристика,ref:item_characteristic,ownedBy:itemId,clearOn:itemId,option:item_characteristics"`
	SeriesID         *id.ID         `db:"series_id" json:"seriesId,omitempty" meta:"label:Серия / партия,ref:item_series,ownedBy:itemId,clearOn:itemId|characteristicId,option:item_series"`
	MarkingCodes     string         `db:"marking_codes" json:"markingCodes" meta:"label:Коды Data Matrix,copy:false,clearOn:itemId|characteristicId|seriesId"`
	Quantity         types.Quantity `db:"quantity" json:"quantity" meta:"label:Количество"`
	// BinID is the bin the goods are put into; without one they lie outside the bins.
	BinID  *id.ID           `db:"bin_id" json:"binId,omitempty" meta:"label:Ячейка,ref:storage_bin,ownedBy:warehouseId,option:storage_bins"`
	Price  types.MinorUnits `db:"price" json:"price" meta:"label:Цена,recalc:amount/quantity,recalcOn:amount,clearOn:itemId"`
	Amount types.MinorUnits `db:"amount" json:"amount" meta:"label:Сумма,recalc:quantity*price"`
}

func (StockSurplus) EntityDefinition() entity.Definition { return Definition }

func (e *StockSurplus) GetDocumentType() string { return Definition.Name }

func (e *StockSurplus) GetRLSDimensions() map[string]string {
	return settlement_parties.OrganizationDimensions(e.OrganizationID)
}

// SettlementParties names the organization to check; a surplus settles
// nothing.
func (e *StockSurplus) SettlementParties() settlement_parties.Parties {
	return settlement_parties.Parties{OrganizationID: e.OrganizationID}
}

// SetOrganizationID assigns the default organization by value.
func (e *StockSurplus) SetOrganizationID(organization id.ID) { e.OrganizationID = &organization }

// AccountingCurrency is the field a new document takes the accounting currency in.
func (e *StockSurplus) AccountingCurrency() *id.ID { return &e.CurrencyID }

// PricedLines are the fields pricing.FillAmounts completes.
func (e *StockSurplus) PricedLines() []pricing.PricedLine {
	lines := make([]pricing.PricedLine, len(e.Goods))
	for i := range e.Goods {
		line := &e.Goods[i]
		lines[i] = pricing.PricedLine{Quantity: line.Quantity, Price: &line.Price, Amount: &line.Amount}
	}
	return lines
}

// BinPlaces are the bins the lines name.
func (e *StockSurplus) BinPlaces() []bins.Place {
	places := make([]bins.Place, len(e.Goods))
	for i := range e.Goods {
		places[i] = bins.Place{LineNo: e.Goods[i].LineNo, Warehouse: e.WarehouseID, Bin: &e.Goods[i].BinID}
	}
	return places
}

// AnalyticsLines exposes line characteristics and series for validation.
func (e *StockSurplus) AnalyticsLines() []analytics.Line {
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

// SeriesIDs returns all non-nil series referenced by this surplus (for origin sync).
func (e *StockSurplus) SeriesIDs() []id.ID {
	var out []id.ID
	for _, l := range e.Goods {
		if l.SeriesID != nil && !id.IsNil(*l.SeriesID) {
			out = append(out, *l.SeriesID)
		}
	}
	return out
}

// CountTaking is what the document takes from the count it is entered on the
// basis of.
func (e *StockSurplus) CountTaking() stock_count.Taking {
	taking := stock_count.Taking{Count: e.Basis, Side: stock_count.Surplus, Warehouse: e.WarehouseID, Lines: make([]stock_count.Rest, len(e.Goods))}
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

func (e *StockSurplus) Validate(ctx context.Context) error {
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
		if line.Price.IsNegative() || line.Amount.IsNegative() {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: цена и сумма не могут быть отрицательными", line.LineNo))
		}
	}
	return nil
}

// CanPost checks the document before posting.
func (e *StockSurplus) CanPost(ctx context.Context) error {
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
		if line.Price.IsZero() && line.Amount.IsZero() {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: укажите цену. Этот товар ещё не закупали, поэтому его стоимость неизвестна", line.LineNo))
		}
	}
	return e.Validate(ctx)
}

// RegisterMovements adds every line's quantity to the free stock and to its
// bin, and the quantity with its amount to the stock operations, which the
// month closing takes into the stock's cost.
func (e *StockSurplus) RegisterMovements(_ context.Context, out *accumulation.Movements) error {
	if err := settlement_parties.ValidateOrganizationReference(e.OrganizationID); err != nil {
		return err
	}
	for _, line := range e.Goods {
		charID := analytics.RefOf(line.CharacteristicID)
		seriesID := analytics.RefOf(line.SeriesID)
		stock.Register.Receipt(out, stock.Movement{
			OrganizationID: *e.OrganizationID, WarehouseID: e.WarehouseID,
			ItemID: line.ItemID, CharacteristicID: charID, SeriesID: seriesID,
			CustomerOrderID: stock.Free(), Quantity: line.Quantity,
		})
		bin_stock.Register.Receipt(out, bin_stock.Movement{
			OrganizationID: *e.OrganizationID, WarehouseID: e.WarehouseID,
			ItemID: line.ItemID, CharacteristicID: charID, SeriesID: seriesID,
			BinID: bin_stock.BinOf(line.BinID), Quantity: line.Quantity,
		})
		stock_operations.Register.Turnover(out, stock_operations.Movement{
			OrganizationID: *e.OrganizationID, Kind: stock_operations.Surplus, WarehouseID: e.WarehouseID,
			ItemID: line.ItemID, CharacteristicID: charID, CurrencyID: e.CurrencyID,
			Quantity: line.Quantity, Cost: line.Amount,
		})
	}
	return nil
}

var (
	_ accumulation.Source                            = (*StockSurplus)(nil)
	_ stock_count.Taker                              = (*StockSurplus)(nil)
	_ bins.Document                                  = (*StockSurplus)(nil)
	_ analytics.Document                             = (*StockSurplus)(nil)
	_ settlement_parties.DefaultOrganizationDocument = (*StockSurplus)(nil)
)
