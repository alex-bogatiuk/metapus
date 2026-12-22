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
	"github.com/alex-bogatiuk/metapus/pkg/sdk/migration"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

// The processing worker's database role (deployments/postgres) must not
// write users, merchant keys, withdrawal addresses, tokens or signing jobs,
// must not read auth_* tables, and may change withdrawal documents only in
// their status and settlement columns (P001 S5, I1).
// roleConnection migrates a fresh database, applies script to a fresh
// login role in place of name and connects as that role.
func roleConnection(t *testing.T, script, name string) *pgx.Conn {
	t.Helper()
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

	return connectAsRole(t, address.String(), script, name, role)
}

// connectAsRole applies script to the database at dsn as its owner, for the
// login role role in place of name, and connects as that role.
func connectAsRole(t *testing.T, dsn, script, name, role string) *pgx.Conn {
	t.Helper()
	ctx := t.Context()
	address, err := url.Parse(dsn)
	require.NoError(t, err)
	_, file, _, _ := runtime.Caller(0)
	sql, err := os.ReadFile(filepath.Join(filepath.Dir(file), "../../../../../../deployments/postgres/"+script))
	require.NoError(t, err)
	owner, err := pgx.Connect(ctx, dsn)
	require.NoError(t, err)
	defer func() { _ = owner.Close(context.Background()) }()
	_, err = owner.Exec(ctx, strings.ReplaceAll(string(sql), name, role))
	require.NoError(t, err)

	address.User = url.UserPassword(role, "worker-test")
	worker, err := pgx.Connect(ctx, address.String())
	require.NoError(t, err)
	t.Cleanup(func() { _ = worker.Close(context.Background()) })

	return worker
}

func TestWorkerDatabaseRoleDeniesWhatTheWorkerMustNotTouch(t *testing.T) {
	ctx := t.Context()
	worker := roleConnection(t, "worker-role-tenant.sql", "metapus_worker")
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
		"UPDATE sys_event_log SET message = message",
		"DELETE FROM sys_event_log",
		"UPDATE sys_event_log_default SET message = message",
		"DELETE FROM sys_event_log_default",
		"SELECT changes FROM sys_event_log",
		"SELECT changes FROM sys_event_log_default",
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
		"INSERT INTO sys_event_log (category, event_type, message, details, changes) VALUES ('background', 'test', 'test', '{}', NULL)",
		"SELECT id, event_type, message, details FROM sys_event_log",
		// Row locks posting and webhook delivery take.
		"SELECT 1 FROM cat_blockchain_networks FOR SHARE",
		"SELECT 1 FROM cat_merchants FOR UPDATE SKIP LOCKED",
		"SELECT count(*) FROM goose_db_version_crypto",
		// Views AML planning reads (found on the P001 stand: the grant loop
		// skipped views).
		"SELECT count(*) FROM crypto_aml_pool_runtime",
		"SELECT count(*) FROM crypto_aml_batch_usage",
	}
	for _, statement := range allowed {
		_, err := worker.Exec(ctx, statement)
		require.NoError(t, err, statement)
	}
}

// The approval signer's role (P001 S5, I1) reads what intents are built
// from and writes only intents, approvals, the lease of signing jobs and the
// approval of a withdrawal: it cannot move money by editing a withdrawal,
// create a signing job or touch what the processing worker records.
func TestApprovalSignerDatabaseRoleWritesOnlyApprovals(t *testing.T) {
	ctx := t.Context()
	signer := roleConnection(t, "approval-signer-role-tenant.sql", "metapus_approval_signer")
	denied := []string{
		"SELECT count(*) FROM auth_users",
		"SELECT count(*) FROM sys_automation_accounts",
		"SELECT count(*) FROM cat_merchant_api_keys",
		"UPDATE doc_withdrawal_requests SET amount = amount",
		"UPDATE doc_withdrawal_requests SET dest_address = dest_address",
		"UPDATE doc_treasury_withdrawals SET dest_address = dest_address",
		"INSERT INTO reg_money_movement_signing_jobs (basis_type) VALUES ('x')",
		"UPDATE reg_money_movement_signing_jobs SET intent_payload = intent_payload",
		"UPDATE reg_money_movement_intents SET intent_jws = intent_jws",
		"DELETE FROM reg_money_movement_approvals",
		"DELETE FROM reg_money_movement_intents",
		"UPDATE reg_withdrawal_addresses SET address = address",
		"UPDATE cat_wallets SET address = address",
		"DELETE FROM sys_outbox",
		"INSERT INTO reg_crypto_signing_authorizations (basis_type) VALUES ('x')",
	}
	for _, statement := range denied {
		_, err := signer.Exec(ctx, statement)
		var pgErr *pgconn.PgError
		require.True(t, errors.As(err, &pgErr) && pgErr.Code == "42501", "%s: want permission denied, got %v", statement, err)
	}
	allowed := []string{
		"SELECT count(*) FROM doc_withdrawal_requests",
		"SELECT count(*) FROM reg_withdrawal_addresses",
		"SELECT status FROM doc_withdrawal_requests WHERE false FOR UPDATE",
		"UPDATE doc_withdrawal_requests SET status = status, approved_at = approved_at, updated_at = updated_at WHERE false",
		"UPDATE doc_treasury_withdrawals SET status = status, approved_at = approved_at WHERE false",
		"SELECT id FROM reg_money_movement_signing_jobs WHERE false FOR UPDATE SKIP LOCKED",
		"UPDATE reg_money_movement_signing_jobs SET status = status, attempts = attempts, lease_owner = lease_owner, lease_expires_at = lease_expires_at, last_error = last_error, completed_at = completed_at, next_attempt_at = next_attempt_at WHERE false",
		"UPDATE reg_money_movement_intents SET risk_assessment_jws = risk_assessment_jws, policy_decision_jws = policy_decision_jws, required_principals = required_principals, matched_rule_ids = matched_rule_ids, expires_at = expires_at, updated_at = updated_at WHERE false",
		"INSERT INTO reg_money_movement_approvals SELECT * FROM reg_money_movement_approvals WHERE false",
		"INSERT INTO reg_money_movement_intents SELECT * FROM reg_money_movement_intents WHERE false",
		"INSERT INTO sys_worker_jobs SELECT * FROM sys_worker_jobs WHERE false",
	}
	for _, statement := range allowed {
		_, err := signer.Exec(ctx, statement)
		require.NoError(t, err, statement)
	}
}

// The processing worker resolves checkout domains and writes checkout
// references in the metadata database, and never learns whose API keys exist.
func TestWorkerMetaDatabaseRole(t *testing.T) {
	ctx := t.Context()
	meta := sdktest.NewMetaDatabase(t, migration.MetaSource{Configuration: cryptoschema.Name, Files: cryptoschema.MetaMigrations()})
	role := "worker_meta_" + id.Compact(id.New())
	_, err := meta.Exec(ctx, "CREATE ROLE "+role+" LOGIN PASSWORD 'worker-test'")
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = meta.Exec(context.Background(), "DROP OWNED BY "+role)
		_, _ = meta.Exec(context.Background(), "DROP ROLE "+role)
	})
	worker := connectAsRole(t, meta.Config().ConnString(), "worker-role-meta.sql", "metapus_worker", role)
	for _, statement := range []string{
		"SELECT count(*) FROM merchant_api_key_index",
		"SELECT count(*) FROM tenant_audit",
		"UPDATE tenants SET status = status",
		"UPDATE checkout_domains SET status = status",
	} {
		_, err := worker.Exec(ctx, statement)
		var pgErr *pgconn.PgError
		require.True(t, errors.As(err, &pgErr) && pgErr.Code == "42501", "%s: want permission denied, got %v", statement, err)
	}
	for _, statement := range []string{
		"SELECT count(*) FROM tenants",
		"SELECT count(*) FROM checkout_domains",
		"UPDATE public_checkout_refs SET status = status",
		"DELETE FROM public_checkout_refs",
		"SELECT max(version_id) FROM goose_db_version_crypto",
	} {
		_, err := worker.Exec(ctx, statement)
		require.NoError(t, err, statement)
	}
}
