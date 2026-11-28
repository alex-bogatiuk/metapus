package customer_order_automotive_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/customer_order_automotive"
)

func TestNormalizeVINDropsSeparatorsAndCase(t *testing.T) {
	t.Parallel()
	for vin, want := range map[string]string{
		"wvw-zzz-1jz-xw-000001": "WVWZZZ1JZXW000001",
		" XTA 21074 0Y1234567 ": "XTA210740Y1234567",
		"":                      "",
	} {
		require.Equal(t, want, customer_order_automotive.NormalizeVIN(vin), vin)
	}
}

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
