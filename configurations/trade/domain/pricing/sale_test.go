package pricing_test

import (
	"context"
	"math"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

type catalog map[id.ID]item.Classification

func (c catalog) Items(context.Context, []id.ID) (map[id.ID]item.Classification, error) {
	return c, nil
}

func TestSaleTermsFollowLineIdentity(t *testing.T) {
	t.Parallel()
	one := types.Quantity(types.QuantityScale)
	key, work, fixed := id.New(), id.New(), id.New()
	items := catalog{
		work:  {Kind: item.Work, Hourly: true, TimeNorm: 2 * one, Unit: "операция"},
		fixed: {Kind: item.Work, TimeNorm: one / 2, Unit: "комплект"},
	}
	stored := &customer_order.CustomerOrder{Goods: []customer_order.GoodsLine{{LineID: key, ItemID: work, TimeNorm: one / 2, Unit: "шт."}}}
	edited := &customer_order.CustomerOrder{Goods: []customer_order.GoodsLine{
		{LineID: id.New(), ItemID: work, Quantity: one, Tariff: 101},
		{LineID: key, ItemID: work, Quantity: 3 * one, Tariff: 101, ItemKind: item.Goods, TimeNorm: 4 * one, Unit: "ч"},
	}}
	prepare := func() error {
		return pricing.PrepareSale(t.Context(), items, edited.SaleLines(), stored.SaleLines(), nil)
	}
	require.NoError(t, prepare())
	require.EqualValues(t, 202, edited.Goods[0].Amount)
	old := &edited.Goods[1]
	require.Equal(t, item.Work, old.ItemKind)
	require.Equal(t, "шт.", old.Unit)
	require.Equal(t, one/2, old.TimeNorm)
	require.EqualValues(t, 51, old.Price)
	require.EqualValues(t, 153, old.Amount, "round the unit price before multiplying by quantity")
	old.ItemID = fixed
	require.ErrorContains(t, prepare(), "тариф")
	old.Tariff, old.Price, old.Amount = 0, 120, 360
	require.NoError(t, prepare())
	require.Equal(t, "комплект", old.Unit)
	require.Zero(t, old.TimeNorm)
	require.EqualValues(t, 360, old.Amount)
	edited.Goods[0].Tariff = math.MaxInt64
	require.ErrorContains(t, prepare(), "превышает")
}

func TestSaleStockRequirements(t *testing.T) {
	t.Parallel()
	key := id.New()
	for _, kind := range []item.Kind{item.Service, item.Work} {
		require.NoError(t, pricing.CheckSaleLine(1, kind, nil, 0, nil))
		require.Error(t, pricing.CheckSaleLine(1, kind, &key, 0, &key))
		require.Error(t, pricing.CheckSaleLine(1, kind, &key, 1, nil))
	}
	require.Error(t, pricing.CheckSaleLine(1, item.Goods, nil, 0, nil))
	require.NoError(t, pricing.CheckSaleLine(1, item.Goods, &key, 0, nil))
}
