//go:build integration

package crypto_repo

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/crypto/infrastructure/storage/postgres/cryptoschema"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

// The processing worker's database role (deployments/postgres) must not
// write users, merchant keys, withdrawal addresses, tokens or signing jobs,
// must not read auth_* tables, and may change withdrawal documents only in
// their status and settlement columns (P001 S5, I1).
func TestWorkerDatabaseRoleDeniesWhatTheWorkerMustNotTouch(t *testing.T) {
	dsn := os.Getenv("METAPUS_TEST_ADMIN_DSN")
	if dsn == "" {
		t.Skip("METAPUS_TEST_ADMIN_DSN is required")
	}
	ctx := t.Context()
	admin, err := pgx.Connect(ctx, dsn)
	require.NoError(t, err)
	suffix := id.Compact(id.New())
	database, role := "worker_role_"+suffix, "worker_role_"+suffix
	_, err = admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{database}.Sanitize())
	require.NoError(t, err)
	_, err = admin.Exec(ctx, "CREATE ROLE "+pgx.Identifier{role}.Sanitize()+" LOGIN PASSWORD 'worker-test'")
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), "DROP DATABASE "+pgx.Identifier{database}.Sanitize()+" WITH (FORCE)")
		_, _ = admin.Exec(context.Background(), "DROP ROLE "+pgx.Identifier{role}.Sanitize())
		_ = admin.Close(context.Background())
	})
	address, err := url.Parse(dsn)
	require.NoError(t, err)
	address.Path = "/" + database
	_, err = sdktest.Migrate(address.String(), cryptoschema.Migration())
	require.NoError(t, err)

	_, file, _, _ := runtime.Caller(0)
	script, err := os.ReadFile(filepath.Join(filepath.Dir(file), "../../../../../../deployments/postgres/worker-role-tenant.sql"))
	require.NoError(t, err)
	owner, err := pgx.Connect(ctx, address.String())
	require.NoError(t, err)
	defer func() { _ = owner.Close(context.Background()) }()
	_, err = owner.Exec(ctx, strings.ReplaceAll(string(script), "metapus_worker", role))
	require.NoError(t, err)

	address.User = url.UserPassword(role, "worker-test")
	worker, err := pgx.Connect(ctx, address.String())
	require.NoError(t, err)
	defer func() { _ = worker.Close(context.Background()) }()

	denied := []string{
		"SELECT count(*) FROM auth_users",
		"SELECT count(*) FROM sys_merchant_users",
		"SELECT count(*) FROM cat_merchant_api_keys",
		"SELECT count(*) FROM sys_automation_accounts",
		"DELETE FROM sys_merchant_users",
		"DELETE FROM reg_withdrawal_addresses",
		"UPDATE reg_treasury_withdrawal_addresses SET address = address",
		"UPDATE cat_tokens SET contract_address = contract_address",
		"UPDATE cat_blockchain_networks SET is_active = true",
		"UPDATE cat_merchants SET version = version",
		"DELETE FROM reg_money_movement_signing_jobs",
		"UPDATE doc_withdrawal_requests SET amount = amount",
		"UPDATE doc_withdrawal_requests SET dest_address = dest_address",
		"UPDATE doc_withdrawal_requests SET merchant_id = merchant_id",
		"UPDATE doc_treasury_withdrawals SET dest_address = dest_address",
		"DELETE FROM doc_withdrawal_requests",
		"UPDATE cat_blockchain_networks SET confirmations_needed = confirmations_needed",
		"UPDATE cat_merchants SET name = name",
		"DELETE FROM goose_db_version_platform",
		"DELETE FROM goose_db_version_crypto",
	}
	for _, statement := range denied {
		_, err := worker.Exec(ctx, statement)
		var pgErr *pgconn.PgError
		require.True(t, errors.As(err, &pgErr) && pgErr.Code == "42501", "%s: want permission denied, got %v", statement, err)
	}
	allowed := []string{
		"SELECT count(*) FROM cat_tokens",
		"SELECT count(*) FROM reg_withdrawal_addresses",
		"UPDATE cat_tokens SET financial_identity_locked = true WHERE false",
		"UPDATE doc_withdrawal_requests SET status = status, version = version WHERE false",
		"UPDATE doc_treasury_withdrawals SET tx_hash = tx_hash, settlement_status = settlement_status WHERE false",
		"DELETE FROM sys_outbox WHERE false",
		// Row locks posting and webhook delivery take.
		"SELECT 1 FROM cat_blockchain_networks FOR SHARE",
		"SELECT 1 FROM cat_merchants FOR UPDATE SKIP LOCKED",
		"SELECT count(*) FROM goose_db_version_crypto",
	}
	for _, statement := range allowed {
		_, err := worker.Exec(ctx, statement)
		require.NoError(t, err, statement)
	}
}
