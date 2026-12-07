// Package contract_trade_repo reads the trade extension of platform contracts.
package contract_trade_repo

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/contract_trade"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
)

// Reader implements contract_trade.Reader over cat_contracts__trade.
type Reader struct{}

var _ contract_trade.Reader = Reader{}

func (Reader) ContractPriceType(ctx context.Context, contractID id.ID) (*id.ID, error) {
	var priceTypeID *id.ID
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `
		SELECT price_type_id FROM cat_contracts__trade WHERE id = $1`, contractID).Scan(&priceTypeID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read contract price type: %w", err)
	}
	return priceTypeID, nil
}
