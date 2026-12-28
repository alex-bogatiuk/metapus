package accounting_test

import (
	"math"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accounting"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/exchange_rate"
)

func TestConvert(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name           string
		amount         types.MinorUnits
		source, target int
		rate           string
		multiplier     int
		want           types.MinorUnits
	}{
		{"half", 250, 0, 2, "0.67", 100, 168},
		{"negative half", -250, 0, 2, "0.67", 100, -168},
		{"repeating", 100, 2, 3, "1", 3, 333},
		{"zero scale", 150, 2, 0, "1", 1, 2},
		{"zero", 0, 2, 18, "2", 1, 0},
		{"exact above float precision", 9007199254740993, 18, 18, "1", 1, 9007199254740993},
		{"max", math.MaxInt64, 0, 18, "0.000000000000000001", 1, math.MaxInt64},
		{"min", math.MinInt64, 0, 18, "0.000000000000000001", 1, math.MinInt64},
		{"negative half rounds to MinInt64", -6148914691236517205, 0, 0, "1.5", 1, math.MinInt64},
	} {
		t.Run(tc.name, func(t *testing.T) {
			from := exchange_rate.CurrencyRef{ID: id.New(), DecimalPlaces: tc.source}
			to := exchange_rate.CurrencyRef{ID: id.New(), DecimalPlaces: tc.target}
			quote := exchange_rate.Quote{Currency: from, BaseCurrency: to, Rate: decimal.RequireFromString(tc.rate), Multiplier: tc.multiplier}
			got, err := accounting.Convert(tc.amount, from, to, &quote)
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestConvertRequiresConsistentUnitsAndDirectQuote(t *testing.T) {
	t.Parallel()
	from := exchange_rate.CurrencyRef{ID: id.New(), DecimalPlaces: 2}
	to := exchange_rate.CurrencyRef{ID: id.New(), DecimalPlaces: 2}
	q := exchange_rate.Quote{Currency: from, BaseCurrency: to, Rate: decimal.NewFromInt(2), Multiplier: 1}
	unchanged, err := accounting.Convert(math.MinInt64, from, from, nil)
	require.NoError(t, err)
	require.Equal(t, types.MinorUnits(math.MinInt64), unchanged)
	reject := func(a types.MinorUnits, c, b exchange_rate.CurrencyRef, quote *exchange_rate.Quote) {
		t.Helper()
		_, err := accounting.Convert(a, c, b, quote)
		require.Error(t, err)
	}
	reject(1, from, from, &q)
	reject(1, from, to, nil)
	reject(1, to, from, &q)
	reject(1, from, exchange_rate.CurrencyRef{ID: from.ID}, nil)
	reject(1, exchange_rate.CurrencyRef{}, to, &q)
	reject(1, from, exchange_rate.CurrencyRef{ID: to.ID, DecimalPlaces: 19}, &q)
	reject(math.MaxInt64, from, to, &q)
	reject(math.MinInt64, from, to, &q)
	q.BaseCurrency.DecimalPlaces++
	reject(1, from, to, &q)
	q.BaseCurrency = to
	q.Multiplier = 0
	reject(1, from, to, &q)
	q.Multiplier = -1
	reject(1, from, to, &q)
	q.Multiplier = 1
	q.Rate = decimal.Zero
	reject(1, from, to, &q)
	q.Rate = decimal.RequireFromString("0.0000000000000000001")
	reject(1, from, to, &q)
	q.Rate = decimal.RequireFromString("123456789012345678901")
	reject(1, from, to, &q)
	// MaxInt64 + 0.5 overflows int64 only after half-away-from-zero rounding.
	zeroFrom := exchange_rate.CurrencyRef{ID: from.ID, DecimalPlaces: 0}
	zeroTo := exchange_rate.CurrencyRef{ID: to.ID, DecimalPlaces: 0}
	halfOver := exchange_rate.Quote{Currency: zeroFrom, BaseCurrency: zeroTo, Rate: decimal.RequireFromString("1.5"), Multiplier: 1}
	reject(6148914691236517205, zeroFrom, zeroTo, &halfOver)
}

func TestConvertVia(t *testing.T) {
	t.Parallel()
	base := exchange_rate.CurrencyRef{ID: id.New(), DecimalPlaces: 2}
	from := exchange_rate.CurrencyRef{ID: id.New(), DecimalPlaces: 3}
	to := exchange_rate.CurrencyRef{ID: id.New(), DecimalPlaces: 2}
	source := exchange_rate.SourceRef{ID: id.New()}
	a := &exchange_rate.Quote{Currency: from, BaseCurrency: base, Source: source, Rate: decimal.NewFromInt(1), Multiplier: 3}
	b := &exchange_rate.Quote{Currency: to, BaseCurrency: base, Source: source, Rate: decimal.NewFromInt(1), Multiplier: 15}
	tests := []struct {
		name             string
		give             types.MinorUnits
		currency, target exchange_rate.CurrencyRef
		left, right      *exchange_rate.Quote
		want             types.MinorUnits
		invalid          bool
	}{
		{"no intermediate rounding", 1, from, to, a, b, 1, false},
		{"negative half", -1, from, to, a, b, -1, false},
		{"direct", 1000, from, base, a, nil, 33, false},
		{"inverse", 10, base, to, nil, b, 150, false},
		{"missing", 1, from, to, nil, b, 0, true},
		{"reversed", 1, from, to, b, a, 0, true},
		{"overflow", math.MaxInt64, base, to, nil, b, 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			value, err := accounting.ConvertVia(tt.give, tt.currency, tt.target, base, tt.left, tt.right)
			if tt.invalid {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, value)
		})
	}
	b.Source.ID = id.New()
	_, err := accounting.ConvertVia(1, from, to, base, a, b)
	require.Error(t, err)
}
