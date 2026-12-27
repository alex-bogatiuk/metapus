// Package vehicle_history keeps the successive states of each vehicle.
package vehicle_history

import (
	"context"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/vehicle"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/information"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Record is effective from Period until the next change of this vehicle.
// A nil UUID denotes an unassigned proprietor, including after a transfer.
type Record struct {
	information.RecordBase

	VehicleID    id.ID          `db:"vehicle_id" json:"vehicleId" meta:"label:Автомобиль,ref:vehicle" register:"dimension"`
	ProprietorID id.ID          `db:"proprietor_id" json:"proprietorId" meta:"label:Владелец,ref:counterparty" register:"resource"`
	Plate        string         `db:"plate" json:"plate" meta:"label:Госномер" register:"resource"`
	Mileage      types.Quantity `db:"mileage" json:"mileage" meta:"label:Пробег (км)" register:"resource"`
}

var Register = information.New[Record](information.Definition{
	Key: "vehicle_history", Label: "История автомобилей", Table: "reg_vehicle_history",
	Periodicity: information.Microsecond, Mode: information.Independent, ReadWith: "vehicle",
})

// At returns the state effective at the given instant, or nil before creation.
func At(ctx context.Context, vehicleID id.ID, at time.Time) (*Record, error) {
	last, err := Register.SliceLast(ctx, at, information.Filter{"vehicle_id": vehicleID})
	if err != nil || len(last) == 0 {
		return nil, err
	}
	return &last[0], nil
}

// Capture runs in the catalog transaction after the write has locked the
// vehicle. Changes to unrelated attributes do not start a new period.
func Capture(ctx context.Context, car *vehicle.Vehicle) error {
	at := time.Now()
	previous, err := At(ctx, car.ID, at)
	if err != nil {
		return err
	}
	current := Record{
		RecordBase: information.RecordBase{Period: at},
		VehicleID:  car.ID, Plate: car.Plate,
		Mileage: types.NewQuantityFromInt64Scaled(int64(car.Mileage) * types.QuantityScale),
	}
	if car.ProprietorID != nil {
		current.ProprietorID = *car.ProprietorID
	}
	if previous != nil && previous.ProprietorID == current.ProprietorID && previous.Plate == current.Plate && previous.Mileage == current.Mileage {
		return nil
	}
	return Register.Set(ctx, current)
}
