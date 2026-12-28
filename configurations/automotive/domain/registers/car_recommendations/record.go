// Package car_recommendations keeps the work suggested for each car and what
// has become of it: one record for a recommendation, whichever documents
// suggest it.
package car_recommendations

import (
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/recommendation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/information"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Record is derived from the documents (recommendation_repo.Sync) and never
// edited. A recommendation that no document suggests any more has no record,
// so a document marked for deletion is not held by the register.
type Record struct {
	information.RecordBase

	Recommendation  string               `db:"recommendation" json:"recommendation" meta:"label:Идентификатор рекомендации" register:"dimension"`
	VehicleID       id.ID                `db:"vehicle_id" json:"vehicleId" meta:"label:Автомобиль,ref:vehicle" register:"resource,index"`
	VIN             string               `db:"vin" json:"vin" meta:"label:VIN" register:"resource,index"`
	State           recommendation.State `db:"state" json:"state" meta:"label:Состояние" register:"resource"`
	Source          entity.TypedRef      `db:"source" json:"source" meta:"label:Источник,refs:customer_order|repair_request|vehicle_inspection|work_order" register:"resource"`
	Since           types.Date           `db:"since" json:"since" meta:"label:Дата" register:"resource"`
	ReasonID        id.ID                `db:"reason_id" json:"reasonId" meta:"label:Типовая причина,ref:repair_reason" register:"resource"`
	ItemID          id.ID                `db:"item_id" json:"itemId" meta:"label:Номенклатура,ref:item" register:"resource"`
	Description     string               `db:"description" json:"description" meta:"label:Рекомендация" register:"resource"`
	Quantity        types.Quantity       `db:"quantity" json:"quantity" meta:"label:Количество" register:"resource"`
	DoneQuantity    types.Quantity       `db:"done_quantity" json:"doneQuantity" meta:"label:Выполнено" register:"resource"`
	Urgent          bool                 `db:"urgent" json:"urgent" meta:"label:Срочно" register:"resource"`
	Document        entity.TypedRef      `db:"document" json:"document" meta:"label:Документ решения,refs:repair_request|work_order" register:"resource,optional"`
	RefusalReasonID id.ID                `db:"refusal_reason_id" json:"refusalReasonId" meta:"label:Причина отказа,ref:refusal_reason" register:"resource"`
	Comment         string               `db:"comment" json:"comment" meta:"label:Комментарий" register:"resource"`
}

func (r Record) Content() recommendation.Content {
	return recommendation.Content{ItemID: r.ItemID, ReasonID: r.ReasonID, Description: r.Description, Quantity: r.Quantity, Urgent: r.Urgent}
}

func (r Record) Car() recommendation.Car {
	return recommendation.Car{VehicleID: r.VehicleID, VIN: r.VIN}
}

var Register = information.New[Record](information.Definition{
	Key: "car_recommendations", Label: "Рекомендации автомобилям", Table: "reg_car_recommendations",
	Periodicity: information.NonPeriodic, Mode: information.Independent,
})
