//go:build integration

package crypto_worker

import (
	"context"
	"errors"
	"flag"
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

// The crypto worker's processes run under database roles of their own
// (deployments/postgres, P001 I1): processing and the wallet pool as
// metapus_worker, the approval signer as metapus_approval_signer. Every
// statement a process's code sends while these tests run is recorded;
// after the run each one is planned under that process's role, and a
// statement the role may not run fails the package. Statements of the
// tests' own fixtures are not checked: the tests set up data the
// processes only read.

type process struct {
	name   string
	script string // in deployments/postgres
	role   string // the role name the script grants to
	// owns reports whether a non-test file of this package is the process's.
	owns func(file string) bool

	calls      map[string]bool // methods its files call
	statements sync.Map        // SQL → struct{}
}

var processes = []*process{
	{name: "processing and wallet pool", script: "worker-role-tenant.sql", role: "metapus_worker",
		owns: func(file string) bool { return file != "approval_signing.go" }},
	{name: "approval signer", script: "approval-signer-role-tenant.sql", role: "metapus_approval_signer",
		owns: func(file string) bool { return file == "approval_signing.go" }},
}

const (
	workerPackage = "/configurations/crypto/infrastructure/crypto_worker."
	repositories  = "/configurations/crypto/infrastructure/storage/postgres/"
)

var calledMethod = regexp.MustCompile(`\.([A-Z][A-Za-z0-9_]*)\(`)

// loadCalls reads which methods each process's files call: a repository
// method among them is the process's even when a test calls it directly to
// drive one step.
var loadCalls = sync.OnceFunc(func() {
	_, file, _, _ := runtime.Caller(0)
	sources, _ := filepath.Glob(filepath.Join(filepath.Dir(file), "*.go"))
	for _, p := range processes {
		p.calls = map[string]bool{}
		for _, source := range sources {
			if strings.HasSuffix(source, "_test.go") || !p.owns(filepath.Base(source)) {
				continue
			}
			raw, _ := os.ReadFile(source)
			for _, m := range calledMethod.FindAllStringSubmatch(string(raw), -1) {
				p.calls[m[1]] = true
			}
		}
	}
})

type workerTracer struct{}

func (workerTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	recordStatement(data.SQL)
	return ctx
}

func (workerTracer) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (workerTracer) TraceBatchStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceBatchStartData) context.Context {
	return ctx
}

func (workerTracer) TraceBatchQuery(_ context.Context, _ *pgx.Conn, data pgx.TraceBatchQueryData) {
	recordStatement(data.SQL)
}

func (workerTracer) TraceBatchEnd(context.Context, *pgx.Conn, pgx.TraceBatchEndData) {}

// recordStatement files sql under the process whose code is on the stack;
// with only a test and repositories on it, under every process that calls
// one of those repository methods.
func recordStatement(sql string) {
	loadCalls()
	pcs := make([]uintptr, 64)
	frames := runtime.CallersFrames(pcs[:runtime.Callers(3, pcs)])
	var owner *process
	var methods []string
	for {
		frame, more := frames.Next()
		switch {
		case strings.HasSuffix(frame.File, "_test.go"):
		case strings.Contains(frame.Function, workerPackage):
			for _, p := range processes {
				if owner == nil && p.owns(filepath.Base(frame.File)) {
					owner = p
				}
			}
		case strings.Contains(frame.Function, repositories):
			if i := strings.LastIndex(frame.Function, ")."); i >= 0 {
				method, _, _ := strings.Cut(frame.Function[i+2:], ".")
				methods = append(methods, method)
			}
		}
		if !more {
			break
		}
	}
	if owner != nil {
		owner.statements.Store(sql, struct{}{})
		return
	}
	for _, p := range processes {
		if slices.ContainsFunc(methods, func(m string) bool { return p.calls[m] }) {
			p.statements.Store(sql, struct{}{})
		}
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
	// go test -list runs no test, and -run may leave out every test of a
	// process: then there is nothing to check.
	listed := flag.Lookup("test.list").Value.String() != ""
	chosen := flag.Lookup("test.run").Value.String() != ""
	if code == 0 && !listed && os.Getenv("METAPUS_TEST_DATABASE_DSN") != "" {
		for _, p := range processes {
			if chosen && p.recorded() == 0 {
				continue
			}
			if err := p.check(context.Background(), os.Getenv("METAPUS_TEST_DATABASE_DSN")); err != nil {
				fmt.Fprintln(os.Stderr, err)
				code = 1
			}
		}
	}
	os.Exit(code)
}

// recorded is the number of the process's statements recorded so far.
func (p *process) recorded() int {
	n := 0
	p.statements.Range(func(_, _ any) bool {
		n++
		return true
	})
	return n
}

// check plans every statement of the process as a fresh role with the
// process's grants. EXPLAIN checks table, column and row-lock privileges
// without running the statement.
func (p *process) check(ctx context.Context, dsn string) error {
	var statements []string
	p.statements.Range(func(key, _ any) bool {
		statements = append(statements, key.(string))
		return true
	})
	if len(statements) == 0 {
		return fmt.Errorf("%s role check: no statement was recorded", p.name)
	}
	slices.Sort(statements)
	_, file, _, _ := runtime.Caller(0)
	script, err := os.ReadFile(filepath.Join(filepath.Dir(file), "../../../../deployments/postgres", p.script))
	if err != nil {
		return err
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(context.Background()) }()
	role := "role_trace_" + id.Compact(id.New())
	if _, err := conn.Exec(ctx, "CREATE ROLE "+role+" NOLOGIN"); err != nil {
		return err
	}
	defer func() {
		_, _ = conn.Exec(context.Background(), "DROP OWNED BY "+role)
		_, _ = conn.Exec(context.Background(), "DROP ROLE "+role)
	}()
	if _, err := conn.Exec(ctx, strings.ReplaceAll(string(script), p.role, role)); err != nil {
		return fmt.Errorf("apply %s: %w", p.script, err)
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
			// Transaction control and the like cannot be planned.
			fmt.Printf("%s role check: not planned: %v\n%s\n\n", p.name, err, statement)
		}
	}
	if len(denied) > 0 {
		return fmt.Errorf("%s role check: %d of %d statements are denied to %s:\n\n%s",
			p.name, len(denied), len(statements), p.role, strings.Join(denied, "\n\n"))
	}
	if planned == 0 {
		return fmt.Errorf("%s role check: no statement could be planned", p.name)
	}
	fmt.Printf("%s role check: %d statements, %d planned under %s, none denied\n", p.name, len(statements), planned, p.role)
	return nil
}
