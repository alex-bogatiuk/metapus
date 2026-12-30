// Package stock_transfer is the transfer between warehouses (Перемещение
// товаров): goods of an organization taken from one warehouse to another. Only
// the free stock is moved: a reserve is promised to a customer at the warehouse
// of the order. The goods keep their cost; the month closing takes it along at
// the month's average of the warehouse they left.
package stock_transfer

import (
	"context"
	"fmt"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/bins"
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
	Key: "stock_transfer", Name: "StockTransfer", Route: "stock-transfers", Table: "doc_stock_transfers",
	Kind: entity.DocumentKind, RLSDimensions: map[string]string{settlement_parties.OrganizationDimension: "organization_id"},
	// A document without a number gets the next one of its yearly series (ПТ-2026-00001).
	Number: entity.NumberRule{Prefix: "ПТ"},
	Parts:  []entity.Part{{Key: "goods", Field: "goods"}},
	// A transfer changed in a closed month moves the cost sequence back.
	Sequence: entity.SequenceRule{In: []string{inventory_cost.Sequence}, By: inventory_cost.SequenceBy},
}

// StockTransfer moves goods from one warehouse to another.
type StockTransfer struct {
	entity.Document
	OrganizationID  *id.ID `db:"organization_id" json:"organizationId,omitempty" meta:"label:Организация,ref:organization"`
	FromWarehouseID id.ID  `db:"from_warehouse_id" json:"fromWarehouseId" meta:"label:Склад-отправитель,ref:warehouse" binding:"required"`
	ToWarehouseID   id.ID  `db:"to_warehouse_id" json:"toWarehouseId" meta:"label:Склад-получатель,ref:warehouse" binding:"required"`
	// CurrencyID is the accounting currency the month closing writes the cost
	// of the transfer in, as it was when the document was created.
	CurrencyID id.ID       `db:"currency_id" json:"currencyId" meta:"label:Валюта учёта,ref:currency,readOnly:true"`
	Goods      []GoodsLine `db:"-" json:"goods" meta:"label:Товары"`
}

// GoodsLine is a row of the goods table part (doc_stock_transfers__goods). An
// empty bin is the stock outside the bins.
type GoodsLine struct {
	LineID           id.ID          `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo           int            `db:"line_no" json:"lineNo" meta:"label:№"`
	ItemID           id.ID          `db:"item_id" json:"itemId" meta:"label:Номенклатура,ref:item" binding:"required"`
	CharacteristicID *id.ID         `db:"characteristic_id" json:"characteristicId,omitempty" meta:"label:Характеристика,ref:item_characteristic,ownedBy:itemId,clearOn:itemId,option:item_characteristics"`
	SeriesID         *id.ID         `db:"series_id" json:"seriesId,omitempty" meta:"label:Серия / партия,ref:item_series,ownedBy:itemId,clearOn:itemId|characteristicId,option:item_series"`
	MarkingCodes     string         `db:"marking_codes" json:"markingCodes" meta:"label:Коды Data Matrix,copy:false,clearOn:itemId|characteristicId|seriesId"`
	Quantity         types.Quantity `db:"quantity" json:"quantity" meta:"label:Количество"`
	FromBinID        *id.ID         `db:"from_bin_id" json:"fromBinId,omitempty" meta:"label:Из ячейки,ref:storage_bin,ownedBy:fromWarehouseId,option:storage_bins"`
	ToBinID          *id.ID         `db:"to_bin_id" json:"toBinId,omitempty" meta:"label:В ячейку,ref:storage_bin,ownedBy:toWarehouseId,option:storage_bins"`
}

func (StockTransfer) EntityDefinition() entity.Definition { return Definition }

func (e *StockTransfer) GetDocumentType() string { return Definition.Name }

func (e *StockTransfer) GetRLSDimensions() map[string]string {
	return settlement_parties.OrganizationDimensions(e.OrganizationID)
}

// SettlementParties names the organization to check; a transfer settles
// nothing.
func (e *StockTransfer) SettlementParties() settlement_parties.Parties {
	return settlement_parties.Parties{OrganizationID: e.OrganizationID}
}

// SetOrganizationID assigns the default organization by value.
func (e *StockTransfer) SetOrganizationID(organization id.ID) { e.OrganizationID = &organization }

// AccountingCurrency is the field a new document takes the accounting currency in.
func (e *StockTransfer) AccountingCurrency() *id.ID { return &e.CurrencyID }

// BinPlaces are the bins the lines name: of the warehouse the goods leave and
// of the one they come to.
func (e *StockTransfer) BinPlaces() []bins.Place {
	places := make([]bins.Place, 0, 2*len(e.Goods))
	for i := range e.Goods {
		line := &e.Goods[i]
		places = append(places,
			bins.Place{LineNo: line.LineNo, Warehouse: e.FromWarehouseID, Bin: &line.FromBinID},
			bins.Place{LineNo: line.LineNo, Warehouse: e.ToWarehouseID, Bin: &line.ToBinID})
	}
	return places
}

// AnalyticsLines exposes line characteristics and series for validation.
func (e *StockTransfer) AnalyticsLines() []analytics.Line {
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

func (e *StockTransfer) Validate(ctx context.Context) error {
	if err := e.Document.Validate(ctx); err != nil {
		return err
	}
	if err := settlement_parties.ValidateOrganizationReference(e.OrganizationID); err != nil {
		return err
	}
	if !id.IsNil(e.FromWarehouseID) && e.FromWarehouseID == e.ToWarehouseID {
		return apperror.NewValidation("Склад-получатель совпадает с отправителем. Выберите другой склад").WithDetail("field", "toWarehouseId")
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
func (e *StockTransfer) CanPost(ctx context.Context) error {
	if err := e.Document.CanPost(ctx); err != nil {
		return err
	}
	if id.IsNil(e.FromWarehouseID) || id.IsNil(e.ToWarehouseID) {
		return apperror.NewValidation("Укажите склад-отправитель и склад-получатель")
	}
	if len(e.Goods) == 0 {
		return apperror.NewValidation("Добавьте в документ хотя бы одну строку")
	}
	return e.Validate(ctx)
}

// RegisterMovements takes every line's quantity from the free stock of one
// warehouse, and its bin, to the other's.
func (e *StockTransfer) RegisterMovements(_ context.Context, out *accumulation.Movements) error {
	if err := settlement_parties.ValidateOrganizationReference(e.OrganizationID); err != nil {
		return err
	}
	for _, line := range e.Goods {
		charID := analytics.RefOf(line.CharacteristicID)
		seriesID := analytics.RefOf(line.SeriesID)
		moved := stock.Movement{
			OrganizationID: *e.OrganizationID, WarehouseID: e.FromWarehouseID,
			ItemID: line.ItemID, CharacteristicID: charID, SeriesID: seriesID,
			CustomerOrderID: stock.Free(), Quantity: line.Quantity,
		}
		stock.Register.Expense(out, moved)
		moved.WarehouseID = e.ToWarehouseID
		stock.Register.Receipt(out, moved)

		place := bin_stock.Movement{
			OrganizationID: *e.OrganizationID, WarehouseID: e.FromWarehouseID,
			ItemID: line.ItemID, CharacteristicID: charID, SeriesID: seriesID,
			BinID: bin_stock.BinOf(line.FromBinID), Quantity: line.Quantity,
		}
		bin_stock.Register.Expense(out, place)
		place.WarehouseID, place.BinID = e.ToWarehouseID, bin_stock.BinOf(line.ToBinID)
		bin_stock.Register.Receipt(out, place)

		stock_operations.Register.Turnover(out, stock_operations.Movement{
			OrganizationID: *e.OrganizationID, Kind: stock_operations.Transfer, WarehouseID: e.FromWarehouseID, ToWarehouseID: e.ToWarehouseID,
			ItemID: line.ItemID, CharacteristicID: charID, CurrencyID: e.CurrencyID, Quantity: line.Quantity,
		})
	}
	return nil
}

var (
	_ accumulation.Source                            = (*StockTransfer)(nil)
	_ bins.Document                                  = (*StockTransfer)(nil)
	_ analytics.Document                             = (*StockTransfer)(nil)
	_ settlement_parties.DefaultOrganizationDocument = (*StockTransfer)(nil)
)
