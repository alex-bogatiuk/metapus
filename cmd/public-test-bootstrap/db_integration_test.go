//go:build integration

package main

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/configuration/crypto/content"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

func TestConfigureDBWritesAllNetworksAtomically(t *testing.T) {
	ctx := t.Context()
	db := sdktest.NewTenant(t, content.Crypto(content.Services{})).Pool
	_, err := db.Exec(ctx, `
		INSERT INTO cat_blockchain_networks
			(code, name, chain_family, network_identifier, native_token_symbol, native_decimals, is_active)
		VALUES ('TRON-NILE', 'TRON Nile', 'tron', 'nile', 'TRX', 6, FALSE);
		INSERT INTO cat_tokens
			(code, name, network_id, contract_address, symbol, decimal_places, token_standard)
		SELECT token.code, token.name, n.id, token.contract, token.symbol, 6, token.standard
		FROM cat_blockchain_networks n
		CROSS JOIN (VALUES
			('TRX-NILE', 'Nile TRX', '', 'TRX', 'native'),
			('USDT-TRC20', 'Nile USDT', 'TXYZopYRdj2D9XRtbG411XZZ3kM5VkAeBf', 'USDT', 'TRC-20')
		) token(code, name, contract, symbol, standard)
		WHERE n.code = 'TRON-NILE';
		INSERT INTO sys_crypto_network_policies (network_id)
		SELECT id FROM cat_blockchain_networks WHERE code IN ('TRON-NILE', 'ETHEREUM-SEPOLIA')
		ON CONFLICT (network_id) DO NOTHING;
		INSERT INTO auth_users (email, password_hash) VALUES ('admin@metapus.io', 'test');
		INSERT INTO cat_merchants (code, name) VALUES ('MERCHANT-001', 'Test Merchant');

		CREATE TABLE test_sweep_updates (
			token_code text PRIMARY KEY,
			transaction_id bigint NOT NULL DEFAULT txid_current(),
			isolation text NOT NULL DEFAULT current_setting('transaction_isolation'),
			statement_timeout text NOT NULL DEFAULT current_setting('statement_timeout')
		);
		CREATE FUNCTION test_record_sweep_update() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			INSERT INTO test_sweep_updates (token_code) VALUES (NEW.code);
			RETURN NEW;
		END;
		$$;
		CREATE TRIGGER test_sweep_update AFTER UPDATE OF sweep_threshold ON cat_tokens
			FOR EACH ROW EXECUTE FUNCTION test_record_sweep_update();
	`)
	require.NoError(t, err)

	stateDir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(stateDir, secretDirName), 0700))
	dsn, err := url.Parse(db.Config().ConnConfig.ConnString())
	require.NoError(t, err)
	params := dsn.Query()
	params.Set("statement_timeout", "7s")
	params.Set("default_transaction_isolation", "serializable")
	dsn.RawQuery = params.Encode()
	dsnFile := filepath.Join(stateDir, secretDirName, "tenant_database_url")
	require.NoError(t, os.WriteFile(dsnFile, []byte(dsn.String()), 0600))
	tenantID := id.New().String()
	for _, tt := range []struct {
		file    string
		network string
		wallets []derivedWallet
	}{
		{file: "wallets-tron.json", network: "tron_nile", wallets: initialNileWalletSpecs(321)},
		{file: "wallets-evm.json", network: "ethereum_sepolia", wallets: initialSepoliaWalletSpecs(321)},
	} {
		for i := range tt.wallets {
			tt.wallets[i].Address = fmt.Sprintf("0x%040x", i+1)
			if tt.network == "tron_nile" {
				tt.wallets[i].Address = fmt.Sprintf("T%033d", i+1)
			}
			tt.wallets[i].VaultKeyID = "test:" + tt.wallets[i].Code
		}
		set, err := json.Marshal(derivedWalletSet{
			TenantID: tenantID, Network: tt.network, AuthorizationKID: "test", Wallets: tt.wallets,
		})
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(stateDir, tt.file), set, 0600))
	}

	type networkState struct {
		active  bool
		sweep   int64
		wallets int
		pool    bool
		feeMode string
	}
	state := func(t *testing.T, network, token string) networkState {
		t.Helper()
		var got networkState
		require.NoError(t, db.QueryRow(ctx, `
			SELECT n.is_active, t.sweep_threshold,
			       (SELECT count(*) FROM cat_wallets w WHERE w.network_id = n.id AND w.is_active AND NOT w.deletion_mark),
			       EXISTS (SELECT 1 FROM sys_crypto_wallet_pool_policies p WHERE p.network_id = n.id),
			       p.fee_funding_mode
			FROM cat_blockchain_networks n
			JOIN cat_tokens t ON t.network_id = n.id AND t.code = $2
			JOIN sys_crypto_network_policies p ON p.network_id = n.id
			WHERE n.code = $1
		`, network, token).Scan(&got.active, &got.sweep, &got.wallets, &got.pool, &got.feeMode))
		return got
	}

	args := []string{"--state-dir", stateDir}
	t.Run("read-only session refuses the writes", func(t *testing.T) {
		before := state(t, "TRON-NILE", "USDT-TRC20")
		readOnly := *dsn
		readOnlyParams := readOnly.Query()
		readOnlyParams.Set("default_transaction_read_only", "on")
		readOnly.RawQuery = readOnlyParams.Encode()
		require.NoError(t, os.WriteFile(dsnFile, []byte(readOnly.String()), 0600))
		t.Cleanup(func() { require.NoError(t, os.WriteFile(dsnFile, []byte(dsn.String()), 0600)) })
		err := runConfigureDB(args)
		var pgErr *pgconn.PgError
		require.ErrorAs(t, err, &pgErr)
		require.Equal(t, "25006", pgErr.Code)
		require.Equal(t, before, state(t, "TRON-NILE", "USDT-TRC20"))
		var writes int
		require.NoError(t, db.QueryRow(ctx, "SELECT count(*) FROM test_sweep_updates").Scan(&writes))
		require.Zero(t, writes)
	})
	t.Run("rollback when Sepolia catalog lookup fails", func(t *testing.T) {
		before := state(t, "TRON-NILE", "USDT-TRC20")
		_, err := db.Exec(ctx, "UPDATE cat_tokens SET is_active = FALSE WHERE code = 'PYUSD-SEPOLIA'")
		require.NoError(t, err)
		err = runConfigureDB(args)
		require.ErrorIs(t, err, pgx.ErrNoRows)
		require.ErrorContains(t, err, "verify ETHEREUM-SEPOLIA catalog")
		require.Equal(t, before, state(t, "TRON-NILE", "USDT-TRC20"))
		var writes int
		require.NoError(t, db.QueryRow(ctx, "SELECT count(*) FROM test_sweep_updates").Scan(&writes))
		require.Zero(t, writes)
		_, err = db.Exec(ctx, "UPDATE cat_tokens SET is_active = TRUE WHERE code = 'PYUSD-SEPOLIA'")
		require.NoError(t, err)
	})
	t.Run("both networks commit with the same transaction settings", func(t *testing.T) {
		require.NoError(t, runConfigureDB(args))
		want := networkState{active: true, sweep: 1_000_000, wallets: 4, pool: true, feeMode: "jit"}
		require.Equal(t, want, state(t, "TRON-NILE", "USDT-TRC20"))
		require.Equal(t, want, state(t, "ETHEREUM-SEPOLIA", "PYUSD-SEPOLIA"))

		var writes, transactions int
		var isolations, timeouts, tokens []string
		require.NoError(t, db.QueryRow(ctx, `
			SELECT count(*), count(DISTINCT transaction_id),
			       array_agg(DISTINCT isolation), array_agg(DISTINCT statement_timeout), array_agg(token_code)
			FROM test_sweep_updates
		`).Scan(&writes, &transactions, &isolations, &timeouts, &tokens))
		require.Equal(t, 2, writes)
		require.Equal(t, 1, transactions)
		require.Equal(t, []string{"read committed"}, isolations)
		require.Equal(t, []string{"7s"}, timeouts)
		require.ElementsMatch(t, []string{"USDT-TRC20", "PYUSD-SEPOLIA"}, tokens)
	})
}
