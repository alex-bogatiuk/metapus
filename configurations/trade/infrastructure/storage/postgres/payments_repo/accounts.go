// Package payments_repo reads and locks money accounts in the document transaction.
package payments_repo

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/payments"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/settlement_parties_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
)

type Reader struct{ settlement_parties_repo.Reader }

func (Reader) ActiveAccount(ctx context.Context, account id.ID, bank bool) (*payments.Identity, error) {
	query := "SELECT owner_id,currency_id FROM cat_cash_desks WHERE id=$1 AND NOT deletion_mark FOR SHARE"
	if bank {
		query = "SELECT owner_id,currency_id FROM cat_bank_accounts WHERE id=$1 AND NOT deletion_mark FOR SHARE"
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
