package price_list

import (
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/exchange_rate"
)

func TestCrossRate(t *testing.T) {
	t.Parallel()
	quote := func(rate string, multiplier int) exchange_rate.Resolution {
		return exchange_rate.Resolution{Status: exchange_rate.StatusFresh,
			SelectedQuote: &exchange_rate.Quote{Rate: decimal.RequireFromString(rate), Multiplier: multiplier}}
	}
	usd := exchange_rate.Resolution{Status: exchange_rate.StatusIdentity}
	for name, tc := range map[string]struct {
		currency, accounting exchange_rate.Resolution
		want                 string
	}{
		"both quoted":              {quote("1.1", 1), quote("0.0125", 1), "88"},
		"the platform's base":      {usd, quote("1.25", 100), "80"},
		"accounting is the base":   {quote("0.65", 100), usd, "0.0065"},
		"no quote of the currency": {exchange_rate.Resolution{Status: exchange_rate.StatusMissing}, usd, ""},
		"stale accounting quote":   {usd, exchange_rate.Resolution{Status: "stale"}, ""},
	} {
		value, ok := cross(tc.currency, tc.accounting)
		require.Equal(t, tc.want != "", ok, name)
		if ok {
			require.Equal(t, tc.want, value.String(), name)
		}
	}
}
