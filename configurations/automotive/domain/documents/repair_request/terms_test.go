package repair_request

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	m "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/maintenance"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func TestNormPrecedence(t *testing.T) {
	model, trim := id.New(), id.New()
	r := RepairRequest{ModelID: &model, TrimID: &trim}
	rows := []m.Norm{
		{ModelID: id.New(), TrimID: trim, Hours: 5 * _one},
		{ModelID: model, TrimID: id.New(), Hours: 4 * _one},
		{ModelID: model, Hours: 2 * _one},
		{ModelID: model, TrimID: trim, Hours: _one},
	}
	for i, want := range []types.Quantity{3 * _one, 2 * _one, _one} {
		group := slices.Clone(rows[:i+2])
		for range 2 {
			got, _ := r.norm(3*_one, group)
			require.Equal(t, want, got)
			slices.Reverse(group)
		}
	}
}

func TestTariffScope(t *testing.T) {
	org, class, currency, kind, shop, price := id.New(), id.New(), id.New(), id.New(), id.New(), id.New()
	r := RepairRequest{OrganizationID: &org, CurrencyID: currency, RepairKindID: &kind, WorkshopID: &shop, PriceTypeID: &price}
	r.Date = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	base := m.Tariff{OrganizationID: org, WorkClassID: class, CurrencyID: currency, Rate: 100}
	base.Period = r.Date.Truncate(24 * time.Hour)
	exact := base
	exact.RepairKindID, exact.WorkshopID, exact.PriceTypeID, exact.Rate = kind, shop, price, 400
	for _, change := range []func(*m.Tariff){
		func(v *m.Tariff) { v.OrganizationID = id.New() },
		func(v *m.Tariff) { v.CurrencyID = id.New() },
		func(v *m.Tariff) { v.WorkClassID = id.New() },
		func(v *m.Tariff) { v.RepairKindID = id.New() },
		func(v *m.Tariff) { v.WorkshopID = id.New() },
		func(v *m.Tariff) { v.PriceTypeID = id.New() },
		func(v *m.Tariff) { v.Period = v.Period.AddDate(0, 0, 1) },
	} {
		mismatch := exact
		change(&mismatch)
		rates := r.rates(class, []m.Tariff{base, mismatch}, time.UTC)
		require.Len(t, rates, 1)
		require.Equal(t, base.Rate, rates[0].Tariff)
	}
	a, b := base, base
	a.RepairKindID, a.Rate = kind, 200
	b.WorkshopID, b.Rate = shop, 300
	b.Period = b.Period.AddDate(0, 0, -1)
	rows := []m.Tariff{a, base, b}
	options := r.rates(class, rows, time.UTC)
	require.Len(t, options, 2)
	require.NotEqual(t, options[0].Basis, options[1].Basis)
	rows = append(rows, exact)
	for range 2 {
		rates := r.rates(class, rows, time.UTC)
		require.Len(t, rates, 1)
		require.Equal(t, exact.Rate, rates[0].Tariff)
		slices.Reverse(rows)
	}
}

func TestRateRoundingAndOverflow(t *testing.T) {
	got, err := product(10001, 5*_one/4, 6*_one/5)
	require.NoError(t, err)
	require.EqualValues(t, 15002, got)
	_, err = product(math.MaxInt64, 2*_one, _one)
	require.Error(t, err)
	_, err = product(1, _one/10, _one)
	require.Error(t, err)
}
