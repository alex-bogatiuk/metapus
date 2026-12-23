package proportion_test

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/proportion"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func TestOfRoundsHalfAwayFromZeroAndKeepsTheWhole(t *testing.T) {
	t.Parallel()
	q := func(n int64) types.Quantity { return types.Quantity(n * types.QuantityScale) }
	for name, tt := range map[string]struct {
		amount      types.MinorUnits
		part, whole types.Quantity
		want        types.MinorUnits
	}{
		"170 454.5… rounds up":                {250000, q(15), q(22), 170455},
		"a half rounds away from zero":        {154545, q(10), q(12), 128788},
		"a negative half too":                 {-154545, q(10), q(12), -128788},
		"the whole takes the whole amount":    {154545, q(12), q(12), 154545},
		"nothing of nothing":                  {154545, 0, 0, 154545},
		"a part of zero":                      {0, q(1), q(3), 0},
		"large amounts and quantities do fit": {1_000_000_000_000_000, q(500_000), q(1_000_000), 500_000_000_000_000},
	} {
		got, err := proportion.Of(tt.amount, tt.part, tt.whole)
		require.NoError(t, err, name)
		require.Equal(t, tt.want, got, name)
	}
	_, err := proportion.Of(1, q(1), 0)
	require.Error(t, err)
	_, err = proportion.Of(math.MaxInt64, q(2), q(1))
	require.Error(t, err)
}
