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
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
)

func TestCurrenciesKeepDifferentAssetsSeparateAndSharesCountInvoices(t *testing.T) {
	dsn := os.Getenv("METAPUS_TEST_DATABASE_DSN")
	if dsn == "" {
		t.Skip("METAPUS_TEST_DATABASE_DSN is not set")
	}
	pool, err := pgxpool.New(t.Context(), dsn)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	manager := sdktest.NewTxManager(pool)
	ctx := txtest.WithTxManager(t.Context(), manager)
	rollback := errors.New("rollback currencies fixture")
	err = manager.RunInTransaction(ctx, func(ctx context.Context) error {
		q := manager.GetQuerier(ctx)
		merchantID := id.New()
		_, err := q.Exec(ctx, `INSERT INTO cat_merchants(id,code,name) VALUES($1,$1::uuid::text,'Currencies test')`, merchantID)
		require.NoError(t, err)
		totals := map[string]string{}
		for i, amount := range []string{"1", "1000000000000000001"} {
			networkID, tokenID, invoiceID := id.New(), id.New(), id.New()
			_, err = q.Exec(ctx, `INSERT INTO cat_blockchain_networks(id,code,name,chain_family,network_identifier,native_token_symbol,native_decimals)
			 VALUES($1,$1::uuid::text,'Currencies network','evm',$1::uuid::text,'ETH',18)`, networkID)
			require.NoError(t, err)
			_, err = q.Exec(ctx, `INSERT INTO cat_tokens(id,code,name,network_id,symbol,decimal_places,token_standard)
			 VALUES($1,$1::uuid::text,'Currencies token',$2,'ETH',$3,'native')`, tokenID, networkID, []int{6, 18}[i])
			require.NoError(t, err)
			_, err = q.Exec(ctx, `INSERT INTO doc_crypto_invoices(id,public_ref,number,date,merchant_id,token_id,expected_amount,received_amount,status,expires_at)
			 VALUES($1,$2,$1::uuid::text,NOW(),$3,$4,$5,$5,$6,NOW()+INTERVAL '1 hour')`, invoiceID, "ci_"+id.Compact(invoiceID), merchantID, tokenID, amount, []string{"confirmed", "completed"}[i])
			require.NoError(t, err)
			totals[tokenID.String()] = amount
		}
		ctx = merchant.WithPortalScope(ctx, merchant.PortalScope{MerchantIDs: []id.ID{merchantID}})
		repo := NewDashboardRepo()
		currencies, err := repo.GetCurrencies(ctx, &merchantID)
		require.NoError(t, err)
		matched := 0
		for _, currency := range currencies {
			if amount, exists := totals[currency.TokenID]; exists {
				matched++
				require.Equal(t, amount, currency.TotalMinor)
				require.Equal(t, "50.00", currency.InvoiceSharePct, "raw amount must not affect the invoice share")
			}
		}
		require.Equal(t, 2, matched)
		otherMerchant := id.New()
		unauthorized, err := repo.GetCurrencies(ctx, &otherMerchant)
		require.NoError(t, err)
		require.NotEmpty(t, unauthorized)
		for _, currency := range unauthorized {
			require.Zero(t, currency.Count)
			require.Equal(t, "0", currency.TotalMinor)
		}
		return rollback
	})
	require.ErrorIs(t, err, rollback)
}
