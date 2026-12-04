// Package settlement_parties_repo reads settlement references in the document transaction.
package settlement_parties_repo

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
)

// Reader implements the settlement reference port.
type Reader struct{}

// DefaultOrganizations reads up to two active defaults, enough to distinguish
// a missing, unique or ambiguous choice.
func (Reader) DefaultOrganizations(ctx context.Context) ([]id.ID, error) {
	querier := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	rows, err := querier.Query(ctx, `
		SELECT id FROM cat_organizations
		WHERE is_default AND NOT deletion_mark AND _deleted_at IS NULL
		ORDER BY id LIMIT 2 FOR SHARE
	`)
	if err != nil {
		return nil, fmt.Errorf("read default organizations: %w", err)
	}
	organizations, err := pgx.CollectRows(rows, pgx.RowTo[id.ID])
	if err != nil {
		return nil, fmt.Errorf("read default organizations: %w", err)
	}
	return organizations, nil
}

// HasActiveOrganization reports whether the given organization can be used.
func (Reader) HasActiveOrganization(ctx context.Context, organization id.ID) (bool, error) {
	querier := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	var selected id.ID
	err := querier.QueryRow(ctx, `
		SELECT id FROM cat_organizations WHERE id = $1 AND NOT deletion_mark AND _deleted_at IS NULL FOR SHARE
	`, organization).Scan(&selected)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read settlement organization: %w", err)
	}
	return true, nil
}

// ActiveContract returns nil when the contract is missing or marked for deletion.
func (Reader) ActiveContract(ctx context.Context, contractID id.ID) (*settlement_parties.Contract, error) {
	querier := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	var contract settlement_parties.Contract
	err := querier.QueryRow(ctx, `
		SELECT counterparty_id, currency_id, type FROM cat_contracts
		WHERE id = $1 AND NOT deletion_mark AND _deleted_at IS NULL FOR SHARE
	`, contractID).Scan(&contract.CounterpartyID, &contract.CurrencyID, &contract.Kind)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read settlement contract: %w", err)
	}
	return &contract, nil
}

var _ settlement_parties.Reader = Reader{}
