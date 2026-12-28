// Package price_type_repo implements trade's price type checks in PostgreSQL.
package price_type_repo

import (
	"context"
	"errors"
	"fmt"

	"github.com/Masterminds/squirrel"
	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/price_type"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres/catalog_repo"
)

// Reader implements price_type.Reader: reads hold the row FOR SHARE.
type Reader struct{ ReadOnly bool }

// A preview runs in a read-only transaction. Document writes lock their terms.
func (r Reader) lockClause() string {
	if r.ReadOnly {
		return ""
	}
	return " FOR SHARE"
}

// Writer implements price_type.Writer for the catalog's write hook.
type Writer struct{}

// LockReads takes the shared catalog lock of price types for a batch reader.
func (Reader) LockReads(ctx context.Context) error {
	return catalog_repo.LockCatalogShared(ctx, price_type.Definition)
}

// LockWrites takes the exclusive catalog lock of price types.
func (Writer) LockWrites(ctx context.Context) error {
	return catalog_repo.LockCatalog(ctx, price_type.Definition)
}

func (r Reader) Get(ctx context.Context, priceTypeID id.ID) (price_type.Info, error) {
	var info price_type.Info
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
		SELECT id, name, currency_id, deletion_mark, without_vat, base_price_type_id, markup, rounding_step FROM cat_price_types WHERE id = $1`+r.lockClause(), priceTypeID).
		Scan(&info.ID, &info.Name, &info.CurrencyID, &info.DeletionMark, &info.WithoutVAT, &info.BasePriceTypeID, &info.Markup, &info.RoundingStep)
	if errors.Is(err, pgx.ErrNoRows) {
		return info, apperror.NewBusinessRule(price_type.CodeUnknown, "Вид цен не найден")
	}
	if err != nil {
		return info, fmt.Errorf("read price type: %w", err)
	}
	return info, nil
}

func (r Reader) Main(ctx context.Context, currencyID id.ID) (price_type.Info, bool, error) {
	var info price_type.Info
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
		SELECT id, name, currency_id, deletion_mark, without_vat, base_price_type_id, markup, rounding_step FROM cat_price_types
		WHERE currency_id = $1 AND is_main AND NOT deletion_mark`+r.lockClause(), currencyID).
		Scan(&info.ID, &info.Name, &info.CurrencyID, &info.DeletionMark, &info.WithoutVAT, &info.BasePriceTypeID, &info.Markup, &info.RoundingStep)
	if errors.Is(err, pgx.ErrNoRows) {
		return info, false, nil
	}
	if err != nil {
		return info, false, fmt.Errorf("read main price type: %w", err)
	}
	return info, true, nil
}

func (Writer) Lock(ctx context.Context, priceTypeID id.ID) (price_type.Info, bool, error) {
	stored := price_type.Info{ID: priceTypeID}
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
		SELECT currency_id, without_vat, base_price_type_id FROM cat_price_types WHERE id = $1 FOR UPDATE`, priceTypeID).Scan(&stored.CurrencyID, &stored.WithoutVAT, &stored.BasePriceTypeID)
	if errors.Is(err, pgx.ErrNoRows) {
		return stored, false, nil
	}
	if err != nil {
		return stored, false, fmt.Errorf("lock price type: %w", err)
	}
	return stored, true, nil
}

func (Writer) Referenced(ctx context.Context, priceTypeID id.ID) (bool, error) {
	var used bool
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM doc_price_settings WHERE price_type_id = $1)
		    OR EXISTS (SELECT 1 FROM cat_price_types WHERE base_price_type_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_customer_orders WHERE price_type_id = $1)
		    OR EXISTS (SELECT 1 FROM cat_contracts__trade WHERE price_type_id = $1)
		    OR EXISTS (SELECT 1 FROM reg_item_prices WHERE price_type_id = $1)`, priceTypeID).Scan(&used)
	if err != nil {
		return false, fmt.Errorf("check price type references: %w", err)
	}
	return used, nil
}

// ClearMain takes the main mark off the other price type of the currency.
func (Writer) ClearMain(ctx context.Context, currencyID, except id.ID) error {
	return catalog_repo.ClearFlag(ctx, price_type.Definition, "is_main",
		squirrel.And{squirrel.Eq{"currency_id": currencyID}, squirrel.NotEq{"id": except}})
}

var _ price_type.Reader = Reader{}
var _ price_type.Writer = Writer{}

func (Writer) Get(ctx context.Context, key id.ID) (price_type.Info, error) {
	return Reader{ReadOnly: true}.Get(ctx, key)
}

func (Writer) HasSettings(ctx context.Context, key id.ID) (bool, error) {
	var found bool
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM doc_price_settings WHERE price_type_id=$1)`, key).Scan(&found)
	if err != nil {
		return false, fmt.Errorf("read price settings: %w", err)
	}
	return found, nil
}
