// Command integration-test runs the complete database suite against a fresh,
// uniquely named database in an explicitly configured test cluster.
//
// Arguments, if any, replace the package pattern "./...": they are passed to
// go test after the runner's own flags, so a targeted run gets the same
// migrated database and environment as the full suite, for example
//
//	go run ./cmd/integration-test -run '^TestWorkerReliability' ./internal/infrastructure/storage/postgres/
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/crypto/content"
	"github.com/alex-bogatiuk/metapus/extensions"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/configuration"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/migration"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:]...); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, goTestArgs ...string) error {
	adminDSN := os.Getenv("METAPUS_TEST_ADMIN_DSN")
	if adminDSN == "" {
		return errors.New("METAPUS_TEST_ADMIN_DSN must identify a disposable PostgreSQL test cluster")
	}
	target, err := url.Parse(adminDSN)
	if err != nil || (target.Scheme != "postgres" && target.Scheme != "postgresql") {
		return errors.New("test cluster DSN must be a postgres:// or postgresql:// URL")
	}
	cfg, err := pgx.ParseConfig(adminDSN)
	if err != nil {
		return errors.New("invalid test cluster DSN")
	}
	probeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	conn, err := pgx.ConnectConfig(probeCtx, cfg)
	if err != nil {
		return errors.New("test PostgreSQL cluster is unavailable")
	}
	defer func() { _ = conn.Close(context.Background()) }()
	name := "metapus_integration_" + id.Compact(id.New())
	if _, err := conn.Exec(probeCtx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
		return fmt.Errorf("create isolated integration database: %w", err)
	}
	// A failed run leaves the generated databases for inspection; a passing
	// one drops them. The runner never drops or resets a database it did not
	// create.
	target.Path = "/" + name
	dsn := target.String()
	env := integrationEnv(os.Environ(), adminDSN, dsn)
	// The migration suite rolls every module back and forward again, so it
	// owns an empty database of its own.
	migrationName := "metapus_migrations_" + id.Compact(id.New())
	if _, err := conn.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{migrationName}.Sanitize()); err != nil {
		return fmt.Errorf("create isolated migration database: %w", err)
	}
	migrationTarget := *target
	migrationTarget.Path = "/" + migrationName
	fmt.Println("Migration database:", migrationName)
	for i := range env {
		if strings.HasPrefix(env[i], "METAPUS_TEST_MIGRATION_DSN=") {
			env[i] = "METAPUS_TEST_MIGRATION_DSN=" + migrationTarget.String()
		}
	}

	// The full suite proves that the build still contains the tests the gate
	// relies on; a targeted run chooses its own tests.
	if len(goTestArgs) == 0 {
		list := exec.CommandContext(ctx, "go", "test", "-tags=integration", "-list", "^Test", "./...")
		list.Env = env
		output, err := list.CombinedOutput()
		if err != nil {
			return fmt.Errorf("list integration tests: %w\n%s", err, output)
		}
		for _, test := range []string{
			"TestRunAllFreshCryptoLifecycleSchema",
			"TestWithdrawalRecoveryReusesSignedAttemptAfterBroadcastBeforePostFailure",
			"TestNonceReservationIsConcurrentIdempotentAndReclaimsOnlyUnsignedTail",
			"TestWithdrawalRecoveryFinalityCompletesOnceWithTwoWorkers",
			"TestRefreshCleanupPreservesRecentRevocationsIncludingExpiredTokens",
			"TestAuthorizedSupplementalReadMatrixAcrossTenants",
			"TestCatalogPresenterMasksEveryResponseAndReauthorizesReplay",
			"TestCELSQLMatchesGoPolicyEngineBeforeAggregation",
			"TestReportPoliciesApplyBeforeUnionAndAggregation",
			"TestBuiltInJournalUsesFreshCryptoSchema",
			"TestHierarchyWritersSerializeMovesAndRejectExistingCycles",
			"TestCatalogAuditAndOutboxCommitAtomically",
			"TestTransactionAfterCommitTracksSavepointOutcome",
			"TestNullableKeysetEveryDirectionAndExactBoundary",
			"TestFreshSchemaAuthNamesUUIDDefaultsAndTenantBindingExceptions",
			"TestDeclaredTablePartsMatchSchema",
			"TestTenantPoolLifecycleConcurrentCreationReferencesAndShutdown",
			"TestIntegrationAccountsPersistQuotaAndConcurrentSelection",
			"TestRPCBindingPicksUpTenantChangesWithoutRestart",
		} {
			if !strings.Contains("\n"+string(output), "\n"+test+"\n") && !strings.Contains("\n"+string(output), "\n"+test+"\r\n") {
				return fmt.Errorf("integration build omitted required test %s", test)
			}
		}
	}
	// Verify the target before applying any migration.
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	var actual string
	if err := db.QueryRowContext(ctx, "SELECT current_database()").Scan(&actual); err != nil {
		return err
	}
	if actual != name {
		return errors.New("integration database identity mismatch")
	}
	// The suite covers the platform and the crypto configuration together.
	crypto := content.Crypto(content.Services{})
	if output, err := migration.RunAll(dsn, configuration.MigrationOptions(crypto, extensions.Register)...); err != nil {
		return fmt.Errorf("prepare integration schema: %w\n%s", err, output)
	}
	fmt.Println("Integration database:", name)
	evidenceDir := os.Getenv("METAPUS_TEST_EVIDENCE_DIR")
	if evidenceDir != "" {
		if err := os.MkdirAll(evidenceDir, 0755); err != nil {
			return err
		}
		if err := financialSnapshot(ctx, env, evidenceDir, "before"); err != nil {
			return err
		}
	}
	// crypto_repo alone runs about eight minutes on a developer machine and
	// several times that on a CI runner, past go test's 10-minute default.
	args := testArgs(goTestArgs)
	cmd := exec.CommandContext(ctx, "go", append([]string{"test"}, args...)...)
	if junit := os.Getenv("METAPUS_TEST_JUNIT_FILE"); junit != "" {
		cmd = exec.CommandContext(ctx, "gotestsum", append([]string{"--junitfile", junit, "--format", "standard-verbose", "--"}, args...)...)
	}
	cmd.Env, cmd.Stdout, cmd.Stderr = env, os.Stdout, os.Stderr
	testErr := cmd.Run()
	if evidenceDir != "" {
		testErr = errors.Join(testErr, financialSnapshot(ctx, env, evidenceDir, "after"))
	}
	if testErr != nil {
		return testErr
	}
	// The test binaries have exited, so FORCE only ends connections that the
	// runner's own sql.DB still holds.
	_ = db.Close()
	for _, database := range []string{name, migrationName} {
		if _, err := conn.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{database}.Sanitize()+" WITH (FORCE)"); err != nil {
			return fmt.Errorf("drop integration database %s: %w", database, err)
		}
	}
	return nil
}

// Evidence always describes the same generated DB that the test process used.
func financialSnapshot(ctx context.Context, env []string, directory, phase string) error {
	cmd := exec.CommandContext(ctx, "bash", "scripts/ci/write-crypto-financial-snapshot.sh", filepath.Join(directory, "full-gate-financial-"+phase+".json"), phase+"-full-gate")
	cmd.Env, cmd.Stdout, cmd.Stderr = env, os.Stdout, os.Stderr
	return cmd.Run()
}

func integrationEnv(original []string, adminDSN, dsn string) []string {
	values := map[string]string{
		"DATABASE_URL":               dsn,
		"METAPUS_TEST_DATABASE_DSN":  dsn,
		"METAPUS_TEST_MIGRATION_DSN": dsn,
		"METAPUS_TEST_ADMIN_DSN":     adminDSN,
	}
	env := make([]string, 0, len(original)+len(values))
	for _, value := range original {
		key, _, _ := strings.Cut(value, "=")
		if _, replaced := values[key]; !replaced {
			env = append(env, value)
		}
	}
	for key, value := range values {
		env = append(env, key+"="+value)
	}
	return env
}

// testArgs returns the go test arguments: the runner's flags, then either the
// caller's arguments or the whole module.
func testArgs(extra []string) []string {
	args := []string{"-tags=integration", "-race", "-count=1", "-p=1", "-timeout=60m"}
	if len(extra) == 0 {
		return append(args, "./...")
	}
	return append(args, extra...)
}
