// Package payments_repo reads and locks money accounts in the document transaction.
package payments_repo

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/bank_account"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/payments"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/settlement_parties_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres/catalog_repo"
)

type Reader struct{ settlement_parties_repo.Reader }

func (Reader) ActiveAccount(ctx context.Context, account id.ID, bank bool) (*payments.Identity, error) {
	query := "SELECT owner_id,currency_id FROM cat_cash_desks WHERE id=$1 AND NOT deletion_mark AND _deleted_at IS NULL FOR SHARE"
	if bank {
		query = "SELECT owner_id,currency_id FROM cat_bank_accounts WHERE id=$1 AND NOT deletion_mark AND _deleted_at IS NULL FOR SHARE"
	}
	var a payments.Identity
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, query, account).Scan(&a.Owner, &a.Currency)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read money account: %w", err)
	}
	return &a, nil
}

type BankAccounts struct {
	*catalog_repo.BaseCatalogRepo[*bank_account.BankAccount]
}

func accountError(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" && pg.ConstraintName == "ux_cat_bank_accounts_owner_bic_number" {
		return apperror.NewConflict("Счёт с таким БИК и номером уже есть у организации").WithDetail("field", "accountNumber").WithCause(err)
	}
	return err
}

func (r BankAccounts) Create(ctx context.Context, a *bank_account.BankAccount) error {
	return accountError(r.BaseCatalogRepo.Create(ctx, a))
}

func (r BankAccounts) Update(ctx context.Context, a *bank_account.BankAccount) error {
	return accountError(r.BaseCatalogRepo.Update(ctx, a))
}

func (r BankAccounts) SetDeletionMark(ctx context.Context, key id.ID, marked bool) error {
	return accountError(r.BaseCatalogRepo.SetDeletionMark(ctx, key, marked))
}
