package content_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/order_state"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

// The list of orders has a ready view for every status, in the order of the statuses.
// Not parallel: composing binds the registers the configuration shares.
func TestOrdersHaveAViewForEveryStatus(t *testing.T) {
	orders, ok := sdktest.BuildReadRegistry(sdktest.Compose(content.Trade())).Get("customer_order")
	require.True(t, ok)
	var want, got []string
	for _, status := range order_state.Values {
		want = append(want, status.Value)
	}
	for _, view := range orders.ListViews {
		got = append(got, string(view.Filters["status"].Value.(order_state.Status)))
	}
	require.Equal(t, want, got)
}
