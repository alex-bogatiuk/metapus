//go:build integration

package portal_repo

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/alex-bogatiuk/metapus/configurations/crypto/domain/catalogs/merchant"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest/txtest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

func TestPaymentLinksCarryThePrecisionOfTheirToken(t *testing.T) {
	dsn := os.Getenv("METAPUS_TEST_DATABASE_DSN")
	if dsn == "" {
		t.Skip("METAPUS_TEST_DATABASE_DSN is not set")
	}
	pool, err := pgxpool.New(t.Context(), dsn)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	manager := sdktest.NewTxManager(pool)
	ctx := txtest.WithTxManager(t.Context(), manager)
	rollback := errors.New("rollback payment links fixture")
	err = manager.RunInTransaction(ctx, func(ctx context.Context) error {
		q := manager.GetQuerier(ctx)
		repo := NewDashboardRepo()
		merchantID, networkID := id.New(), id.New()
		_, err := q.Exec(ctx, `INSERT INTO cat_merchants(id,code,name) VALUES($1,$1::uuid::text,'Payment links test')`, merchantID)
		require.NoError(t, err)
		_, err = q.Exec(ctx, `INSERT INTO cat_blockchain_networks(id,code,name,chain_family,network_identifier,native_token_symbol,native_decimals)
		 VALUES($1,$1::uuid::text,'Payment links network','evm',$1::uuid::text,'ETH',18)`, networkID)
		require.NoError(t, err)

		want := map[int]string{6: "50000000", 18: "50000000000000000001"}
		for decimalPlaces, raw := range want {
			tokenID, linkID := id.New(), id.New()
			_, err = q.Exec(ctx, `INSERT INTO cat_tokens(id,code,name,network_id,symbol,decimal_places,token_standard,contract_address)
			 VALUES($1,$1::uuid::text,'Payment links token',$2,'TKN'||$3::int,$3,'erc20',$1::uuid::text)`, tokenID, networkID, decimalPlaces)
			require.NoError(t, err)
			token, err := repo.GetWithdrawalTokenContext(ctx, tokenID)
			require.NoError(t, err)
			require.Equal(t, decimalPlaces, token.DecimalPlaces)
			amount, err := types.NewRawAmountFromString(raw)
			require.NoError(t, err)
			require.NoError(t, repo.CreatePaymentLink(ctx, linkID, merchantID, tokenID, amount, "", false, 1, 60, nil, "pl_"+id.Compact(linkID)))
		}

		ctx = merchant.WithPortalScope(ctx, merchant.PortalScope{MerchantIDs: []id.ID{merchantID}})
		items, total, err := repo.ListPaymentLinks(ctx, &merchantID, 20, 0)
		require.NoError(t, err)
		require.Equal(t, 2, total)
		got := map[int]string{}
		for _, item := range items {
			got[item.DecimalPlaces] = item.Amount
		}
		require.Equal(t, want, got)
		return rollback
	})
	require.ErrorIs(t, err, rollback)
}
