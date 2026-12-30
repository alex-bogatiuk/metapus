// Package sales is the turnover register of sales (Продажи): quantities,
// revenue, VAT and cost of goods sold, by organization, warehouse, item,
// customer, work order, work code and currency. Invoices and completed
// sales on work orders write the quantity, the revenue
// without VAT and the VAT in its currency; the month closing writes the cost of each month's sales in the
// accounting currency, so the gross profit is the revenue less the cost.
package sales

import (
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// CostKind tells the rows of cost apart: what a month sold, what its returns
// gave back and by how much a later price of a receipt changed what had been
// sold. A document's own rows have none.
type CostKind string

const (
	CostSold     CostKind = "sold"
	CostRestored CostKind = "restored"
	CostRevalued CostKind = "revalued"
)

// Movement is one sale, or the cost of a month's sales.
type Movement struct {
	entity.MovementBase

	OrganizationID   id.ID  `db:"organization_id" json:"organizationId" meta:"label:Организация,ref:organization" register:"dimension"`
	WarehouseID      id.ID  `db:"warehouse_id" json:"warehouseId" meta:"label:Склад,ref:warehouse" register:"dimension,optional"`
	ItemID           id.ID  `db:"item_id" json:"itemId" meta:"label:Номенклатура,ref:item" register:"dimension"`
	CharacteristicID id.ID  `db:"characteristic_id" json:"characteristicId" meta:"label:Характеристика,ref:item_characteristic,option:item_characteristics" register:"dimension,optional"`
	CustomerID       id.ID  `db:"customer_id" json:"customerId" meta:"label:Покупатель,ref:counterparty" register:"dimension"`
	CurrencyID     id.ID  `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency" register:"dimension"`
	WorkOrderID    id.ID  `db:"work_order_id" json:"workOrderId" meta:"label:Заказ-наряд,ref:work_order,option:work_orders" register:"dimension,optional"`
	WorkCode       string `db:"work_code" json:"workCode" meta:"label:Код работы,option:work_orders" register:"dimension,optional"`
	// SourceDocument is the sale a return or a correction changes, empty for the
	// sale itself. The month closing finds the cost to restore by it.
	SourceDocument entity.TypedRef  `db:"source_document" json:"sourceDocument" meta:"label:Исходный документ,refs:goods_issue|retail_receipt" register:"dimension,optional"`
	CostKind       CostKind         `db:"cost_kind" json:"costKind" meta:"label:Вид себестоимости" register:"attribute"`
	Quantity       types.Quantity   `db:"quantity" json:"quantity" meta:"label:Количество" register:"resource"`
	Revenue        types.MinorUnits `db:"revenue" json:"revenue" meta:"label:Выручка без НДС" register:"resource,currency=currency_id"`
	VATAmount      types.MinorUnits `db:"vat_amount" json:"vatAmount" meta:"label:НДС" register:"resource,currency=currency_id"`
	Cost           types.MinorUnits `db:"cost" json:"cost" meta:"label:Себестоимость" register:"resource,currency=currency_id"`
}

// Register is the sales register (reg_sales_movements).
var Register = accumulation.New[Movement](accumulation.Definition{
	Key: "sales", Label: "Продажи", Table: "reg_sales", Kind: accumulation.Turnovers,
	RLSDimensions: map[string]string{settlement_parties.OrganizationDimension: "organization_id"},
})
