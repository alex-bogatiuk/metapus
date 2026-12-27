// Package customer_order_automotive adds the vehicle and its snapshot at the
// time of a parts order. The buyer need not be the current vehicle owner.
package customer_order_automotive

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/vehicle"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

// CustomerOrderAutomotive can also record a VIN before a vehicle is known.
type CustomerOrderAutomotive struct {
	VehicleID *id.ID `db:"vehicle_id" json:"vehicleId,omitempty" meta:"label:Автомобиль,ref:vehicle"`
	VIN       string `db:"vin" json:"vin" meta:"label:VIN"`
	Mileage   int    `db:"mileage" json:"mileage" meta:"label:Пробег (км)"`
}

func (e *CustomerOrderAutomotive) Validate(context.Context) error {
	if e.VehicleID != nil && id.IsNil(*e.VehicleID) {
		e.VehicleID = nil
	}
	e.VIN = vehicle.NormalizeVIN(e.VIN)
	return vehicle.ValidateSnapshot(e.VIN, e.Mileage)
}

// SnapshotReader reads the current car and the previous order snapshot in
// the transaction of the order. Reposting must never refresh old mileage.
type SnapshotReader interface {
	Stored(ctx context.Context, order id.ID) (CustomerOrderAutomotive, error)
	Current(ctx context.Context, car id.ID) (CustomerOrderAutomotive, error)
}

func BeforeWrite(reader SnapshotReader) func(context.Context, *customer_order.CustomerOrder, *CustomerOrderAutomotive) error {
	return func(ctx context.Context, order *customer_order.CustomerOrder, ext *CustomerOrderAutomotive) error {
		if ext.VehicleID == nil {
			return nil
		}
		stored, err := reader.Stored(ctx, order.ID)
		if err != nil {
			return err
		}
		if stored.VehicleID != nil && *stored.VehicleID == *ext.VehicleID {
			if ext.VIN != stored.VIN {
				return apperror.NewValidation("VIN связанного автомобиля зафиксирован в заказе").WithDetail("field", "vin")
			}
			return nil
		}
		car, err := reader.Current(ctx, *ext.VehicleID)
		if err != nil {
			return err
		}
		// The generic form retains the old values when the user selects a
		// different car. Never carry the previous car's odometer into the order.
		if stored.VehicleID != nil {
			if ext.VIN == stored.VIN {
				ext.VIN = ""
			}
			if ext.Mileage == stored.Mileage {
				ext.Mileage = 0
			}
		}
		if ext.VIN != "" && car.VIN != "" && ext.VIN != car.VIN {
			return apperror.NewValidation("VIN не совпадает с выбранным автомобилем").WithDetail("field", "vin")
		}
		if ext.VIN == "" {
			ext.VIN = car.VIN
		}
		if ext.Mileage == 0 {
			ext.Mileage = car.Mileage
		}
		return nil
	}
}
