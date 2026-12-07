// Package price_type_repo implements trade's price type checks in PostgreSQL.
package price_type_repo

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/price_type"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
)

type Reader struct{}

func (Reader) Get(ctx context.Context, priceTypeID id.ID) (price_type.Info, error) {
	var info price_type.Info
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
		SELECT id, name, currency_id, deletion_mark FROM cat_price_types WHERE id = $1 FOR SHARE`, priceTypeID).
		Scan(&info.ID, &info.Name, &info.CurrencyID, &info.DeletionMark)
	if errors.Is(err, pgx.ErrNoRows) {
		return info, apperror.NewBusinessRule(price_type.CodeUnknown, "Вид цен не найден")
	}
	if err != nil {
		return info, fmt.Errorf("read price type: %w", err)
	}
	return info, nil
}

func (Reader) Main(ctx context.Context, currencyID id.ID) (price_type.Info, bool, error) {
	var info price_type.Info
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
		SELECT id, name, currency_id, deletion_mark FROM cat_price_types
		WHERE currency_id = $1 AND is_main AND NOT deletion_mark AND _deleted_at IS NULL`, currencyID).
		Scan(&info.ID, &info.Name, &info.CurrencyID, &info.DeletionMark)
	if errors.Is(err, pgx.ErrNoRows) {
		return info, false, nil
	}
	if err != nil {
		return info, false, fmt.Errorf("read main price type: %w", err)
	}
	return info, true, nil
}

func (Reader) Currency(ctx context.Context, priceTypeID id.ID) (id.ID, bool, error) {
	var currencyID id.ID
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
		SELECT currency_id FROM cat_price_types WHERE id = $1`, priceTypeID).Scan(&currencyID)
	if errors.Is(err, pgx.ErrNoRows) {
		return currencyID, false, nil
	}
	if err != nil {
		return currencyID, false, fmt.Errorf("read price type currency: %w", err)
	}
	return currencyID, true, nil
}

func (Reader) Lock(ctx context.Context, priceTypeID id.ID) (id.ID, bool, error) {
	var currencyID id.ID
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
		SELECT currency_id FROM cat_price_types WHERE id = $1 FOR UPDATE`, priceTypeID).Scan(&currencyID)
	if errors.Is(err, pgx.ErrNoRows) {
		return currencyID, false, nil
	}
	if err != nil {
		return currencyID, false, fmt.Errorf("lock price type: %w", err)
	}
	return currencyID, true, nil
}

func (Reader) Referenced(ctx context.Context, priceTypeID id.ID) (bool, error) {
	var used bool
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM doc_price_settings WHERE price_type_id = $1)
		    OR EXISTS (SELECT 1 FROM doc_customer_orders WHERE price_type_id = $1)
		    OR EXISTS (SELECT 1 FROM cat_contracts__trade WHERE price_type_id = $1)
		    OR EXISTS (SELECT 1 FROM reg_item_prices WHERE price_type_id = $1)`, priceTypeID).Scan(&used)
	if err != nil {
		return false, fmt.Errorf("check price type references: %w", err)
	}
	return used, nil
}

func (Reader) LockMain(ctx context.Context, currencyID id.ID) error {
	_, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Exec(ctx, `
		SELECT pg_advisory_xact_lock(hashtext('trade_main_price_type:' || $1::uuid::text))`, currencyID)
	if err != nil {
		return fmt.Errorf("lock main price type: %w", err)
	}
	return nil
}

func (Reader) ClearMain(ctx context.Context, currencyID, except id.ID) error {
	_, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Exec(ctx, `
		UPDATE cat_price_types SET is_main = FALSE, version = version + 1
		WHERE currency_id = $1 AND id <> $2 AND is_main AND NOT deletion_mark AND _deleted_at IS NULL`, currencyID, except)
	if err != nil {
		return fmt.Errorf("clear previous main price type: %w", err)
	}
	return nil
}

var _ price_type.Reader = Reader{}
