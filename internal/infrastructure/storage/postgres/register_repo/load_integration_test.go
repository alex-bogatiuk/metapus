//go:build integration

package register_repo_test

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/registerimport"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/migration"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/register_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
)

type priceOffer struct {
	information.RecordBase
	SupplierID id.ID            `db:"supplier_id" json:"supplierId" meta:"label:Поставщик,ref:counterparty" register:"dimension"`
	Article    string           `db:"article" json:"article" meta:"label:Артикул" register:"dimension"`
	Price      types.MinorUnits `db:"price" json:"price" meta:"label:Цена" register:"resource,currency=currency_id"`
	CurrencyID id.ID            `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency" register:"resource"`
	Stock      types.Quantity   `db:"stock" json:"stock" meta:"label:Остаток" register:"resource"`
	ActualOn   types.Date       `db:"actual_on" json:"actualOn" meta:"label:Дата" register:"resource"`
}

func offers(records ...priceOffer) iter.Seq2[priceOffer, error] {
	return func(yield func(priceOffer, error) bool) {
		for _, r := range records {
			if !yield(r, nil) {
				return
			}
		}
	}
}

// Load adds and updates, Replace also removes what the scope no longer has,
// each inside the caller's transaction and only within the scope.
func TestInformationRegisterBulkWrite(t *testing.T) {
	tenant := testsupport.NewSecurityTenants(t)[0]
	ctx := tenant.Context(appctx.UserContext{UserID: id.New().String(), IsAdmin: true})
	register := information.New[priceOffer](information.Definition{
		Key: "test_offers", Label: "Предложения (тест)", Table: "reg_test_offers", Periodicity: information.NonPeriodic, Mode: information.Independent,
	})
	_, err := tenant.Pool.Exec(ctx, migration.InformationDDL(register.Schema()))
	require.NoError(t, err)
	register.Bind(register_repo.NewInformationStore())

	first, second, currency := id.New(), id.New(), id.New()
	day, err := types.ParseDate("2026-12-23")
	require.NoError(t, err)
	offer := func(supplier id.ID, article string, price int64) priceOffer {
		return priceOffer{SupplierID: supplier, Article: article, Price: types.MinorUnits(price), CurrencyID: currency, Stock: types.Quantity(30000), ActualOn: day}
	}
	stored := func(supplier id.ID) map[string]int64 {
		rows, err := register.Records(ctx, information.Filter{"supplier_id": supplier}, day.Start(time.UTC), day.Start(time.UTC))
		require.NoError(t, err)
		prices := map[string]int64{}
		for _, r := range rows {
			require.Equal(t, day, r.ActualOn)
			require.Equal(t, types.Quantity(30000), r.Stock)
			prices[r.Article] = int64(r.Price)
		}
		return prices
	}
	write := func(fn func(ctx context.Context) (information.LoadResult, error)) (result information.LoadResult, err error) {
		err = tenant.Tx.RunInTransaction(ctx, func(ctx context.Context) error {
			result, err = fn(ctx)
			return err
		})
		return result, err
	}

	result, err := write(func(ctx context.Context) (information.LoadResult, error) {
		if _, err := register.Load(ctx, offers(offer(second, "B", 700))); err != nil {
			return information.LoadResult{}, err
		}
		return register.Load(ctx, offers(offer(first, "A", 100), offer(first, "B", 200))) // twice in one transaction
	})
	require.NoError(t, err)
	require.Equal(t, information.LoadResult{Written: 2}, result)

	scope := information.Filter{"supplier_id": first}
	result, err = write(func(ctx context.Context) (information.LoadResult, error) {
		return register.Replace(ctx, scope, offers(offer(first, "A", 150), offer(first, "C", 300)))
	})
	require.NoError(t, err)
	require.Equal(t, information.LoadResult{Written: 2, Deleted: 1}, result)
	require.Equal(t, map[string]int64{"A": 150, "C": 300}, stored(first))
	require.Equal(t, map[string]int64{"B": 700}, stored(second), "another supplier keeps its offers")

	broken := errors.New("broken source")
	for name, tc := range map[string]struct {
		scope   information.Filter
		records iter.Seq2[priceOffer, error]
		message string
	}{
		"outside the scope": {scope, offers(offer(second, "A", 1)), "вне области замещения"},
		"repeated key":      {scope, offers(offer(first, "A", 1), offer(first, "A", 2)), "Ключ записи повторяется"},
		"empty dimension":   {scope, offers(offer(first, "", 1)), "Артикул"},
		"resource scope":    {information.Filter{"price": 1}, offers(), "price"},
		"no scope":          {nil, offers(), "scope"},
		"failing source": {scope, func(yield func(priceOffer, error) bool) {
			_ = yield(offer(first, "Z", 1), nil) && yield(priceOffer{}, broken)
		}, broken.Error()},
	} {
		_, err := write(func(ctx context.Context) (information.LoadResult, error) {
			return register.Replace(ctx, tc.scope, tc.records)
		})
		require.ErrorContains(t, err, tc.message, name)
	}
	require.Equal(t, map[string]int64{"A": 150, "C": 300}, stored(first), "a refused load changes nothing")

	many := make([]priceOffer, registerimport.BatchSize+5)
	for i := range many {
		many[i] = offer(first, fmt.Sprintf("N%d", i), int64(i+1))
	}
	result, err = write(func(ctx context.Context) (information.LoadResult, error) {
		return register.Replace(ctx, scope, offers(slices.Clone(many)...))
	})
	require.NoError(t, err)
	require.Equal(t, information.LoadResult{Written: int64(len(many)), Deleted: 2}, result)

	_, err = register.Load(ctx, offers(offer(first, "A", 1)))
	require.ErrorContains(t, err, "transaction")
}
