//go:build integration

package register_repo_test

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/registermaintenance"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
	"github.com/alex-bogatiuk/metapus/internal/domain/posting"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/register_repo"
)

type brokenEventLog struct{ eventlog.Writer }

func (brokenEventLog) Write(context.Context, eventlog.Event) error {
	return errors.New("event log is down")
}

func (f *accumulationFixture) maintenance(events eventlog.Writer) *registermaintenance.Service {
	return registermaintenance.New(register_repo.NewAccumulationStore(), tenant.ContextTxManager{}, events, []accumulation.Declared{f.register})
}

func (f *accumulationFixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	_, err := f.tenant.Pool.Exec(f.ctx, sql, args...)
	require.NoError(t, err)
}

func (f *accumulationFixture) report(t *testing.T, s *registermaintenance.Service) accumulation.IntegrityReport {
	t.Helper()
	result, err := s.Check(f.ctx, "test_sales")
	require.NoError(t, err)
	require.Len(t, result.Registers, 1)
	return result.Registers[0]
}

func (f *accumulationFixture) events(t *testing.T, eventType eventlog.EventType) int {
	t.Helper()
	var count int
	require.NoError(t, f.tenant.Pool.QueryRow(f.ctx, "SELECT COUNT(*) FROM sys_event_log WHERE event_type = $1", eventType).Scan(&count))
	return count
}

// postAside posts from another goroutine, where require may not stop the test.
func (f *accumulationFixture) postAside(doc *salesDocument) error {
	return f.tenant.Tx.RunInTransaction(f.ctx, func(ctx context.Context) error {
		return f.engine.Post(ctx, doc, func(context.Context) (posting.Postable, error) { return doc, nil }, func(context.Context) error { return nil })
	})
}

// A check names a wrong, a missing and an invented balance; the rebuild
// repairs them, leaves a right one alone and records itself. Without the
// record nothing is repaired.
func TestRebuildRepairsBalancesThatDrifted(t *testing.T) {
	f := newAccumulationFixture(t)
	s := f.maintenance(postgres.NewEventLogRepo())
	f.post(t, f.document(time.Now(), salesLine{"kiosk", 2, 200, false}, salesLine{"shop", 10, 1000, false}, salesLine{"shop", 3, 300, true}, salesLine{"stall", 1, 100, false}, salesLine{"stall", 1, 100, true}, salesLine{"web", 4, 400, false}))
	require.Zero(t, f.report(t, s).Mismatches)

	f.exec(t, "UPDATE reg_test_sales_balances SET updated_at = '2026-01-01'")
	f.exec(t, "UPDATE reg_test_sales_balances SET amount = amount + 5 WHERE channel = 'shop'")
	f.exec(t, "DELETE FROM reg_test_sales_balances WHERE channel = 'web'")
	f.exec(t, "INSERT INTO reg_test_sales_balances (currency_id, channel, quantity, amount, updated_at) VALUES ($1, 'ghost', 1, 0, NOW()), ($1, 'empty', 0, 0, NOW())", f.currency)
	dimensions := func(channel string) map[string]string {
		return map[string]string{"currency_id": f.currency.String(), "channel": channel}
	}
	resources := func(quantity, amount string) map[string]string {
		return map[string]string{"quantity": quantity, "amount": amount}
	}
	drifted := f.report(t, s)
	require.Equal(t, 3, drifted.Mismatches)
	require.Equal(t, []accumulation.BalanceDrift{
		{Dimensions: dimensions("ghost"), Stored: resources("1", "0"), Computed: resources("0", "0")},
		{Dimensions: dimensions("shop"), Stored: resources("7", "705"), Computed: resources("7", "700")},
		{Dimensions: dimensions("web"), Stored: resources("0", "0"), Computed: resources("4", "400")},
	}, drifted.Samples)

	_, err := f.maintenance(brokenEventLog{}).Rebuild(f.ctx, "test_sales", "")
	require.ErrorContains(t, err, "event log is down")
	require.Equal(t, 3, f.report(t, s).Mismatches, "a rebuild without its record is rolled back")

	result, err := s.Rebuild(f.ctx, "test_sales", "10.0.0.1")
	require.NoError(t, err)
	require.Equal(t, accumulation.RebuildBalancesResult{WrittenRows: 2, DeletedRows: 1}, result)
	require.Zero(t, f.report(t, s).Mismatches)
	require.Equal(t, 1, f.events(t, eventlog.EventSystemBalancesRebuilt))
	var untouched int
	require.NoError(t, f.tenant.Pool.QueryRow(f.ctx, "SELECT COUNT(*) FROM reg_test_sales_balances WHERE channel IN ('kiosk', 'stall') AND updated_at = '2026-01-01' OR channel = 'empty'").Scan(&untouched))
	require.Equal(t, 3, untouched, "right balances and zero rows are left alone")
	result, err = s.Rebuild(f.ctx, "test_sales", "")
	require.NoError(t, err)
	require.Zero(t, result, "a right register is not written")

	analyzed, err := s.Analyze(f.ctx, "")
	require.NoError(t, err)
	require.Equal(t, []string{"reg_test_sales_movements", "reg_test_sales_balances"}, analyzed.Tables)
	require.Equal(t, 1, f.events(t, eventlog.EventSystemTablesAnalyzed))
}

// rebuildAside rebuilds from another goroutine and returns once its table lock
// waits for the transactions that hold the register.
func (f *accumulationFixture) rebuildAside(t *testing.T, s *registermaintenance.Service) <-chan error {
	t.Helper()
	rebuilt := make(chan error, 1)
	go func() {
		_, err := s.Rebuild(f.ctx, "test_sales", "")
		rebuilt <- err
	}()
	require.Eventually(t, func() bool {
		var waits bool
		err := f.tenant.Pool.QueryRow(f.ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock' AND query LIKE 'LOCK TABLE%')`).Scan(&waits)
		return err == nil && waits
	}, 5*time.Second, 5*time.Millisecond)
	return rebuilt
}

func within(t *testing.T, done <-chan error, what string) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal(what)
		return nil
	}
}

// While a long posting holds the register, a rebuild gives up soon and says
// so, and a posting that came after it goes on before the long one ends.
func TestRebuildGivesWayToPostings(t *testing.T) {
	f := newAccumulationFixture(t)
	s := f.maintenance(postgres.NewEventLogRepo())
	f.post(t, f.document(time.Now(), salesLine{"shop", 10, 1000, false}))
	long, err := f.tenant.Pool.Begin(f.ctx)
	require.NoError(t, err)
	defer func() { _ = long.Rollback(f.ctx) }()
	_, err = long.Exec(f.ctx, "UPDATE reg_test_sales_balances SET updated_at = NOW()")
	require.NoError(t, err)

	rebuilt := f.rebuildAside(t, s)
	posted := make(chan error, 1)
	go func() { posted <- f.postAside(f.document(time.Now(), salesLine{"web", 1, 100, false})) }()
	err = within(t, rebuilt, "the rebuild waits for the long posting")
	require.ErrorIs(t, err, accumulation.ErrRegisterBusy)
	var refused *apperror.AppError
	require.ErrorAs(t, err, &refused)
	require.Equal(t, http.StatusConflict, refused.HTTPStatus)
	require.NoError(t, within(t, posted, "a posting is queued behind the rebuild"))
	require.Zero(t, f.events(t, eventlog.EventSystemBalancesRebuilt))
}

// A rebuild that waited for a posting sums its movements too.
func TestRebuildCountsThePostingItWaitedFor(t *testing.T) {
	f := newAccumulationFixture(t)
	s := f.maintenance(postgres.NewEventLogRepo())
	f.post(t, f.document(time.Now(), salesLine{"shop", 10, 1000, false}, salesLine{"web", 1, 100, false}))
	f.exec(t, "UPDATE reg_test_sales_balances SET quantity = quantity + 7")

	doc := f.document(time.Now(), salesLine{"shop", 5, 500, false}, salesLine{"web", 1, 100, true})
	written, held, posted := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	commit := sync.OnceFunc(func() { close(held) })
	defer commit() // a failed test must not leave the transaction open
	go func() {
		posted <- f.tenant.Tx.RunInTransaction(f.ctx, func(ctx context.Context) error {
			err := f.engine.Post(ctx, doc, func(context.Context) (posting.Postable, error) { return doc, nil }, func(context.Context) error { return nil })
			close(written)
			<-held
			return err
		})
	}()
	<-written
	rebuilt := f.rebuildAside(t, s)
	commit()
	require.NoError(t, within(t, posted, "the posting does not commit"))
	require.NoError(t, within(t, rebuilt, "the rebuild waits for a finished posting"))
	require.Zero(t, f.report(t, s).Mismatches)
	balances, err := f.register.Balances(f.ctx, nil)
	require.NoError(t, err)
	require.Equal(t, map[string][2]int64{"shop": {15, 1500}}, byChannel(balances))
}

func TestRebuildRefusesAnOldSnapshot(t *testing.T) {
	f := newAccumulationFixture(t)
	options := postgres.DefaultTxOptions()
	options.IsolationLevel = pgx.RepeatableRead
	err := f.tenant.Tx.RunInTransactionWithOptions(f.ctx, options, func(ctx context.Context) error {
		_, err := register_repo.NewAccumulationStore().RebuildBalances(ctx, f.register.Schema())
		return err
	})
	require.ErrorContains(t, err, "needs read committed isolation")
}

// Rebuilds among postings of the same combination lose none of them, and no
// posting fails because of a rebuild.
func TestRebuildAmongPostingsKeepsBalances(t *testing.T) {
	f := newAccumulationFixture(t)
	s := f.maintenance(postgres.NewEventLogRepo())
	const workers, postings = 4, 15
	var group sync.WaitGroup
	failed := make(chan error, workers*postings)
	for range workers {
		group.Go(func() {
			for range postings {
				failed <- f.postAside(f.document(time.Now(), salesLine{"shop", 1, 100, false}))
			}
		})
	}
	done := make(chan struct{})
	go func() { group.Wait(); close(done) }()
	rebuilds := 0
	for running := true; running; {
		_, err := s.Rebuild(f.ctx, "test_sales", "")
		if err != nil {
			require.ErrorIs(t, err, accumulation.ErrRegisterBusy)
		}
		select {
		case <-done:
			running = false
		default:
			if err == nil {
				rebuilds++
			}
		}
	}
	close(failed)
	for err := range failed {
		require.NoError(t, err)
	}
	require.Positive(t, rebuilds, "no rebuild ended among the postings")
	require.Zero(t, f.report(t, s).Mismatches)
	balances, err := f.register.Balances(f.ctx, nil)
	require.NoError(t, err)
	require.Equal(t, map[string][2]int64{"shop": {workers * postings, workers * postings * 100}}, byChannel(balances))
}
