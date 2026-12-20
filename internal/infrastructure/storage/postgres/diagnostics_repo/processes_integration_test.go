//go:build integration

package diagnostics_repo_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/domain/diagnostics"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/diagnostics_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
)

// session is a connection whose statements block the test or are cancelled by
// it.
type session struct {
	*pgx.Conn
	pid int32
}

func connect(t *testing.T, db *testsupport.SecurityTenant) session {
	t.Helper()
	conn, err := pgx.ConnectConfig(t.Context(), db.Pool.Config().ConnConfig)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close(context.WithoutCancel(t.Context())) })
	return session{conn, int32(conn.PgConn().PID())}
}

// run executes the statement aside and returns how it ended. The connection
// is closed after it: a statement still running ends with the test's context.
func (s session) run(t *testing.T, sql string) <-chan error {
	t.Helper()
	ended, over := make(chan error, 1), make(chan struct{})
	t.Cleanup(func() { <-over })
	go func() {
		defer close(over)
		_, err := s.Exec(t.Context(), sql)
		ended <- err
	}()
	return ended
}

func find(processes []diagnostics.DBProcess, pid int32) *diagnostics.DBProcess {
	for i := range processes {
		if processes[i].PID == pid {
			return &processes[i]
		}
	}
	return nil
}

// await lists the processes until pid is in the state the condition asks for.
func await(t *testing.T, ctx context.Context, pid int32, ready func(diagnostics.DBProcess) bool) ([]diagnostics.DBProcess, diagnostics.DBProcess) {
	t.Helper()
	var processes []diagnostics.DBProcess
	var found diagnostics.DBProcess
	require.Eventually(t, func() bool {
		var err error
		if processes, err = diagnostics_repo.NewProcessRepo().List(ctx); err != nil {
			return false
		}
		p := find(processes, pid)
		if p == nil || !ready(*p) {
			return false
		}
		found = *p
		return true
	}, 10*time.Second, 20*time.Millisecond)
	return processes, found
}

func ended(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(10 * time.Second):
		t.Fatal("the statement goes on")
		return nil
	}
}

func sleeps(p diagnostics.DBProcess) bool { return p.State == "active" }

// A tenant sees and cancels the queries of its own database only, and only
// the query it names: the next one of the same connection goes on.
func TestProcessesOfOneDatabase(t *testing.T) {
	dbs := testsupport.NewSecurityTenants(t)
	ctx, other := dbs[0].Context(appctx.UserContext{IsAdmin: true}), dbs[1].Context(appctx.UserContext{IsAdmin: true})
	repo := diagnostics_repo.NewProcessRepo()
	own, foreign := connect(t, dbs[0]), connect(t, dbs[1])
	first := own.run(t, "SELECT pg_sleep(60) -- secret")
	foreign.run(t, "SELECT pg_sleep(60)")

	_, theirs := await(t, other, foreign.pid, sleeps)
	processes, p := await(t, ctx, own.pid, sleeps)
	require.Nil(t, find(processes, foreign.pid), "another database is not shown")
	require.Equal(t, "SELECT pg_sleep(?)", p.QueryPreview)
	_, running, err := repo.RunningQuery(ctx, foreign.pid, *theirs.QueryStart)
	require.NoError(t, err)
	require.False(t, running)
	cancelled, err := repo.CancelQuery(ctx, foreign.pid, *theirs.QueryStart)
	require.NoError(t, err)
	require.False(t, cancelled, "another database is not touched")
	await(t, other, foreign.pid, sleeps)

	preview, running, err := repo.RunningQuery(ctx, own.pid, *p.QueryStart)
	require.NoError(t, err)
	require.True(t, running)
	require.Equal(t, p.QueryPreview, preview)
	cancelled, err = repo.CancelQuery(ctx, own.pid, *p.QueryStart)
	require.NoError(t, err)
	require.True(t, cancelled)
	require.Equal(t, "57014", postgres.SQLState(ended(t, first)))

	next := own.run(t, "SELECT pg_sleep(60)")
	_, after := await(t, ctx, own.pid, func(q diagnostics.DBProcess) bool { return sleeps(q) && !q.QueryStart.Equal(*p.QueryStart) })
	cancelled, err = repo.CancelQuery(ctx, own.pid, *p.QueryStart)
	require.NoError(t, err)
	require.False(t, cancelled, "the cancelled query is over, the next one is not it")
	cancelled, err = repo.CancelQuery(ctx, own.pid, *after.QueryStart)
	require.NoError(t, err)
	require.True(t, cancelled)
	require.Error(t, ended(t, next))
}

// The processes that wait name the ones ahead of them, the holder included;
// what asks is left out.
func TestProcessesWaitingForALock(t *testing.T) {
	db := testsupport.NewSecurityTenants(t)[0]
	ctx := db.Context(appctx.UserContext{IsAdmin: true})
	holder, second, third := connect(t, db), connect(t, db), connect(t, db)
	for _, sql := range []string{"CREATE TABLE held (id int)", "BEGIN", "LOCK TABLE held IN ACCESS EXCLUSIVE MODE"} {
		_, err := holder.Exec(t.Context(), sql)
		require.NoError(t, err)
	}
	blocked := func(by int) func(diagnostics.DBProcess) bool {
		return func(p diagnostics.DBProcess) bool { return len(p.BlockingPIDs) == by }
	}
	secondDone := second.run(t, "ALTER TABLE held ADD COLUMN a int")
	await(t, ctx, second.pid, blocked(1))
	thirdDone := third.run(t, "ALTER TABLE held ADD COLUMN b int")
	processes, last := await(t, ctx, third.pid, blocked(2))
	require.ElementsMatch(t, []int32{holder.pid, second.pid}, last.BlockingPIDs)
	require.True(t, last.WaitsForLock)
	idle := find(processes, holder.pid)
	require.Equal(t, "idle in transaction", idle.State)
	require.NotNil(t, idle.TransactionMs)

	chains := diagnostics.BuildLockChains(processes)
	require.Len(t, chains, 1)
	require.Equal(t, holder.pid, chains[0].PID)
	require.Len(t, chains[0].Blocked, 2)
	_, err := holder.Exec(t.Context(), "COMMIT")
	require.NoError(t, err)
	require.NoError(t, ended(t, secondDone))
	require.NoError(t, ended(t, thirdDone))
}

// The process that asks is neither shown nor cancelled. Within a transaction
// pg_stat_activity stays as first read, so the start of the query matches and
// only the PID tells the process from the others.
func TestProcessesLeaveOutTheOneThatAsks(t *testing.T) {
	ctx := testsupport.NewSecurityTenants(t)[0].Context(appctx.UserContext{IsAdmin: true})
	repo := diagnostics_repo.NewProcessRepo()
	require.NoError(t, tenant.ContextTxManager{}.RunInTransaction(ctx, func(ctx context.Context) error {
		var pid int32
		var queryStart time.Time
		require.NoError(t, postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx,
			"SELECT pid, query_start FROM pg_stat_activity WHERE pid = pg_backend_pid() AND state = 'active'").Scan(&pid, &queryStart))
		processes, err := repo.List(ctx)
		require.NoError(t, err)
		require.Nil(t, find(processes, pid))
		_, running, err := repo.RunningQuery(ctx, pid, queryStart)
		require.NoError(t, err)
		require.False(t, running)
		cancelled, err := repo.CancelQuery(ctx, pid, queryStart)
		require.NoError(t, err)
		require.False(t, cancelled)
		return nil
	}))
}

// A lock on an object shared by the databases may be held from another one:
// the wait is shown, who holds it is not.
func TestProcessesWaitingForAnotherDatabase(t *testing.T) {
	dbs := testsupport.NewSecurityTenants(t)
	ctx := dbs[0].Context(appctx.UserContext{IsAdmin: true})
	waiter, foreign := connect(t, dbs[0]), connect(t, dbs[1])
	comment := "COMMENT ON DATABASE " + pgx.Identifier{waiter.Config().Database}.Sanitize() + " IS 'x'"
	for _, sql := range []string{"BEGIN", comment} {
		_, err := foreign.Exec(t.Context(), sql)
		require.NoError(t, err)
	}
	done := waiter.run(t, comment)
	processes, p := await(t, ctx, waiter.pid, func(p diagnostics.DBProcess) bool { return p.WaitsForLock })
	require.Empty(t, p.BlockingPIDs)
	require.Empty(t, diagnostics.BuildLockChains(processes))
	_, err := foreign.Exec(t.Context(), "ROLLBACK")
	require.NoError(t, err)
	require.NoError(t, ended(t, done))
}

// The parallel worker of a query waits, and the connection that runs the query
// is shown as waiting.
func TestProcessesWaitingInAParallelWorker(t *testing.T) {
	db := testsupport.NewSecurityTenants(t)[0]
	ctx := db.Context(appctx.UserContext{IsAdmin: true})
	holder, waiter := connect(t, db), connect(t, db)
	_, err := waiter.Exec(t.Context(), "SET debug_parallel_query = on")
	require.NoError(t, err)
	for _, sql := range []string{
		"CREATE FUNCTION take_lock() RETURNS int LANGUAGE plpgsql PARALLEL SAFE AS $$ BEGIN PERFORM pg_advisory_xact_lock_shared(7); RETURN 1; END $$",
		"BEGIN", "SELECT pg_advisory_xact_lock(7)",
	} {
		_, err := holder.Exec(t.Context(), sql)
		require.NoError(t, err)
	}
	done := waiter.run(t, "SELECT take_lock()")
	_, p := await(t, ctx, waiter.pid, func(p diagnostics.DBProcess) bool { return p.WaitsForLock })
	require.Equal(t, []int32{holder.pid}, p.BlockingPIDs)
	var leaderWaits string
	require.NoError(t, db.Pool.QueryRow(t.Context(), "SELECT wait_event_type FROM pg_stat_activity WHERE pid = $1", waiter.pid).Scan(&leaderWaits))
	require.Equal(t, "IPC", leaderWaits, "the lock is waited for by the worker")
	_, err = holder.Exec(t.Context(), "COMMIT")
	require.NoError(t, err)
	require.NoError(t, ended(t, done))
}

// A role that reads the statistics of the others does not yet signal them: the
// refusal says so.
func TestCancelQueryOfAnotherRole(t *testing.T) {
	db := testsupport.NewSecurityTenants(t)[0]
	ctx := db.Context(appctx.UserContext{IsAdmin: true})
	other := connect(t, db)
	other.run(t, "SELECT pg_sleep(60)")
	_, p := await(t, ctx, other.pid, sleeps)
	err := tenant.ContextTxManager{}.RunInTransaction(ctx, func(ctx context.Context) error {
		_, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Exec(ctx, "SET LOCAL ROLE pg_read_all_stats")
		require.NoError(t, err)
		_, running, err := diagnostics_repo.NewProcessRepo().RunningQuery(ctx, other.pid, *p.QueryStart)
		require.NoError(t, err)
		require.True(t, running)
		_, err = diagnostics_repo.NewProcessRepo().CancelQuery(ctx, other.pid, *p.QueryStart)
		return err
	})
	require.True(t, apperror.IsForbidden(err), "%v", err)
}

// The processes of other roles stay in the list for a role that may not read
// their statistics.
func TestProcessesOfOtherRoles(t *testing.T) {
	db := testsupport.NewSecurityTenants(t)[0]
	other := connect(t, db)
	require.NoError(t, tenant.ContextTxManager{}.RunInTransaction(db.Context(appctx.UserContext{IsAdmin: true}), func(ctx context.Context) error {
		_, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Exec(ctx, "SET LOCAL ROLE pg_checkpoint")
		require.NoError(t, err)
		processes, err := diagnostics_repo.NewProcessRepo().List(ctx)
		require.NoError(t, err)
		p := find(processes, other.pid)
		require.NotNil(t, p)
		require.Empty(t, p.BackendType)
		return nil
	}))
}
