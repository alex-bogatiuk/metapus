// Package vehicle_repo checks selections in the transaction of the caller.
package vehicle_repo

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/vehicle"
	carorder "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/customer_order_automotive"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

type Reader struct{}

func (Reader) Stored(ctx context.Context, order id.ID) (carorder.CustomerOrderAutomotive, error) {
	var ext carorder.CustomerOrderAutomotive
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `SELECT vehicle_id,vin,mileage FROM doc_customer_orders__automotive WHERE id=$1`, order).Scan(&ext.VehicleID, &ext.VIN, &ext.Mileage)
	if errors.Is(err, pgx.ErrNoRows) {
		return ext, nil
	}
	if err != nil {
		return ext, fmt.Errorf("read previous vehicle of customer order: %w", err)
	}
	return ext, nil
}

func (Reader) Current(ctx context.Context, car id.ID) (carorder.CustomerOrderAutomotive, error) {
	var ext carorder.CustomerOrderAutomotive
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `SELECT vin,mileage FROM cat_vehicles WHERE id=$1 AND NOT deletion_mark FOR SHARE`, car).Scan(&ext.VIN, &ext.Mileage)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return ext, fmt.Errorf("read vehicle of customer order: %w", err)
	}
	if err != nil || !readable(ctx, vehicle.Definition.Key, car, "vin", "mileage") {
		return ext, apperror.NewValidation("Выберите доступный автомобиль").WithDetail("field", "vehicleId")
	}
	if policy := security.GetFieldPolicy(ctx, "customer_order", "write"); policy != nil && (!policy.IsFieldAllowed("vin") || !policy.IsFieldAllowed("mileage")) {
		return ext, apperror.NewForbidden("Нет права на заполнение данных автомобиля")
	}
	return ext, nil
}

// The server's own operations may run without a request reader.
func readable(ctx context.Context, key string, uid id.ID, fields ...string) bool {
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return true
	}
	if reads.RequireFields(ctx, key, fields...) != nil {
		return false
	}
	rows, err := reads.ReadIDs(ctx, key, []id.ID{uid})
	return err == nil && len(rows) == 1
}

// Check validates references and gives a useful conflict before the unique
// VIN index arbitrates concurrent inserts. Composite FKs protect owner moves.
func (Reader) Check(ctx context.Context, car *vehicle.Vehicle) (vehicle.Checks, error) {
	var c vehicle.Checks
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
  SELECT EXISTS (SELECT 1 FROM cat_vehicles WHERE vin=$1 AND vin<>'' AND id<>$2 AND NOT deletion_mark),
  $3::uuid IS NULL OR EXISTS (SELECT 1 FROM cat_vehicle_makes WHERE id=$3 AND NOT deletion_mark),
  $4::uuid IS NULL OR EXISTS (SELECT 1 FROM cat_vehicle_models WHERE id=$4 AND owner_id=$3 AND NOT deletion_mark),
  $5::uuid IS NULL OR EXISTS (SELECT 1 FROM cat_vehicle_trims WHERE id=$5 AND owner_id=$4 AND NOT deletion_mark),
  $6::uuid IS NULL OR EXISTS (SELECT 1 FROM cat_counterparties WHERE id=$6 AND NOT deletion_mark AND NOT is_folder)`,
		car.VIN, car.ID, car.MakeID, car.ModelID, car.TrimID, car.ProprietorID).Scan(&c.VINInUse, &c.ValidMake, &c.ValidModel, &c.ValidTrim, &c.ValidProprietor)
	if err != nil {
		return c, fmt.Errorf("check vehicle references: %w", err)
	}
	if car.MakeID != nil {
		c.ValidMake = c.ValidMake && readable(ctx, "vehicle_make", *car.MakeID)
	}
	if car.ModelID != nil {
		c.ValidModel = c.ValidModel && readable(ctx, "vehicle_model", *car.ModelID, "owner_id")
	}
	if car.TrimID != nil {
		c.ValidTrim = c.ValidTrim && readable(ctx, "vehicle_trim", *car.TrimID, "owner_id")
	}
	if car.ProprietorID != nil {
		c.ValidProprietor = c.ValidProprietor && readable(ctx, "counterparty", *car.ProprietorID)
	}
	return c, nil
}
