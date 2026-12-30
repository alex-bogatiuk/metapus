// Package customer_orders is the accumulation register of what customers
// ordered and were not yet given (ЗаказыПокупателей): quantities by order,
// order line and item. The order adds its lines, a goods issue under the
// order takes what it ships of each; no line is shipped more than it holds.
// The order and its issues belong to one organization, which also limits who
// reads the register.
package customer_orders

import (
	"strconv"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Movement is one movement of the register.
type Movement struct {
	entity.MovementBase

	CustomerOrderID id.ID `db:"customer_order_id" json:"customerOrderId" meta:"label:Заказ покупателя,ref:customer_order" register:"dimension"`
	// OrderLine is the code of the order's line (Line).
	OrderLine        string         `db:"order_line" json:"orderLine" meta:"label:Строка заказа" register:"dimension"`
	ItemID           id.ID          `db:"item_id" json:"itemId" meta:"label:Номенклатура,ref:item" register:"dimension"`
	CharacteristicID id.ID          `db:"characteristic_id" json:"characteristicId" meta:"label:Характеристика,ref:item_characteristic,option:item_characteristics" register:"dimension,optional"`
	OrganizationID   id.ID          `db:"organization_id" json:"organizationId" meta:"label:Организация,ref:organization" register:"dimension"`
	Quantity         types.Quantity `db:"quantity" json:"quantity" meta:"label:Количество" register:"resource"`
}

// Register is the customer orders register (reg_customer_orders_movements,
// reg_customer_orders_balances).
var Register = accumulation.New[Movement](accumulation.Definition{
	Key: "customer_orders", Label: "Заказы покупателей", Table: "reg_customer_orders", Kind: accumulation.Balances,
	NonNegative: true, RLSDimensions: map[string]string{settlement_parties.OrganizationDimension: "organization_id"},
})

// Line is the OrderLine of the order line with the code.
func Line(code int) string { return strconv.Itoa(code) }
