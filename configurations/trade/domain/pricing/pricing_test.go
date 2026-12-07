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
