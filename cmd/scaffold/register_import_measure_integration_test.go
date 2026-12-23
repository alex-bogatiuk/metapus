//go:build integration && (darwin || linux)

package main

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/operation"
	"github.com/alex-bogatiuk/metapus/internal/application/registerimport"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

type measuredImportStage struct {
	registerimport.Stage
	phase    func(string)
	onLocked func()
}

func (s measuredImportStage) Resolve(ctx context.Context, checkpoint func() error) error {
	s.phase("resolving")
	return s.Stage.Resolve(ctx, checkpoint)
}

func (s measuredImportStage) Check(ctx context.Context) error {
	s.phase("checking")
	return s.Stage.Check(ctx)
}

func (s measuredImportStage) Lock(ctx context.Context) error {
	s.phase("applying")
	if err := s.Stage.Lock(ctx); err != nil {
		return err
	}
	s.onLocked()
	return nil
}

func (s measuredImportStage) Apply(ctx context.Context, size int, progress func(int64) error) (registerimport.Result, error) {
	tx := postgres.MustGetTxManager(ctx).GetTx(ctx)
	for _, statement := range []string{
		"LOAD 'auto_explain'",
		"SET LOCAL auto_explain.log_min_duration=0",
		"SET LOCAL auto_explain.log_analyze=on",
		"SET LOCAL auto_explain.log_timing=off",
		"SET LOCAL auto_explain.log_buffers=on",
		"SET LOCAL auto_explain.log_level='notice'",
		"SET LOCAL auto_explain.log_parameter_max_length=0",
	} {
		if _, err := tx.Exec(ctx, statement); err != nil {
			return registerimport.Result{}, err
		}
	}
	return s.Stage.Apply(ctx, size, progress)
}

// Run separately from the acceptance suite to measure the requested file
// size and collect plans from the actual PostgreSQL statements.
func TestMeasureRegisterImportReplaceMillion(t *testing.T) {
	f := newRegisterImportFixture(t)
	const count = 1_000_000
	f.exec(`INSERT INTO cat_sub_suppliers (id,code,name,organization_id)
		SELECT gen_random_uuid_v7(), 'REF'||n, 'Валюта '||n, $1 FROM generate_series(1,9999) n`, f.org)
	f.exec(`INSERT INTO reg_sub_offer SELECT $1,'sku'||n,25,$2,10000,false FROM generate_series(0,999999) n`, f.supplier, f.currency)
	f.exec("ANALYZE reg_sub_offer")
	var data strings.Builder
	data.Grow(42 * count)
	data.Write(offerCSV(""))
	for i := range count {
		key := i
		if i >= count/2 {
			key += count / 2
		}
		currency := "CUR"
		if n := i % 10_000; n != 0 {
			currency = fmt.Sprintf("REF%d", n)
		}
		fmt.Fprintf(&data, "SUP;sku%d;31;%s;2;да\n", key, currency)
	}
	size := data.Len()
	uid := f.queue("sub_offer", "million.csv", []byte(data.String()), replaceOptions())
	data.Reset()
	runtime.GC()

	var mu sync.Mutex
	plans := make(map[string]string)
	cfg := f.tenants[0].Pool.Config()
	cfg.ConnConfig.OnNotice = func(_ *pgconn.PgConn, notice *pgconn.Notice) {
		var purpose string
		switch {
		case strings.Contains(notice.Message, "Query Text: CREATE TEMP TABLE pg_temp.mp_import_deletes"):
			purpose = "victims"
		case strings.Contains(notice.Message, "Query Text: DELETE FROM \"reg_sub_offer\""):
			purpose = "delete"
		case strings.Contains(notice.Message, "Query Text: WITH picked AS MATERIALIZED"):
			purpose = "upsert"
		default:
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if _, exists := plans[purpose]; !exists {
			plans[purpose] = notice.Message
		}
	}
	pool, err := pgxpool.NewWithConfig(f.ctx, cfg)
	require.NoError(t, err)
	defer pool.Close()
	ctx := tenant.WithTxManager(f.ctx, postgres.NewTxManagerFromRawPool(pool))
	type writer struct {
		err  error
		wait time.Duration
	}
	written := make(chan writer, 1)
	onLocked := func() {
		go func() {
			started := time.Now()
			err := f.offer.Set(f.ctx, f.offerRecord("parallel", 91))
			written <- writer{err: err, wait: time.Since(started)}
		}()
		f.waitForLock("pg_advisory_xact_lock_shared")
	}
	open := f.worker.loader.Stage
	phases := make(map[string]time.Duration)
	baseline := importPeakRSS(t)
	last, name := time.Now(), "reading"
	phase := func(next string) {
		phases[name] = time.Since(last)
		last, name = time.Now(), next
	}
	f.worker.loader.Stage = func(ctx context.Context, plan registerimport.Plan) (registerimport.Stage, error) {
		stage, err := open(ctx, plan)
		return measuredImportStage{Stage: stage, phase: phase, onLocked: onLocked}, err
	}
	// Reading and checking a million rows under -race can exceed the short
	// barrier timeout. Bound the whole import and run only the writer in parallel.
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	worked, err := f.worker.RunOne(ctx)
	require.NoError(t, ctx.Err(), "million-row import timed out during %s", name)
	require.NoError(t, err)
	require.True(t, worked)
	phase("finished")
	job := f.job(uid)
	require.Equal(t, operation.Completed, job.Status, job.ErrorCode+" "+job.ErrorMessage)
	writerResult := receiveImport(t, written)
	require.EqualValues(t, count, f.result(job).Written)
	require.EqualValues(t, count/2, f.result(job).Deleted)
	require.EqualValues(t, 10_000, f.scalar("SELECT count(DISTINCT currency_id) FROM reg_sub_offer WHERE article <> 'parallel'"))
	status := 200
	if writerResult.err != nil {
		status = apperror.GetHTTPStatus(writerResult.err)
	}
	t.Logf("file=%d bytes phases=%v peak_before=%.1f MiB peak_after=%.1f MiB parallel Set=%s status=%d", size, phases, baseline, importPeakRSS(t), writerResult.wait, status)
	if writerResult.err == nil {
		require.EqualValues(t, 91, f.offerAt("parallel").Price)
	} else {
		app, ok := apperror.AsAppError(writerResult.err)
		require.True(t, ok)
		require.Equal(t, apperror.CodeImportInProgress, app.Code)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, name := range []string{"victims", "delete", "upsert"} {
		require.Contains(t, plans, name)
		t.Logf("%s plan:\n%s", name, plans[name])
	}
}

func importPeakRSS(t *testing.T) float64 {
	t.Helper()
	var usage syscall.Rusage
	require.NoError(t, syscall.Getrusage(syscall.RUSAGE_SELF, &usage))
	rss := usage.Maxrss
	if runtime.GOOS == "linux" {
		rss *= 1024
	}
	return float64(rss) / (1 << 20)
}
