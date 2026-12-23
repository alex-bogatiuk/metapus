package pricing_test

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func TestLineAmount(t *testing.T) {
	t.Parallel()
	scale := types.Quantity(types.QuantityScale)
	tests := []struct {
		name      string
		price     types.MinorUnits
		quantity  types.Quantity
		want      types.MinorUnits
		wantError string
	}{
		{name: "half", price: 101, quantity: scale / 2, want: 51},
		{name: "one and a half", price: 101, quantity: scale + scale/2, want: 152},
		{name: "negative half", price: 101, quantity: -scale / 2, want: -51},
		{name: "below half", price: 101, quantity: 2 * scale / 5, want: 40},
		{name: "whole", price: 101, quantity: 3 * scale, want: 303},
		{name: "zero", price: 101, quantity: 0, want: 0},
		{name: "largest amount fits", price: math.MaxInt64, quantity: scale, want: math.MaxInt64},
		{name: "smallest amount fits", price: math.MinInt64, quantity: scale, want: math.MinInt64},
		{name: "overflow", price: math.MaxInt64, quantity: 2 * scale, wantError: "line amount outside int64 range"},
		{name: "underflow", price: math.MinInt64, quantity: 2 * scale, wantError: "line amount outside int64 range"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := pricing.LineAmount(tt.price, tt.quantity)
			if tt.wantError != "" {
				require.EqualError(t, err, tt.wantError)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, tt.want, got)
		})
	}
}

func TestFillAmounts(t *testing.T) {
	t.Parallel()
	const one = types.Quantity(types.QuantityScale)
	for _, tt := range []struct {
		name                  string
		quantity              types.Quantity
		price, amount         types.MinorUnits
		wantPrice, wantAmount types.MinorUnits
	}{
		{"the amount by the price", 10 * one, 12200, 0, 12200, 122000},
		{"the price by the amount", 3 * one, 0, 100000, 33333, 100000},
		{"both are kept", 3 * one, 33333, 100000, 33333, 100000},
		{"given away", 3 * one, 0, 0, 0, 0},
		{"no quantity", 0, 0, 100000, 0, 100000},
	} {
		t.Run(tt.name, func(t *testing.T) {
			price, amount := tt.price, tt.amount
			require.NoError(t, pricing.FillAmounts([]pricing.PricedLine{{Quantity: tt.quantity, Price: &price, Amount: &amount}}))
			require.Equal(t, []types.MinorUnits{tt.wantPrice, tt.wantAmount}, []types.MinorUnits{price, amount})
		})
	}
	price, amount := types.MinorUnits(math.MaxInt64), types.MinorUnits(0)
	err := pricing.FillAmounts([]pricing.PricedLine{{Quantity: 2 * one, Price: &price, Amount: &amount}})
	require.ErrorContains(t, err, "Строка 1: цена или сумма превышает допустимое значение")
}

func TestRestAmount(t *testing.T) {
	t.Parallel()
	const one = types.Quantity(types.QuantityScale)
	for _, tt := range []struct {
		name           string
		price, amount  types.MinorUnits
		quantity, left types.Quantity
		want           types.MinorUnits
	}{
		{"nothing shipped", 3333, 10000, 3 * one, 3 * one, 10000},
		{"one of three shipped", 3333, 10000, 3 * one, 2 * one, 6667},
		{"the last takes the odd kopeck", 3333, 10000, 3 * one, one, 3334},
		{"an exact price", 120000, 720000, 6 * one, 3 * one, 360000},
		{"an amount apart from the price", 5000, 10000, 3 * one, one, 3333},
		{"never below zero", 1, 60, 100 * one, 20 * one, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := pricing.RestAmount(tt.price, tt.amount, tt.quantity, tt.left)
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}
