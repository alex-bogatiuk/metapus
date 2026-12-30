// Package bin_stock is the accumulation register of where the stock lies
// (Запасы в ячейках): quantities by organization, warehouse, item and storage
// bin. An empty bin is the stock outside the bins. The stock register says whom the
// goods are promised to, this one says on which shelf they are: a reserve
// does not name a shelf and moving goods between shelves does not know the
// order. Every document that moves the warehouse moves both, whether the bins
// are enabled or not, so over the bins the quantities add up to the stock.
package bin_stock

import (
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/storage_bin"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Movement is one movement of the register.
type Movement struct {
	entity.MovementBase

	OrganizationID   id.ID          `db:"organization_id" json:"organizationId" meta:"label:Организация,ref:organization" register:"dimension"`
	WarehouseID      id.ID          `db:"warehouse_id" json:"warehouseId" meta:"label:Склад,ref:warehouse" register:"dimension"`
	ItemID           id.ID          `db:"item_id" json:"itemId" meta:"label:Номенклатура,ref:item" register:"dimension"`
	CharacteristicID id.ID          `db:"characteristic_id" json:"characteristicId" meta:"label:Характеристика,ref:item_characteristic,option:item_characteristics" register:"dimension,optional"`
	SeriesID         id.ID          `db:"series_id" json:"seriesId" meta:"label:Серия / партия,ref:item_series,option:item_series" register:"dimension,optional"`
	BinID            id.ID          `db:"bin_id" json:"binId" meta:"label:Ячейка,ref:storage_bin" register:"dimension,optional"`
	Quantity         types.Quantity `db:"quantity" json:"quantity" meta:"label:Количество" register:"resource"`
}

// Register is the register (reg_bin_stock_movements, reg_bin_stock_balances).
// It is not NonNegative: the platform would name every shortage of the stock
// a second time, to a shop without bins too. bins.Control refuses what the
// stock register lets pass.
var Register = accumulation.New[Movement](accumulation.Definition{
	Key: "bin_stock", Label: "Запасы в ячейках", Table: "reg_bin_stock", Kind: accumulation.Balances,
	RLSDimensions: map[string]string{settlement_parties.OrganizationDimension: "organization_id"},
	Option:        storage_bin.Option,
})

// Outside is the bin of the stock outside the bins: none.
func Outside() id.ID { return id.Nil() }

// BinOf is the bin a reference names, Outside without one.
func BinOf(bin *id.ID) id.ID {
	if bin == nil {
		return Outside()
	}
	return *bin
}
