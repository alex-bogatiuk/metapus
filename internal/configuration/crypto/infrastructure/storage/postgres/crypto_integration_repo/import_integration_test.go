//go:build integration

package crypto_integration_repo

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/configuration/crypto/domain/crypto"
	"github.com/alex-bogatiuk/metapus/internal/configuration/crypto/infrastructure/blockchain/chainconfig"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
)

func rpcImportInput(t *testing.T, ctx context.Context, db *pgxpool.Pool) (id.ID, *chainconfig.File, map[string]ImportBinding) {
	t.Helper()
	var networkID id.ID
	var code string
	require.NoError(t, db.QueryRow(ctx, `SELECT id,code FROM cat_blockchain_networks WHERE chain_family='evm' AND rpc_config_source='file' ORDER BY code LIMIT 1`).Scan(&networkID, &code))
	cfg := &chainconfig.File{Networks: map[string]chainconfig.Network{
		code: {Roles: map[chainconfig.Role][]chainconfig.Endpoint{
			chainconfig.RoleRPC: {
				{ProviderID: "alchemy", URL: "https://eth-sepolia.g.alchemy.com/v2/import-test-key"},
				{ProviderID: "publicnode", URL: "https://ethereum-sepolia-rpc.publicnode.com", Priority: 20},
			},
		}},
	}}
	bindings := map[string]ImportBinding{
		code + "/rpc/alchemy": {ExternalAccountRef: "alchemy-account-a", Name: "Alchemy A", PoolCode: "ALCHEMY"},
	}
	return networkID, cfg, bindings
}

func TestImportIsAtomicAndRepeatable(t *testing.T) {
	t.Setenv("AUTOMATION_ENCRYPTION_KEY", "0123456789abcdef0123456789abcdef")
	ctx, db := fixtureDB(t)
	tm := postgres.MustGetTxManager(ctx)
	networkID, cfg, bindings := rpcImportInput(t, ctx, db)
	rollback := errors.New("dry-run")
	want := ImportReport{Accounts: 1, Pools: 1, Endpoints: 2, ActivatedNetworks: 1}
	err := tm.RunInTransaction(ctx, func(ctx context.Context) error {
		report, err := ImportConfiguration(ctx, cfg, bindings, true)
		require.NoError(t, err)
		require.Equal(t, want, report)
		return rollback
	})
	require.ErrorIs(t, err, rollback)
	assertRPCImportMadeNoChanges(t, ctx, db, networkID)
	require.NoError(t, tm.RunInTransaction(ctx, func(ctx context.Context) error {
		report, err := ImportConfiguration(ctx, cfg, bindings, true)
		require.NoError(t, err)
		require.Equal(t, want, report)
		encoded, err := json.Marshal(report)
		require.NoError(t, err)
		require.JSONEq(t, `{"accounts":1,"pools":1,"endpoints":2,"activatedNetworks":1}`, string(encoded))
		return nil
	}))
	require.NoError(t, tm.RunInTransaction(ctx, func(ctx context.Context) error {
		report, err := ImportConfiguration(ctx, cfg, bindings, true)
		require.Equal(t, ImportReport{}, report)
		return err
	}))
	var storedURL, source string
	require.NoError(t, db.QueryRow(ctx, `SELECT url FROM sys_crypto_rpc_endpoints WHERE network_id=$1 AND provider_id='alchemy'`, networkID).Scan(&storedURL))
	require.Equal(t, "https://eth-sepolia.g.alchemy.com/v2/", storedURL)
	require.NoError(t, db.QueryRow(ctx, `SELECT rpc_config_source FROM cat_blockchain_networks WHERE id=$1`, networkID).Scan(&source))
	require.Equal(t, "database", source)
	loaded, err := LoadRPCNetwork(ctx, crypto.NetworkRef{ID: networkID}, chainconfig.Network{})
	require.NoError(t, err)
	require.Len(t, loaded.Endpoints(chainconfig.RoleRPC), 2)
}

func TestImportRejectsUnusedBindings(t *testing.T) {
	t.Setenv("AUTOMATION_ENCRYPTION_KEY", "0123456789abcdef0123456789abcdef")
	ctx, db := fixtureDB(t)
	tm := postgres.MustGetTxManager(ctx)
	networkID, cfg, bindings := rpcImportInput(t, ctx, db)
	var code string
	for networkCode := range cfg.Networks {
		code = networkCode
	}
	tests := []struct {
		name string
		give string
	}{
		{name: "unknown target", give: "rateSource:X"},
		{name: "mistyped RPC target", give: code + "/rpc/alchmey"},
		{name: "keyless RPC target", give: code + "/rpc/publicnode"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bindings[tt.give] = ImportBinding{ExternalAccountRef: "unused-account", PoolCode: "UNUSED"}
			defer delete(bindings, tt.give)
			require.NoError(t, tm.RunInTransaction(ctx, func(ctx context.Context) error {
				report, err := ImportConfiguration(ctx, cfg, bindings, true)
				require.EqualError(t, err, "unused RPC mappings: "+tt.give)
				require.Equal(t, ImportReport{}, report)
				// Commit the transaction so an accidental write cannot be hidden by rollback.
				return nil
			}))
			assertRPCImportMadeNoChanges(t, ctx, db, networkID)
		})
	}
}

func assertRPCImportMadeNoChanges(t *testing.T, ctx context.Context, db *pgxpool.Pool, networkID id.ID) {
	t.Helper()
	var accounts, pools, endpoints, settings int
	var source string
	require.NoError(t, db.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM cat_integration_accounts),
		(SELECT count(*) FROM cat_integration_pools),
		(SELECT count(*) FROM sys_crypto_rpc_endpoints),
		(SELECT count(*) FROM sys_crypto_rpc_network_settings),
		rpc_config_source FROM cat_blockchain_networks WHERE id=$1`, networkID).Scan(&accounts, &pools, &endpoints, &settings, &source))
	require.Zero(t, accounts)
	require.Zero(t, pools)
	require.Zero(t, endpoints)
	require.Zero(t, settings)
	require.Equal(t, "file", source)
}
