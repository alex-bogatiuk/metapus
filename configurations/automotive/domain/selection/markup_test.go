package selection_test

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/parts"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/selection"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func TestMatrix(t *testing.T) {
	kind, brand, group, currency := id.New(), id.New(), id.New(), id.New()
	const one = types.Quantity(types.QuantityScale)
	first := selection.Rule{PriceTypeID: kind, CurrencyID: currency, Band: "Первая", Markup: 25 * one, Step: 100, Upper: 1000}
	second := first
	second.Lower, second.Upper, second.Markup = 1000, 0, 10*one
	require.False(t, first.Overlaps(second))
	byGroup, byBrand, both := second, second, second
	byGroup.PriceGroupID, byGroup.Markup = group, 20*one
	byBrand.BrandID, byBrand.Markup = brand, 30*one
	both.PriceGroupID, both.BrandID, both.Markup = group, brand, 40*one
	rules := []selection.Rule{first, second, byGroup, byBrand, both}
	for _, tt := range []struct {
		give         types.MinorUnits
		brand, group id.ID
		want         types.MinorUnits
	}{
		{0, brand, group, 0}, {120, brand, group, 200}, {999, brand, group, 1200}, {1000, id.Nil(), id.Nil(), 1100},
		{1000, id.Nil(), group, 1200}, {1000, brand, id.Nil(), 1300}, {1000, brand, group, 1400},
	} {
		got, err := selection.Quote(rules, kind, currency, tt.brand, tt.group, tt.give)
		require.NoError(t, err)
		require.Equal(t, tt.want, got)
	}
	_, err := selection.Quote(rules, kind, currency, brand, group, math.MaxInt64)
	require.Error(t, err)
	_, err = selection.Quote([]selection.Rule{first, first}, kind, currency, brand, group, 120)
	require.Error(t, err)
	for _, change := range []func(*selection.Rule){
		func(r *selection.Rule) { r.Lower = -1 }, func(r *selection.Rule) { r.Upper = r.Lower }, func(r *selection.Rule) { r.Step = -1 },
		func(r *selection.Rule) { r.Markup = -1 }, func(r *selection.Rule) { r.CurrencyID = id.New() }, func(r *selection.Rule) { r.Band = " " },
	} {
		bad := second
		change(&bad)
		require.Error(t, bad.Validate(currency))
	}
}
func TestBasketAndMargin(t *testing.T) {
	const one = types.Quantity(types.QuantityScale)
	c := selection.Choice{Quantity: 2 * one, Price: 100}
	fit := parts.Assessment{Status: parts.Check}
	validate := func() error { return c.Validate(fit, 100, 2*one, 4*one, 2*one, true) }
	require.Error(t, validate())
	c.Checked = true
	require.NoError(t, validate())
	c.Quantity = one
	require.Error(t, validate())
	c.Quantity = 4 * one
	require.Error(t, validate())
	c.Quantity = 2 * one
	fit.Status = parts.Excluded
	require.Error(t, validate())
	require.NoError(t, selection.CheckMargin(100, 100, 150, one+one/2))
	require.Error(t, selection.CheckMargin(100, 99, 150, one+one/2))
	require.Error(t, selection.CheckMargin(100, 100, 149, one+one/2))
}
