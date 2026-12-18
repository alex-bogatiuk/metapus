package accumulation

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain"
)

type spyRefResolver struct {
	requested []domain.RefResolveRequest
	results   map[domain.RefResolveRequest]domain.RefResolveResult
}

func (s *spyRefResolver) ResolveRefs(_ context.Context, reqs []domain.RefResolveRequest) ([]domain.RefResolveResult, error) {
	s.requested = append(s.requested, reqs...)
	out := make([]domain.RefResolveResult, 0, len(reqs))
	for _, req := range reqs {
		if res, ok := s.results[req]; ok {
			out = append(out, res)
		}
	}
	return out, nil
}

func TestShortageErrorOmitsHiddenDimensions(t *testing.T) {
	t.Parallel()
	type movement struct {
		entity.MovementBase
		WarehouseID id.ID            `db:"warehouse_id" json:"warehouseId" meta:"label:Склад,ref:warehouse" register:"dimension"`
		Lot         string           `db:"lot" json:"lot" meta:"label:Партия,option:lots" register:"dimension"`
		CurrencyID  id.ID            `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency" register:"dimension"`
		Amount      types.MinorUnits `db:"amount" json:"amount" meta:"label:Сумма" register:"resource,currency=currency_id"`
	}
	reg := New[movement](Definition{
		Key:         "stock_cost",
		Label:       "Стоимость запасов",
		Table:       "reg_stock_cost",
		Kind:        Balances,
		NonNegative: true,
	})
	warehouseID := id.New()
	currencyID := id.New()
	dp := 2
	resolver := &spyRefResolver{
		results: map[domain.RefResolveRequest]domain.RefResolveResult{
			{RefType: "warehouse", RefID: warehouseID}: {RefType: "warehouse", RefID: warehouseID, Presentation: "Основной"},
			{RefType: "currency", RefID: currencyID}:   {RefType: "currency", RefID: currencyID, Presentation: "RUB", CurrencyCode: "RUB", DecimalPlaces: &dp},
		},
	}
	plan := &controlPlan{schema: reg.Schema(), names: resolver}
	comb := &combination{
		dimensions: []any{warehouseID, "SECRET-LOT", currencyID},
		old:        []int64{0},
		new:        []int64{-500},
	}
	found := []shortage{{plan: plan, combination: comb, resource: 0, after: -200}}

	t.Run("hides option-disabled dimension", func(t *testing.T) {
		resolver.requested = nil
		ctx := security.WithHiddenFields(t.Context(), []security.HiddenField{
			{Entity: "stock_cost", Column: "lot"},
		})
		err := shortageError(ctx, found)
		appErr, ok := apperror.AsAppError(err)
		require.True(t, ok)
		require.Equal(t, CodeInsufficientBalance, appErr.Code)
		require.NotContains(t, appErr.Message, "Партия")
		require.NotContains(t, appErr.Message, "SECRET-LOT")
		require.Contains(t, appErr.Message, "Склад «Основной»")
		require.Contains(t, appErr.Message, "2.00 RUB")

		shortages := appErr.Details["shortages"].([]Shortage)
		require.Len(t, shortages, 1)
		require.Equal(t, []DimensionValue{
			{Label: "Склад", Value: "Основной"},
			{Label: "Валюта", Value: "RUB"},
		}, shortages[0].Dimensions)
	})

	t.Run("handles all dimensions hidden while keeping amount currency formatting", func(t *testing.T) {
		resolver.requested = nil
		ctx := security.WithHiddenFields(t.Context(), []security.HiddenField{
			{Entity: "stock_cost", Column: "warehouse_id"},
			{Entity: "stock_cost", Column: "lot"},
			{Entity: "stock_cost", Column: "currency_id"},
		})
		err := shortageError(ctx, found)
		appErr, ok := apperror.AsAppError(err)
		require.True(t, ok)
		require.NotContains(t, appErr.Message, "Основной")
		require.NotContains(t, appErr.Message, "SECRET-LOT")
		require.Contains(t, appErr.Message, "«Стоимость запасов»: Сумма — ")
		require.Contains(t, appErr.Message, "2.00 RUB")

		// Warehouse must not be resolved when hidden; currency is resolved only for formatting.
		require.Equal(t, []domain.RefResolveRequest{{RefType: "currency", RefID: currencyID}}, resolver.requested)
		shortages := appErr.Details["shortages"].([]Shortage)
		require.Empty(t, shortages[0].Dimensions)
	})
}
