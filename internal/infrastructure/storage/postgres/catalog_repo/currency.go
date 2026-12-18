package catalog_repo

import (
	"context"
	"fmt"
	"time"

	"github.com/Masterminds/squirrel"
	"github.com/georgysavva/scany/v2/pgxscan"
	"github.com/shopspring/decimal"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/catalogs/currency"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/exchange_rate"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

// CurrencyRepo implements currency.Repository.
type CurrencyRepo struct {
	*BaseCatalogRepo[*currency.Currency]
}

// NewCurrencyRepo creates a new currency repository.
// In Database-per-Tenant architecture, TxManager is obtained from context per-request.
func NewCurrencyRepo() *CurrencyRepo {
	return &CurrencyRepo{
		BaseCatalogRepo: NewCatalogRepoForDefinition[*currency.Currency](currency.Definition,
			postgres.ExtractDBColumns[currency.Currency](),
			func() *currency.Currency { return &currency.Currency{} }),
	}
}

// FindByISOCode retrieves currency by ISO code.
func (r *CurrencyRepo) FindByISOCode(ctx context.Context, isoCode string) (*currency.Currency, error) {
	q := r.BaseSelect(ctx).
		Where(squirrel.Eq{"iso_code": isoCode}).
		Where(squirrel.Eq{"deletion_mark": false}).
		Limit(1)

	sql, args, err := q.ToSql()
	if err != nil {
		return nil, fmt.Errorf("build query: %w", err)
	}

	var c currency.Currency
	querier := r.GetTxManager(ctx).GetQuerier(ctx)
	if err := pgxscan.Get(ctx, querier, &c, sql, args...); err != nil {
		if pgxscan.NotFound(err) {
			return nil, apperror.NewNotFound("currency", isoCode)
		}
		return nil, fmt.Errorf("find by iso code: %w", err)
	}

	return &c, nil
}

// UpdateExchangeRate updates the exchange rate for a currency.
func (r *CurrencyRepo) UpdateExchangeRate(ctx context.Context, currencyID id.ID, rate decimal.Decimal, date time.Time) error {
	q := r.Builder().
		Update(currency.Definition.Table).
		Set("exchange_rate", rate).
		Set("exchange_rate_date", date).
		Set("updated_at", time.Now()).
		Where(squirrel.Eq{"id": currencyID})

	sql, args, err := q.ToSql()
	if err != nil {
		return fmt.Errorf("build update: %w", err)
	}

	querier := r.GetTxManager(ctx).GetQuerier(ctx)
	_, err = querier.Exec(ctx, sql, args...)
	if err != nil {
		return fmt.Errorf("update exchange rate: %w", err)
	}

	return nil
}

func (r *CurrencyRepo) LockWrites(ctx context.Context) error {
	return LockCatalog(ctx, currency.Definition)
}

func (r *CurrencyRepo) ClearBase(ctx context.Context) error {
	q := r.Builder().
		Update(currency.Definition.Table).
		Set("is_base", false).
		Where(squirrel.Eq{"is_base": true})

	sql, args, err := q.ToSql()
	if err != nil {
		return fmt.Errorf("build query: %w", err)
	}

	querier := r.GetTxManager(ctx).GetQuerier(ctx)
	_, err = querier.Exec(ctx, sql, args...)
	if err != nil {
		return fmt.Errorf("clear base: %w", err)
	}

	return nil
}

// GetBaseCurrency retrieves the base (accounting) currency.
func (r *CurrencyRepo) GetBaseCurrency(ctx context.Context) (*currency.Currency, error) {
	q := r.BaseSelect(ctx).
		Where(squirrel.Eq{"is_base": true, "deletion_mark": false}).
		Limit(1)

	sql, args, err := q.ToSql()
	if err != nil {
		return nil, fmt.Errorf("build query: %w", err)
	}

	c := &currency.Currency{}
	querier := r.GetTxManager(ctx).GetQuerier(ctx)
	if err := pgxscan.Get(ctx, querier, c, sql, args...); err != nil {
		if pgxscan.NotFound(err) {
			return nil, apperror.NewNotFound("currency", "base")
		}
		return nil, fmt.Errorf("get base currency: %w", err)
	}

	return c, nil
}

// AccountingCurrency reads the tenant's current default for a new document.
// Reposting uses the document's saved currency instead.
func AccountingCurrency(ctx context.Context) (exchange_rate.CurrencyRef, error) {
	c, err := NewCurrencyRepo().GetBaseCurrency(ctx)
	if err != nil {
		return exchange_rate.CurrencyRef{}, err
	}
	if c.ISOCode == nil || *c.ISOCode == "" || c.IsFolder {
		return exchange_rate.CurrencyRef{}, apperror.NewValidation("Проверьте базовую валюту")
	}
	return exchange_rate.CurrencyRef{ID: c.ID, Name: c.Name, Code: *c.ISOCode, DecimalPlaces: c.DecimalPlaces}, nil
}
