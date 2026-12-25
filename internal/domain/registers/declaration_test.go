package registers_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accounting"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
)

func TestAccountingUnit(t *testing.T) {
	t.Parallel()
	type costs struct {
		entity.MovementBase
		Cost types.MinorUnits `db:"cost" json:"cost" register:"resource,currency=accounting"`
		accounting.Unit
		Tax types.MinorUnits `db:"tax" json:"tax" register:"resource,currency=accounting"`
	}
	reg := accumulation.New[costs](accumulation.Definition{Key: "costs", Label: "Costs", Table: "reg_costs", Kind: accumulation.Turnovers})
	s := reg.Schema()
	require.Equal(t, []string{"accounting_currency_id"}, s.DimensionColumns())
	require.Equal(t, "accountingCurrencyId", s.Dimensions[0].JSON)
	require.Equal(t, "currency", s.Dimensions[0].Ref)
	for _, f := range s.Resources {
		require.Equal(t, "accounting_currency_id", f.Currency)
	}
	out := accumulation.NewMovements(id.New(), "Doc", 1, time.Now())
	reg.Turnover(out, costs{})
	require.Error(t, out.Err())
	out = accumulation.NewMovements(id.New(), "Doc", 1, time.Now())
	reg.Turnover(out, costs{Unit: accounting.Unit{AccountingCurrencyID: id.New()}})
	require.NoError(t, out.Err())

	type costRecord struct {
		information.RecordBase
		Code string           `db:"code" json:"code" register:"dimension"`
		Cost types.MinorUnits `db:"cost" json:"cost" register:"resource,currency=accounting"`
		accounting.Unit
	}
	info := information.New[costRecord](information.Definition{Key: "prices", Label: "Prices", Table: "reg_prices", Mode: information.Independent, Periodicity: information.NonPeriodic})
	require.Equal(t, []string{"code"}, info.Schema().KeyColumns())
	require.Equal(t, []string{"cost", "accounting_currency_id"}, info.Schema().ResourceColumns())
	require.ErrorContains(t, info.Set(t.Context(), costRecord{Code: "a"}), "валют")
}

func TestRejectInvalidAccountingDeclarations(t *testing.T) {
	t.Parallel()
	type missing struct {
		entity.MovementBase
		Amount types.MinorUnits `db:"amount" json:"amount" register:"resource,currency=accounting"`
	}
	type unused struct {
		entity.MovementBase
		accounting.Unit
		Qty types.Quantity `db:"qty" json:"qty" register:"resource"`
	}
	type duplicate struct {
		entity.MovementBase
		accounting.Unit
		CurrencyID id.ID            `db:"accounting_currency_id" json:"currencyId" register:"dimension" meta:"ref:currency"`
		Amount     types.MinorUnits `db:"amount" json:"amount" register:"resource,currency=accounting"`
	}
	type mixed struct {
		entity.MovementBase
		accounting.Unit
		Amount types.MinorUnits `db:"amount" json:"amount" register:"resource,currency=amount,currency=accounting"`
	}
	for _, tc := range []struct {
		model   reflect.Type
		problem string
	}{
		{reflect.TypeFor[missing](), "requires an embedded accounting.Unit"},
		{reflect.TypeFor[unused](), "requires a resource"},
		{reflect.TypeFor[duplicate](), "accounting_currency_id"},
		{reflect.TypeFor[mixed](), "repeated option currency"},
	} {
		_, err := accumulation.NewSchema(accumulation.Definition{Key: "invalid", Label: "Invalid", Table: "reg_invalid", Kind: accumulation.Balances}, tc.model)
		require.ErrorContains(t, err, tc.problem)
	}
	type record struct {
		information.RecordBase
		Cost types.MinorUnits `db:"cost" json:"cost" register:"resource,currency=accounting"`
	}
	_, err := information.NewSchema(information.Definition{Key: "prices", Label: "Prices", Table: "reg_prices", Mode: information.Independent, Periodicity: information.Day}, reflect.TypeFor[record]())
	require.ErrorContains(t, err, "requires an embedded accounting.Unit")
}
