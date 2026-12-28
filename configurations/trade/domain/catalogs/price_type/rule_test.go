package price_type

import (
	"context"
	"math"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

type typesByID map[id.ID]Info

func (m typesByID) Get(_ context.Context, key id.ID) (Info, error) {
	v, ok := m[key]
	if !ok {
		return Info{}, apperror.NewValidation("Вид цен не найден")
	}
	return v, nil
}

func TestDerivedChain(t *testing.T) {
	t.Parallel()
	a, b, c, cur := id.New(), id.New(), id.New(), id.New()
	percent := types.Quantity(types.QuantityScale)
	prices := typesByID{
		a: {ID: a, CurrencyID: cur},
		b: {ID: b, CurrencyID: cur, BasePriceTypeID: &a, Markup: 25 * percent, RoundingStep: 100},
		c: {ID: c, CurrencyID: cur, BasePriceTypeID: &b, Markup: -10 * percent},
	}
	rule, err := RuleFor(t.Context(), prices, c)
	require.NoError(t, err)
	require.Equal(t, a, rule.Root)
	tests := []struct {
		name       string
		give, want types.MinorUnits
		invalid    bool
	}{
		{"half step then discount", 120, 180, false},
		{"no early rounding", 119, 90, false},
		{"too small", 1, 0, true},
		{"overflow", math.MaxInt64, 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := rule.Apply(tt.give)
			if tt.invalid {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
	for _, give := range []Info{
		{ID: a, CurrencyID: cur, BasePriceTypeID: &c}, {ID: a, CurrencyID: cur, BasePriceTypeID: &a},
		{ID: a, CurrencyID: cur, DeletionMark: true}, {ID: a, CurrencyID: id.New()}, {ID: a, CurrencyID: cur, WithoutVAT: true},
	} {
		prices[a] = give
		_, err := RuleFor(t.Context(), prices, c)
		require.Error(t, err)
	}
	delete(prices, a)
	_, err = RuleFor(t.Context(), prices, c)
	require.Error(t, err)
	for _, p := range []PriceType{{Markup: percent}, {RoundingStep: 1}, {BasePriceTypeID: &a, Markup: -100 * percent}, {BasePriceTypeID: &a, RoundingStep: -1}} {
		p.Catalog = entity.NewCatalog("PT", "Витрина")
		p.CurrencyID = cur
		require.Error(t, p.Validate(t.Context()))
	}
}
