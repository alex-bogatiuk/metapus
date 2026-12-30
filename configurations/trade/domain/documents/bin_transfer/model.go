// Package bin_transfer is the transfer between storage bins (Перемещение по
// ячейкам): goods of a warehouse put into a bin, moved to another one or taken
// out of the bins. The warehouse keeps as much as it had, so neither the stock
// nor its cost moves.
package bin_transfer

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
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Definition is shared by persistence, service, registration and wire contracts.
var Definition = entity.Definition{
	Key: "bin_transfer", Name: "BinTransfer", Route: "bin-transfers", Table: "doc_bin_transfers",
	Kind: entity.DocumentKind, RLSDimensions: map[string]string{settlement_parties.OrganizationDimension: "organization_id"},
	// A document without a number gets the next one of its yearly series (ПЯ-2026-00001).
	Number: entity.NumberRule{Prefix: "ПЯ"},
	Parts:  []entity.Part{{Key: "goods", Field: "goods"}},
}

// BinTransfer moves goods between the bins of one warehouse.
type BinTransfer struct {
	entity.Document
	OrganizationID *id.ID      `db:"organization_id" json:"organizationId,omitempty" meta:"label:Организация,ref:organization"`
	WarehouseID    id.ID       `db:"warehouse_id" json:"warehouseId" meta:"label:Склад,ref:warehouse" binding:"required"`
	Goods          []GoodsLine `db:"-" json:"goods" meta:"label:Товары"`
}

// GoodsLine is a row of the goods table part (doc_bin_transfers__goods). An
// empty bin is the stock outside the bins.
type GoodsLine struct {
	LineID           id.ID          `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo           int            `db:"line_no" json:"lineNo" meta:"label:№"`
	ItemID           id.ID          `db:"item_id" json:"itemId" meta:"label:Номенклатура,ref:item" binding:"required"`
	CharacteristicID *id.ID         `db:"characteristic_id" json:"characteristicId,omitempty" meta:"label:Характеристика,ref:item_characteristic,ownedBy:itemId,clearOn:itemId,option:item_characteristics"`
	SeriesID         *id.ID         `db:"series_id" json:"seriesId,omitempty" meta:"label:Серия / партия,ref:item_series,ownedBy:itemId,clearOn:itemId|characteristicId,option:item_series"`
	MarkingCodes     string         `db:"marking_codes" json:"markingCodes" meta:"label:Коды Data Matrix,copy:false,clearOn:itemId|characteristicId|seriesId"`
	Quantity         types.Quantity `db:"quantity" json:"quantity" meta:"label:Количество"`
	FromBinID        *id.ID         `db:"from_bin_id" json:"fromBinId,omitempty" meta:"label:Из ячейки,ref:storage_bin,ownedBy:warehouseId"`
	ToBinID          *id.ID         `db:"to_bin_id" json:"toBinId,omitempty" meta:"label:В ячейку,ref:storage_bin,ownedBy:warehouseId"`
}

func (BinTransfer) EntityDefinition() entity.Definition { return Definition }

func (e *BinTransfer) GetDocumentType() string { return Definition.Name }

func (e *BinTransfer) GetRLSDimensions() map[string]string {
	return settlement_parties.OrganizationDimensions(e.OrganizationID)
}

// SettlementParties names the organization to check; a transfer settles
// nothing.
func (e *BinTransfer) SettlementParties() settlement_parties.Parties {
	return settlement_parties.Parties{OrganizationID: e.OrganizationID}
}

// SetOrganizationID assigns the default organization by value.
func (e *BinTransfer) SetOrganizationID(organization id.ID) { e.OrganizationID = &organization }

// BinPlaces are the bins the lines name.
func (e *BinTransfer) BinPlaces() []bins.Place {
	places := make([]bins.Place, 0, 2*len(e.Goods))
	for i := range e.Goods {
		line := &e.Goods[i]
		places = append(places,
			bins.Place{LineNo: line.LineNo, Warehouse: e.WarehouseID, Bin: &line.FromBinID},
			bins.Place{LineNo: line.LineNo, Warehouse: e.WarehouseID, Bin: &line.ToBinID})
	}
	return places
}

// AnalyticsLines exposes line characteristics and series for validation.
func (e *BinTransfer) AnalyticsLines() []analytics.Line {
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

func (e *BinTransfer) Validate(ctx context.Context) error {
	if err := e.Document.Validate(ctx); err != nil {
		return err
	}
	if err := settlement_parties.ValidateReferences(e.OrganizationID, nil, nil); err != nil {
		return err
	}
	for _, line := range e.Goods {
		if !line.Quantity.IsPositive() {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: количество должно быть больше нуля", line.LineNo))
		}
		from, to := bin_stock.BinOf(line.FromBinID), bin_stock.BinOf(line.ToBinID)
		if from == bin_stock.Outside() && to == bin_stock.Outside() {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: укажите, из какой ячейки взять товар или в какую положить", line.LineNo))
		}
		if from == to {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: товар уже лежит в этой ячейке. Выберите другую", line.LineNo))
		}
	}
	return nil
}

// CanPost checks the document before posting; whether the bins hold the goods
// is the register's check.
func (e *BinTransfer) CanPost(ctx context.Context) error {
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

// RegisterMovements takes every line's quantity out of one bin and puts it
// into the other.
func (e *BinTransfer) RegisterMovements(_ context.Context, out *accumulation.Movements) error {
	if err := settlement_parties.ValidateOrganizationReference(e.OrganizationID); err != nil {
		return err
	}
	for _, line := range e.Goods {
		moved := bin_stock.Movement{
			OrganizationID: *e.OrganizationID, WarehouseID: e.WarehouseID,
			ItemID: line.ItemID, CharacteristicID: analytics.RefOf(line.CharacteristicID), SeriesID: analytics.RefOf(line.SeriesID),
			BinID: bin_stock.BinOf(line.FromBinID), Quantity: line.Quantity,
		}
		bin_stock.Register.Expense(out, moved)
		moved.BinID = bin_stock.BinOf(line.ToBinID)
		bin_stock.Register.Receipt(out, moved)
	}
	return nil
}

var (
	_ accumulation.Source                            = (*BinTransfer)(nil)
	_ bins.Document                                  = (*BinTransfer)(nil)
	_ analytics.Document                             = (*BinTransfer)(nil)
	_ settlement_parties.DefaultOrganizationDocument = (*BinTransfer)(nil)
)
