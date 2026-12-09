//go:build integration

package crypto_worker

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

// The processing worker runs under its own database role
// (deployments/postgres/worker-role-tenant.sql, P001 I1). Every statement
// the worker's code sends while these tests run is recorded; after the run
// each one is planned under that role, and a statement the role may not run
// fails the package. Statements of the tests' own fixtures are not checked:
// the tests set up data the worker only reads.

var workerStatements sync.Map // SQL → struct{}

type workerTracer struct{}

func (workerTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	recordWorkerStatement(data.SQL)
	return ctx
}

func (workerTracer) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (workerTracer) TraceBatchStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceBatchStartData) context.Context {
	return ctx
}

func (workerTracer) TraceBatchQuery(_ context.Context, _ *pgx.Conn, data pgx.TraceBatchQueryData) {
	recordWorkerStatement(data.SQL)
}

func (workerTracer) TraceBatchEnd(context.Context, *pgx.Conn, pgx.TraceBatchEndData) {}

const workerPackage = "/configurations/crypto/infrastructure/crypto_worker."

// otherProcesses are the files of the approval signer and the wallet pool:
// they run in processes of their own, not under the processing role.
var otherProcesses = []string{"approval_signing.go", "wallet_pool_controller.go"}

const repositories = "/configurations/crypto/infrastructure/storage/postgres/"

// workerCalls are the methods the processing worker's code calls: a
// repository method among them is the worker's even when a test calls it
// directly to drive one step.
var workerCalls = sync.OnceValue(func() map[string]bool {
	_, file, _, _ := runtime.Caller(0)
	sources, _ := filepath.Glob(filepath.Join(filepath.Dir(file), "*.go"))
	calls := map[string]bool{}
	for _, source := range sources {
		if strings.HasSuffix(source, "_test.go") || slices.Contains(otherProcesses, filepath.Base(source)) {
			continue
		}
		raw, _ := os.ReadFile(source)
		for _, m := range calledMethod.FindAllStringSubmatch(string(raw), -1) {
			calls[m[1]] = true
		}
	}
	return calls
})

var calledMethod = regexp.MustCompile(`\.([A-Z][A-Za-z0-9_]*)\(`)

// recordWorkerStatement keeps sql when the processing worker's own code
// (not a test file), or a repository method it calls, sent it.
func recordWorkerStatement(sql string) {
	pcs := make([]uintptr, 64)
	frames := runtime.CallersFrames(pcs[:runtime.Callers(3, pcs)])
	worker := false
	for {
		frame, more := frames.Next()
		test := strings.HasSuffix(frame.File, "_test.go")
		switch {
		case test:
		case strings.Contains(frame.Function, workerPackage):
			if slices.Contains(otherProcesses, filepath.Base(frame.File)) {
				return
			}
			worker = true
		case strings.Contains(frame.Function, repositories):
			if i := strings.LastIndex(frame.Function, ")."); i >= 0 {
				method, _, _ := strings.Cut(frame.Function[i+2:], ".")
				worker = worker || workerCalls()[method]
			}
		}
		if !more {
			break
		}
	}
	if worker {
		workerStatements.Store(sql, struct{}{})
	}
}

// newTestPool is pgxpool.New with the statement recorder.
func newTestPool(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	traceWorker(config)
	return pgxpool.NewWithConfig(ctx, config)
}

func traceWorker(config *pgxpool.Config) { config.ConnConfig.Tracer = workerTracer{} }

func TestMain(m *testing.M) {
	code := m.Run()
	if code == 0 && os.Getenv("METAPUS_TEST_DATABASE_DSN") != "" {
		if err := checkWorkerStatements(context.Background(), os.Getenv("METAPUS_TEST_DATABASE_DSN")); err != nil {
			fmt.Fprintln(os.Stderr, err)
			code = 1
		}
	}
	os.Exit(code)
}

// checkWorkerStatements plans every recorded statement as a fresh role
// with the worker's grants. EXPLAIN checks table, column and row-lock
// privileges without running the statement.
func checkWorkerStatements(ctx context.Context, dsn string) error {
	var statements []string
	workerStatements.Range(func(key, _ any) bool {
		statements = append(statements, key.(string))
		return true
	})
	if len(statements) == 0 {
		return errors.New("worker role check: no worker statement was recorded")
	}
	slices.Sort(statements)
	_, file, _, _ := runtime.Caller(0)
	script, err := os.ReadFile(filepath.Join(filepath.Dir(file), "../../../../deployments/postgres/worker-role-tenant.sql"))
	if err != nil {
		return err
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(context.Background()) }()
	role := "worker_trace_" + id.Compact(id.New())
	if _, err := conn.Exec(ctx, "CREATE ROLE "+role+" NOLOGIN"); err != nil {
		return err
	}
	defer func() {
		_, _ = conn.Exec(context.Background(), "DROP OWNED BY "+role)
		_, _ = conn.Exec(context.Background(), "DROP ROLE "+role)
	}()
	if _, err := conn.Exec(ctx, strings.ReplaceAll(string(script), "metapus_worker", role)); err != nil {
		return fmt.Errorf("apply the worker role: %w", err)
	}
	var denied []string
	planned := 0
	for _, statement := range statements {
		tx, err := conn.Begin(ctx)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "SET LOCAL ROLE "+role); err != nil {
			_ = tx.Rollback(ctx)
			return err
		}
		_, err = tx.Exec(ctx, "EXPLAIN (GENERIC_PLAN) "+statement)
		_ = tx.Rollback(ctx)
		var pgErr *pgconn.PgError
		switch {
		case err == nil:
			planned++
		case errors.As(err, &pgErr) && pgErr.Code == "42501":
			denied = append(denied, pgErr.Message+":\n"+statement)
		case os.Getenv("WORKER_ROLE_DEBUG") != "":
			fmt.Printf("worker role check: not planned: %v\n%s\n\n", err, statement)
		}
	}
	if len(denied) > 0 {
		return fmt.Errorf("worker role check: %d of %d worker statements are denied to metapus_worker:\n\n%s",
			len(denied), len(statements), strings.Join(denied, "\n\n"))
	}
	if planned == 0 {
		return errors.New("worker role check: no worker statement could be planned")
	}
	fmt.Printf("worker role check: %d worker statements, %d planned under the worker role, none denied\n", len(statements), planned)
	return nil
}
