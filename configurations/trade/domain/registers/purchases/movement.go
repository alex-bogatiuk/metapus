// Package purchases is the turnover register of purchases (Закупки):
// quantities and amounts bought, by organization, warehouse, item, supplier
// and currency. The goods receipt writes it. Amount is what the goods cost
// the organization, and the month closing takes it into the cost of the
// stock; VATAmount is the VAT it deducts. The supplier is owed both.
package purchases

import (
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Movement is one purchase: a line of a goods receipt.
type Movement struct {
	entity.MovementBase

	OrganizationID   id.ID `db:"organization_id" json:"organizationId" meta:"label:Организация,ref:organization" register:"dimension"`
	WarehouseID      id.ID `db:"warehouse_id" json:"warehouseId" meta:"label:Склад,ref:warehouse" register:"dimension"`
	ItemID           id.ID `db:"item_id" json:"itemId" meta:"label:Номенклатура,ref:item" register:"dimension"`
	CharacteristicID id.ID `db:"characteristic_id" json:"characteristicId" meta:"label:Характеристика,ref:item_characteristic,option:item_characteristics" register:"dimension,optional"`
	SupplierID       id.ID `db:"supplier_id" json:"supplierId" meta:"label:Поставщик,ref:counterparty" register:"dimension"`
	CurrencyID     id.ID `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency" register:"dimension"`
	// SourceDocument is the receipt a return or a correction changes, empty for
	// the receipt itself. The month closing finds by it what stock costs less or
	// more. A changed price is a row without quantity.
	SourceDocument entity.TypedRef  `db:"source_document" json:"sourceDocument" meta:"label:Исходный документ,refs:goods_receipt" register:"dimension,optional"`
	Quantity       types.Quantity   `db:"quantity" json:"quantity" meta:"label:Количество" register:"resource"`
	Amount         types.MinorUnits `db:"amount" json:"amount" meta:"label:Стоимость" register:"resource,currency=currency_id"`
	VATAmount      types.MinorUnits `db:"vat_amount" json:"vatAmount" meta:"label:НДС к вычету" register:"resource,currency=currency_id"`
}

// Register is the purchases register (reg_purchases_movements).
var Register = accumulation.New[Movement](accumulation.Definition{
	Key: "purchases", Label: "Закупки", Table: "reg_purchases", Kind: accumulation.Turnovers,
	RLSDimensions: map[string]string{settlement_parties.OrganizationDimension: "organization_id"},
})
