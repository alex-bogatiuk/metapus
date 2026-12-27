package customer_order_automotive_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/customer_order_automotive"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

func TestValidateAcceptsAWellFormedVIN(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	order := &customer_order_automotive.CustomerOrderAutomotive{VIN: "wvw zzz 1jz xw000001", Mileage: 120500}
	require.NoError(t, order.Validate(ctx))
	require.Equal(t, "WVWZZZ1JZXW000001", order.VIN, "Validate stores the VIN normalized")
	require.NoError(t, (&customer_order_automotive.CustomerOrderAutomotive{}).Validate(ctx), "an order without a car")

	for _, vin := range []string{"WVWZZZ1JZXW00000", "WVWZZZ1JZXW0000011", "WVWZZZ1JZXWO00001", "WVWZZZ1JZXW00000Я"} {
		err := (&customer_order_automotive.CustomerOrderAutomotive{VIN: vin}).Validate(ctx)
		require.ErrorContains(t, err, "VIN", vin)
	}
	require.ErrorContains(t, (&customer_order_automotive.CustomerOrderAutomotive{Mileage: -1}).Validate(ctx), "Пробег")
}

type cars struct {
	stored, current customer_order_automotive.CustomerOrderAutomotive
}

func (c cars) Stored(context.Context, id.ID) (customer_order_automotive.CustomerOrderAutomotive, error) {
	return c.stored, nil
}
func (c cars) Current(context.Context, id.ID) (customer_order_automotive.CustomerOrderAutomotive, error) {
	return c.current, nil
}

func TestVehicleSnapshotSurvivesRepostingAndChangesWithTheCar(t *testing.T) {
	t.Parallel()
	previous := customer_order_automotive.CustomerOrderAutomotive{VehicleID: new(id.New()), VIN: "WVWZZZ1JZXW000001", Mileage: 75000}
	other := customer_order_automotive.CustomerOrderAutomotive{VehicleID: new(id.New()), VIN: "XTA210740Y1234567", Mileage: 30000}
	write := customer_order_automotive.BeforeWrite(cars{stored: previous, current: other})
	doc := &customer_order.CustomerOrder{}
	ext := previous
	require.NoError(t, write(t.Context(), doc, &ext))
	require.Equal(t, previous, ext)
	ext.VIN = other.VIN
	require.ErrorContains(t, write(t.Context(), doc, &ext), "VIN")
	ext = previous
	ext.VehicleID = other.VehicleID
	require.NoError(t, write(t.Context(), doc, &ext))
	require.Equal(t, other, ext)
	ext.VIN, ext.Mileage = "", 32000
	require.NoError(t, write(t.Context(), doc, &ext))
	require.Equal(t, other.VIN, ext.VIN)
	require.Equal(t, 32000, ext.Mileage)
}
