// Package inventory_cost is the accumulation register of the cost of the
// stock (Себестоимость запасов): quantities and their cost by organization,
// warehouse, item and the accounting currency. Only the month closing writes
// it: the month's purchases, surpluses and transfers from other warehouses
// come in; its sales, write-offs and transfers to other warehouses go out at
// the average cost. So the balance at a month's start is the cost of the
// stock left from the closed months.
//
// Goods issued to the workshop stay stock of the organization: they leave the
// warehouse for a line of a work order (WorkOrderID, LineCode), with the cost
// they had there, and lie in it until they are returned or consumed. The
// warehouse of such a row is the one that gave them. What the workshop has is
// thus a part of the same balance, and moving goods to it and back changes no
// total of the organization.
package inventory_cost

import (
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Operation is a movement of the workshop. The warehouse has the opposite row of
// an issue and of a return; what is consumed leaves the stock for good.
type Operation string

const (
	Issue       Operation = "issue"
	Return      Operation = "return"
	Consumption Operation = "consumption"
)

// Movement is what came in (receipt) or went out (expense) of an item at a
// warehouse in the month.
type Movement struct {
	entity.MovementBase

	OrganizationID   id.ID `db:"organization_id" json:"organizationId" meta:"label:Организация,ref:organization" register:"dimension"`
	WarehouseID      id.ID `db:"warehouse_id" json:"warehouseId" meta:"label:Склад,ref:warehouse" register:"dimension"`
	ItemID           id.ID `db:"item_id" json:"itemId" meta:"label:Номенклатура,ref:item" register:"dimension"`
	CharacteristicID id.ID `db:"characteristic_id" json:"characteristicId" meta:"label:Характеристика,ref:item_characteristic,option:item_characteristics" register:"dimension,optional"`
	CurrencyID       id.ID `db:"currency_id" json:"currencyId" meta:"label:Валюта учёта,ref:currency" register:"dimension"`
	// WorkOrderID and LineCode are the line of a work order the goods lie in the
	// workshop for, empty in the warehouse.
	WorkOrderID id.ID  `db:"work_order_id" json:"workOrderId" meta:"label:В цехе по наряду,ref:work_order,option:workshop_stock" register:"dimension,optional"`
	LineCode    string `db:"line_code" json:"lineCode" meta:"label:Строка наряда,option:workshop_stock" register:"dimension,optional"`
	// Operation tells what moved goods to the workshop or out of it.
	Operation Operation        `db:"operation" json:"operation" meta:"label:Операция цеха" register:"attribute"`
	Quantity  types.Quantity   `db:"quantity" json:"quantity" meta:"label:Количество" register:"resource"`
	Amount    types.MinorUnits `db:"amount" json:"amount" meta:"label:Себестоимость" register:"resource,currency=currency_id"`
}

// InWorkshop tells goods in the workshop from those in the warehouse.
func (m Movement) InWorkshop() bool { return !id.IsNil(m.WorkOrderID) }

// Register is the stock cost register (reg_inventory_cost_movements,
// reg_inventory_cost_balances).
var Register = accumulation.New[Movement](accumulation.Definition{
	Key: "inventory_cost", Label: "Себестоимость запасов", Table: "reg_inventory_cost", Kind: accumulation.Balances,
	RLSDimensions: map[string]string{settlement_parties.OrganizationDimension: "organization_id"},
})

// Sequence is the sequence of documents the cost of the stock depends on
// (entity.SequenceRule): the documents that move goods are in it, issues to the workshop and
// returns too, the month
// closing restores it. Each organization closes its own months.
const Sequence = "inventory_cost"

// SequenceBy is the column that splits the sequence: the organization.
const SequenceBy = "organization_id"
