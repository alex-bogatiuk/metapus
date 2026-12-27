// Package car_recommendations records the work and parts suggested for a car.
package car_recommendations

import (
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/information"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Record is one recommendation line of a posted customer order.
type Record struct {
	information.RecordBase

	VehicleID            id.ID          `db:"vehicle_id" json:"vehicleId" meta:"label:Автомобиль,ref:vehicle" register:"dimension,optional"`
	VIN                  string         `db:"vin" json:"vin" meta:"label:VIN" register:"dimension,optional"`
	RecommendationLineID string         `db:"recommendation_line_id" json:"recommendationLineId" meta:"label:Строка рекомендации" register:"dimension"`
	ItemID               id.ID          `db:"item_id" json:"itemId" meta:"label:Номенклатура,ref:item" register:"resource"`
	Description          string         `db:"description" json:"description" meta:"label:Рекомендация" register:"resource"`
	Quantity             types.Quantity `db:"quantity" json:"quantity" meta:"label:Количество" register:"resource"`
	Urgent               bool           `db:"urgent" json:"urgent" meta:"label:Срочно" register:"resource"`
}

// Register holds recommendations by vehicle, VIN snapshot and the line that made them.
var Register = information.New[Record](information.Definition{
	Key: "car_recommendations", Label: "Рекомендации автомобилям", Table: "reg_car_recommendations",
	Periodicity: information.NonPeriodic, Mode: information.Recorder, ReadWith: "customer_order",
})
