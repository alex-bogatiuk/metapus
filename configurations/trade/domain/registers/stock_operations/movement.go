// Package stock_operations is the turnover register of what happens to goods
// between buying and selling them (Складские операции): transfers between
// warehouses, write-offs and goods found, by organization, warehouse, item,
// kind and the accounting currency. The documents write the quantity, and the
// cost of what is found; the month closing takes both into the cost of the stock
// and writes what the month's transfers and write-offs cost, as it does for the
// sales.
package stock_operations

import (
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Kind is what happened to the goods.
type Kind string

const (
	// Transfer took goods from WarehouseID to ToWarehouseID.
	Transfer Kind = "transfer"
	// WriteOff took goods from WarehouseID for good.
	WriteOff Kind = "write_off"
	// Surplus put goods found at WarehouseID on the books.
	Surplus Kind = "surplus"
	// Consumption is material included in the price of a work order operation.
	Consumption Kind = "consumption"
	// SalesReturn put goods a customer gave back into WarehouseID and
	// PurchaseReturn gave them back to the supplier. A correction of an invoice's
	// quantity does the same with goods that never left or never came.
	SalesReturn        Kind = "sales_return"
	PurchaseReturn     Kind = "purchase_return"
	SalesCorrection    Kind = "sales_correction"
	PurchaseCorrection Kind = "purchase_correction"
)

// Movement is one line of a warehouse document, or the cost of a month's
// operations.
type Movement struct {
	entity.MovementBase

	OrganizationID   id.ID            `db:"organization_id" json:"organizationId" meta:"label:Организация,ref:organization" register:"dimension"`
	Kind             Kind             `db:"kind" json:"kind" meta:"label:Операция" register:"dimension"`
	WarehouseID      id.ID            `db:"warehouse_id" json:"warehouseId" meta:"label:Склад,ref:warehouse" register:"dimension"`
	ToWarehouseID    id.ID            `db:"to_warehouse_id" json:"toWarehouseId" meta:"label:Склад-получатель,ref:warehouse" register:"dimension,optional"`
	ItemID           id.ID            `db:"item_id" json:"itemId" meta:"label:Номенклатура,ref:item" register:"dimension"`
	CharacteristicID id.ID            `db:"characteristic_id" json:"characteristicId" meta:"label:Характеристика,ref:item_characteristic,option:item_characteristics" register:"dimension,optional"`
	CurrencyID       id.ID            `db:"currency_id" json:"currencyId" meta:"label:Валюта учёта,ref:currency" register:"dimension"`
	WorkOrderID    id.ID            `db:"work_order_id" json:"workOrderId" meta:"label:Заказ-наряд,ref:work_order,option:work_orders" register:"dimension,optional"`
	WorkCode       string           `db:"work_code" json:"workCode" meta:"label:Код работы,option:work_orders" register:"dimension,optional"`
	Quantity       types.Quantity   `db:"quantity" json:"quantity" meta:"label:Количество" register:"resource"`
	Cost           types.MinorUnits `db:"cost" json:"cost" meta:"label:Себестоимость" register:"resource,currency=currency_id"`
}

// Register is the register (reg_stock_operations_movements).
var Register = accumulation.New[Movement](accumulation.Definition{
	Key: "stock_operations", Label: "Складские операции", Table: "reg_stock_operations", Kind: accumulation.Turnovers,
	RLSDimensions: map[string]string{settlement_parties.OrganizationDimension: "organization_id"},
})
