// Package supplier_orders is the accumulation register of what was ordered
// from suppliers and has not arrived yet (ЗаказыПоставщикам): quantities by
// supplier order, its line and item. The supplier order adds its lines, a goods
// receipt takes what arrives of each; no line brings more than it holds.
//
// A line bought for a customer order names it, so the balance also tells how
// much of the customers' demand is placed with suppliers (package demand).
package supplier_orders

import (
	"strconv"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Movement is one movement of the register. The organization, the supplier and
// the warehouse are the order's own: as dimensions they keep an order from
// changing them once goods have arrived.
type Movement struct {
	entity.MovementBase

	OrganizationID  id.ID `db:"organization_id" json:"organizationId" meta:"label:Организация,ref:organization" register:"dimension"`
	SupplierID      id.ID `db:"supplier_id" json:"supplierId" meta:"label:Поставщик,ref:counterparty" register:"dimension"`
	WarehouseID     id.ID `db:"warehouse_id" json:"warehouseId" meta:"label:Склад,ref:warehouse" register:"dimension"`
	SupplierOrderID id.ID `db:"supplier_order_id" json:"supplierOrderId" meta:"label:Заказ поставщику,ref:supplier_order" register:"dimension"`
	// OrderLine is the code of the supplier order's line (Line).
	OrderLine        string `db:"order_line" json:"orderLine" meta:"label:Строка заказа" register:"dimension"`
	ItemID           id.ID  `db:"item_id" json:"itemId" meta:"label:Номенклатура,ref:item" register:"dimension"`
	CharacteristicID id.ID  `db:"characteristic_id" json:"characteristicId" meta:"label:Характеристика,ref:item_characteristic,option:item_characteristics" register:"dimension,optional"`
	// CustomerOrderID is whom the line was bought for, none for the stock.
	CustomerOrderID id.ID          `db:"customer_order_id" json:"customerOrderId" meta:"label:Заказ покупателя,ref:customer_order" register:"dimension,optional"`
	Quantity        types.Quantity `db:"quantity" json:"quantity" meta:"label:Количество" register:"resource"`
}

// Register is the supplier orders register (reg_supplier_orders_movements,
// reg_supplier_orders_balances).
var Register = accumulation.New[Movement](accumulation.Definition{
	Key: "supplier_orders", Label: "Заказы поставщикам", Table: "reg_supplier_orders", Kind: accumulation.Balances,
	NonNegative: true, RLSDimensions: map[string]string{settlement_parties.OrganizationDimension: "organization_id", "warehouse": "warehouse_id"},
})

// Line is the OrderLine of the order line with the code.
func Line(code int) string { return strconv.Itoa(code) }

// ForStock is the customer order of what is bought for nobody.
func ForStock() id.ID { return id.Nil() }

// OrderOf is the customer order a reference names, ForStock without one.
func OrderOf(order *id.ID) id.ID {
	if order == nil {
		return ForStock()
	}
	return *order
}
