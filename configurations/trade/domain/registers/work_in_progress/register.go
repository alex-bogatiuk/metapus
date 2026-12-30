// Package work_in_progress is the accumulation register of what the workshop
// has (Детали в цехе): quantities by organization, work order, line of its
// goods or materials, item, the warehouse that gave them and the customer order
// they were given under.
//
// An issue to the workshop takes goods from the warehouse and puts them here,
// a return takes them back, and closing the work order consumes the rest. The
// stock register cannot hold them: its quantities lie in a warehouse, are
// counted there and can be sold, and over the bins they add up to the stock.
// The cost of the same goods is in the register of the cost of the stock
// (inventory_cost), by the same line: only the month closing knows it, and those
// who move the goods need not see it. The order tells how to undo an issue: what was given under one goes back
// to it.
package work_in_progress

import (
	"strconv"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Option is the key of the option the register belongs to.
const Option = "workshop_stock"

// Movement is one movement of the register.
type Movement struct {
	entity.MovementBase

	OrganizationID id.ID `db:"organization_id" json:"organizationId" meta:"label:Организация,ref:organization" register:"dimension"`
	WorkOrderID    id.ID `db:"work_order_id" json:"workOrderId" meta:"label:Заказ-наряд,ref:work_order" register:"dimension"`
	// LineCode is the code of the work order's line of goods or materials (Line).
	LineCode         string `db:"line_code" json:"lineCode" meta:"label:Строка наряда" register:"dimension"`
	ItemID           id.ID  `db:"item_id" json:"itemId" meta:"label:Номенклатура,ref:item" register:"dimension"`
	CharacteristicID id.ID  `db:"characteristic_id" json:"characteristicId" meta:"label:Характеристика,ref:item_characteristic,option:item_characteristics" register:"dimension,optional"`
	SeriesID         id.ID  `db:"series_id" json:"seriesId" meta:"label:Серия / партия,ref:item_series,option:item_series" register:"dimension,optional"`
	WarehouseID      id.ID  `db:"warehouse_id" json:"warehouseId" meta:"label:Склад выдачи,ref:warehouse" register:"dimension"`
	// CustomerOrderID is the order that supplied the goods, Beside when none did.
	CustomerOrderID id.ID `db:"customer_order_id" json:"customerOrderId" meta:"label:Обеспечивающий заказ,ref:customer_order" register:"dimension,optional"`
	// WorkCode is the work a material is consumed by, empty for goods sold and for
	// what is issued or returned. The month closing charges the cost by it.
	WorkCode string         `db:"work_code" json:"workCode" meta:"label:Код работы" register:"attribute"`
	Quantity types.Quantity `db:"quantity" json:"quantity" meta:"label:Количество" register:"resource"`
}

// Register is the register (reg_work_in_progress_movements,
// reg_work_in_progress_balances). Nothing is returned or consumed that the
// workshop does not have.
var Register = accumulation.New[Movement](accumulation.Definition{
	Key: "work_in_progress", Label: "Детали в цехе", Table: "reg_work_in_progress", Kind: accumulation.Balances,
	NonNegative: true, RLSDimensions: map[string]string{settlement_parties.OrganizationDimension: "organization_id"},
	Option: Option,
})

// Beside is the order of goods given beside any order: none.
func Beside() id.ID { return id.Nil() }

// Line is the LineCode of the work order's line with the code.
func Line(code int) string { return strconv.Itoa(code) }
