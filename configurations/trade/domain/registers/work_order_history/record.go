package work_order_history

import (
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/work_order_state"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/information"
)

// Record is the state an order took at its period.
type Record struct {
	information.RecordBase

	WorkOrderID id.ID                   `db:"work_order_id" json:"workOrderId" meta:"label:Заказ-наряд,ref:work_order" register:"dimension"`
	StateID     id.ID                   `db:"state_id" json:"stateId" meta:"label:Состояние,ref:work_order_state" register:"resource"`
	Status      work_order_state.Status `db:"status" json:"status" meta:"label:Статус" register:"resource"`
	AuthorID    id.ID                   `db:"author_id" json:"authorId" meta:"label:Автор,ref:user" register:"resource"`
}

// Register is the order state history (reg_work_order_history).
var Register = information.New[Record](information.Definition{
	Key: "work_order_history", Label: "История состояний заказ-нарядов", Table: "reg_work_order_history",
	Periodicity: information.Microsecond, Mode: information.Independent, ReadWith: "work_order",
})
