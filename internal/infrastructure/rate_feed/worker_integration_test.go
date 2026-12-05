//go:build integration

package rate_feed

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/domain/integrations"
	er "github.com/alex-bogatiuk/metapus/internal/domain/registers/exchange_rate"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/catalog_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/integration_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/migration"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/register_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
)

type rateWorkerFixture struct {
	ctx       context.Context
	db        *pgxpool.Pool
	source    id.ID
	base      er.CurrencyRef
	worker    *Worker
	repo      *register_repo.ExchangeRateRepo
	now       time.Time
	transport *coinGeckoRecorder
}

type coinGeckoRecorder struct {
	keys    []string
	respond func(*http.Request) (*http.Response, error)
}

func (r *coinGeckoRecorder) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != "https" || req.URL.Host != "api.coingecko.com" || req.URL.Path != "/api/v3/simple/price" {
		return nil, fmt.Errorf("unexpected CoinGecko request URL: %s", req.URL)
	}
	r.keys = append(r.keys, req.Header.Get("x-cg-demo-api-key"))
	return r.respond(req)
}

func coinGeckoResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

func newRateWorkerFixture(t *testing.T) *rateWorkerFixture {
	t.Helper()
	t.Setenv("AUTOMATION_ENCRYPTION_KEY", "0123456789abcdef0123456789abcdef")
	dsn := testsupport.ExchangeRateDSN(t)
	output, err := migration.RunAll(dsn)
	require.NoError(t, err, output)
	ctx := t.Context()
	db, err := pgxpool.New(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(db.Close)
	ctx = tenant.WithTxManager(ctx, postgres.NewTxManagerFromRawPool(db))
	ctx = appctx.WithUser(ctx, &appctx.UserContext{UserID: id.New().String(), Permissions: []string{"catalog:rate_source:update"}})
	source := id.New()
	_, err = db.Exec(ctx, `INSERT INTO cat_rate_sources(id,code,name,source_type) VALUES($1,'CG','Worker fixture','coingecko')`, source)
	require.NoError(t, err)
	_, err = db.Exec(ctx, `INSERT INTO cat_currencies(code,name,iso_code,symbol) VALUES('USD','US Dollar','USD','$'),('USDT','Tether','USDT','USDT'),('BTC','Bitcoin','BTC','BTC') ON CONFLICT DO NOTHING`)
	require.NoError(t, err)
	repo := register_repo.NewExchangeRateRepo()
	cfg, err := repo.LoadConfiguration(ctx)
	require.NoError(t, err)
	f := &rateWorkerFixture{ctx: ctx, db: db, source: source, base: cfg.BaseCurrency, repo: repo, now: time.Now().UTC()}
	f.transport = &coinGeckoRecorder{respond: func(*http.Request) (*http.Response, error) {
		stamp := f.now.Add(-time.Minute).Unix()
		return coinGeckoResponse(http.StatusOK, fmt.Sprintf(`{"tether":{"usd":0.999712345678912345,"last_updated_at":%d},"bitcoin":{"usd":"bad","last_updated_at":%d}}`, stamp, stamp)), nil
	}}
	fetcher := NewCoinGeckoFetcher()
	fetcher.client.Transport = f.transport
	fetcher.now = func() time.Time { return f.now }
	f.worker = &Worker{repo: repo, fetcher: fetcher}
	return f
}

func (f *rateWorkerFixture) selectSource(t *testing.T) {
	t.Helper()
	_, err := f.db.Exec(f.ctx, `UPDATE sys_settings SET exchange_rates=jsonb_build_object('sourceId',$1::text),version=version+1`, f.source)
	require.NoError(t, err)
}

func (f *rateWorkerFixture) addMapping(t *testing.T, code, external string) er.Mapping {
	t.Helper()
	var currency id.ID
	require.NoError(t, f.db.QueryRow(f.ctx, `SELECT id FROM cat_currencies WHERE iso_code=$1`, code).Scan(&currency))
	m, err := f.repo.PutMapping(f.ctx, er.Mapping{
		Currency: er.CurrencyRef{ID: currency}, BaseCurrency: f.base, SourceID: f.source, ExternalID: external, IsActive: true,
	}, 0)
	require.NoError(t, err)
	return m
}

func (f *rateWorkerFixture) due(t *testing.T) {
	t.Helper()
	_, err := f.db.Exec(f.ctx, `UPDATE sys_rate_feed_state SET next_run_at=clock_timestamp()-interval '1 second' WHERE rate_source_id=$1`, f.source)
	require.NoError(t, err)
}

func (f *rateWorkerFixture) state(t *testing.T) er.FeedState {
	t.Helper()
	state, err := f.repo.FeedState(f.ctx, f.source, f.base.ID)
	require.NoError(t, err)
	return state
}

func (f *rateWorkerFixture) updatePool(t *testing.T, body string) {
	t.Helper()
	var request dto.UpdateRateSourceRequest
	require.NoError(t, json.Unmarshal([]byte(body), &request))
	require.NoError(t, postgres.MustGetTxManager(f.ctx).RunInTransaction(f.ctx, func(ctx context.Context) error {
		repo := catalog_repo.NewRateSourceRepo()
		source, err := repo.GetByID(ctx, f.source)
		if err != nil {
			return err
		}
		request.Code, request.Name, request.SourceType = source.Code, source.Name, string(source.SourceType)
		request.RateLimitRPM, request.Version, request.IsActive = source.RateLimitRPM, source.Version, source.IsActive
		request.ApplyTo(source)
		return repo.Update(ctx, source)
	}))
}

func (f *rateWorkerFixture) createPool(t *testing.T, keys ...string) *integrations.Pool {
	t.Helper()
	accounts := catalog_repo.NewIntegrationAccountRepo()
	pool := integrations.NewPool("CG-POOL", "CoinGecko pool")
	pool.Provider = integrations.CoinGeckoDemo
	require.NoError(t, postgres.MustGetTxManager(f.ctx).RunInTransaction(f.ctx, func(ctx context.Context) error {
		for i, key := range keys {
			account := integrations.NewAccount(fmt.Sprintf("CG-%d", i), "CoinGecko account")
			account.Provider = pool.Provider
			if err := prepareCoinGeckoKey(ctx, accounts, account, key); err != nil {
				return err
			}
			if err := accounts.Create(ctx, account); err != nil {
				return err
			}
			pool.AccountIDs = append(pool.AccountIDs, account.ID)
		}
		return catalog_repo.NewIntegrationPoolRepo().Create(ctx, pool)
	}))
	f.updatePool(t, fmt.Sprintf(`{"integrationPoolId":%q}`, pool.ID.String()))
	return pool
}

func prepareCoinGeckoKey(ctx context.Context, repo *catalog_repo.IntegrationAccountRepo, account *integrations.Account, key string) error {
	definition, err := _feedCatalog.Require(account.Provider)
	if err != nil {
		return err
	}
	account.PendingCredentials = &integrations.Credentials{Keys: []integrations.NamedKey{{Name: "default", Value: key}}}
	return repo.Prepare(ctx, account, definition)
}

func TestRateWorkerReportsAMissingPool(t *testing.T) {
	assertMissingPool := func(t *testing.T, f *rateWorkerFixture, requested int) {
		t.Helper()
		work, err := f.worker.doFetch(f.ctx)
		require.Error(t, err)
		require.Zero(t, work)
		state := f.state(t)
		require.Equal(t, "failed", state.Status)
		require.Equal(t, requested, state.Requested)
		require.Zero(t, state.Received)
		require.Equal(t, []er.Problem{{
			Code: "integration_pool_missing", Message: "У источника CoinGecko не выбран пул аккаунтов",
		}}, state.Problems)
	}

	t.Run("selected and due", func(t *testing.T) {
		f := newRateWorkerFixture(t)
		f.selectSource(t)
		assertMissingPool(t, f, 0)
		require.Empty(t, f.transport.keys)
		f.addMapping(t, "USDT", "tether")
		lastAttempt := f.state(t).LastAttemptAt
		work, err := f.worker.doFetch(f.ctx)
		require.NoError(t, err)
		require.Zero(t, work)
		require.Equal(t, lastAttempt, f.state(t).LastAttemptAt, "a scheduled future attempt is left alone")
		f.due(t)
		assertMissingPool(t, f, 1)
		require.Empty(t, f.transport.keys)
	})

	for _, tt := range []struct {
		name          string
		giveSelection bool
	}{
		{name: "unselected"},
		{name: "disabled", giveSelection: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newRateWorkerFixture(t)
			f.addMapping(t, "USDT", "tether")
			if tt.giveSelection {
				f.selectSource(t)
				_, err := f.db.Exec(f.ctx, `UPDATE cat_rate_sources SET is_active=false WHERE id=$1`, f.source)
				require.NoError(t, err)
			}
			work, err := f.worker.doFetch(f.ctx)
			require.NoError(t, err)
			require.Zero(t, work)
			require.Empty(t, f.transport.keys)
			state := f.state(t)
			require.Equal(t, "idle", state.Status)
			require.Empty(t, state.Problems)
		})
	}

	t.Run("pool cleared while the quote is cached", func(t *testing.T) {
		f := newRateWorkerFixture(t)
		f.selectSource(t)
		f.addMapping(t, "USDT", "tether")
		f.createPool(t, "test-demo-key")
		work, err := f.worker.doFetch(f.ctx)
		require.NoError(t, err)
		require.Equal(t, 1, work)
		require.Equal(t, "succeeded", f.state(t).Status)
		require.Equal(t, []string{"test-demo-key"}, f.transport.keys)
		// Make another attempt due without advancing the fetcher's clock.
		f.due(t)
		work, err = f.worker.doFetch(f.ctx)
		require.NoError(t, err)
		require.Equal(t, 1, work)
		require.Len(t, f.transport.keys, 1, "the fresh quote was served by the cache")
		f.updatePool(t, `{"integrationPoolId":null}`)
		cfg, err := f.repo.LoadConfiguration(f.ctx)
		require.NoError(t, err)
		require.Nil(t, cfg.IntegrationPoolID)
		f.due(t)
		assertMissingPool(t, f, 1)
		require.Len(t, f.transport.keys, 1)
	})
}

func TestRateWorkerReloadsConfigurationAndPreservesPartialResults(t *testing.T) {
	f := newRateWorkerFixture(t)
	f.selectSource(t)
	pool := f.createPool(t, "test-demo-key", "second-demo-key")
	_, err := f.worker.doFetch(f.ctx)
	require.NoError(t, err)
	require.Empty(t, f.transport.keys, "no mappings at startup")

	m := f.addMapping(t, "USDT", "tether")
	f.addMapping(t, "BTC", "bitcoin")
	f.due(t)
	_, err = f.worker.doFetch(f.ctx)
	require.Error(t, err, "partial response is recorded as a worker diagnostic")
	require.Equal(t, []string{"test-demo-key"}, f.transport.keys)
	state := f.state(t)
	require.Equal(t, "partial", state.Status)
	require.Equal(t, 2, state.Requested)
	require.Equal(t, 1, state.Received)
	require.Equal(t, 1, state.Inserted)
	require.Equal(t, 1, state.Rejected)
	history, err := f.repo.History(f.ctx, er.HistoryFilter{CurrencyID: m.Currency.ID, BaseCurrencyID: f.base.ID, SourceID: &f.source, From: f.now.Add(-time.Hour), To: f.now, Limit: 100})
	require.NoError(t, err)
	require.Len(t, history, 1)
	require.Equal(t, "0.999712345678912345", history[0].Rate.String())

	require.NoError(t, postgres.MustGetTxManager(f.ctx).RunInTransaction(f.ctx, func(ctx context.Context) error {
		accounts := catalog_repo.NewIntegrationAccountRepo()
		a, err := accounts.GetByID(ctx, pool.AccountIDs[0])
		if err != nil {
			return err
		}
		if err = prepareCoinGeckoKey(ctx, accounts, a, "rotated-demo-key"); err != nil {
			return err
		}
		return accounts.Update(ctx, a)
	}))
	f.now = f.now.Add(_quoteCacheTTL)
	f.due(t)
	_, err = f.worker.doFetch(f.ctx)
	require.Error(t, err, "partial response remains diagnostic after credential rotation")
	require.Equal(t, []string{"test-demo-key", "rotated-demo-key"}, f.transport.keys)
	state = f.state(t)
	require.Equal(t, "partial", state.Status)
	require.Equal(t, 1, state.Received)
	require.Equal(t, 1, state.Inserted)

	f.now = f.now.Add(_quoteCacheTTL)
	f.due(t)
	started, release := make(chan struct{}), make(chan struct{})
	respond := f.transport.respond
	f.transport.respond = func(req *http.Request) (*http.Response, error) {
		select {
		case started <- struct{}{}:
		case <-req.Context().Done():
			return nil, req.Context().Err()
		}
		select {
		case <-release:
			return respond(req)
		case <-req.Context().Done():
			return nil, req.Context().Err()
		}
	}
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	completed := make(chan error, 1)
	go func() { _, err := f.worker.doFetch(ctx); completed <- err }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("fetch did not start")
	}
	second := &Worker{repo: f.repo, fetcher: f.worker.fetcher}
	work, err := second.doFetch(f.ctx)
	require.NoError(t, err)
	require.Zero(t, work)
	m.ExternalID = "usd-coin"
	_, err = f.repo.PutMapping(f.ctx, m, m.Version)
	require.NoError(t, err)
	close(release)
	require.Error(t, <-completed)
	state = f.state(t)
	require.Zero(t, state.Inserted)
	require.Equal(t, 2, state.Rejected)
}

func TestRateWorkerKeepsTheRetryAfterOfAnExhaustedPool(t *testing.T) {
	f := newRateWorkerFixture(t)
	f.selectSource(t)
	m := f.addMapping(t, "USDT", "tether")
	pool := f.createPool(t, "test-demo-key")

	_, err := f.worker.doFetch(f.ctx)
	require.NoError(t, err)
	f.now = f.now.Add(_quoteCacheTTL)
	f.due(t)
	f.transport.respond = func(*http.Request) (*http.Response, error) {
		response := coinGeckoResponse(http.StatusTooManyRequests, `{}`)
		response.Header.Set("Retry-After", "1800")
		return response, nil
	}
	before := time.Now()
	_, err = f.worker.doFetch(f.ctx)
	require.Error(t, err)
	after := time.Now()
	require.Len(t, f.transport.keys, 2, "one successful request and one 429")
	state := f.state(t)
	require.Equal(t, "failed", state.Status)
	require.Len(t, state.Problems, 1)
	require.Equal(t, "provider_error", state.Problems[0].Code)
	require.Contains(t, state.Problems[0].Message, "INTEGRATION_POOL_UNAVAILABLE")
	require.False(t, state.NextRunAt.Before(before.Add(30*time.Minute)), state.NextRunAt)
	require.False(t, state.NextRunAt.After(after.Add(30*time.Minute)), state.NextRunAt)
	cfg, err := f.repo.LoadConfiguration(f.ctx)
	require.NoError(t, err)
	selected, err := er.NewService(f.repo).ResolveBatch(f.ctx, cfg, []id.ID{m.Currency.ID}, time.Now())
	require.NoError(t, err)
	require.Equal(t, er.StatusFresh, selected[m.Currency.ID].Status, "an HTTP error leaves the saved quote usable")

	f.due(t)
	_, err = f.worker.doFetch(f.ctx)
	require.Error(t, err)
	require.Len(t, f.transport.keys, 2, "a pool with no usable account makes no outbound request")
	blocked := f.state(t)
	require.Equal(t, "failed", blocked.Status)
	require.Equal(t, state.Problems, blocked.Problems)
	require.Equal(t, state.NextRunAt, blocked.NextRunAt)

	_, err = f.db.Exec(f.ctx, `UPDATE cat_integration_accounts SET is_active=false WHERE id=$1`, pool.AccountIDs[0])
	require.NoError(t, err)
	f.due(t)
	before = time.Now()
	_, err = f.worker.doFetch(f.ctx)
	require.Error(t, err)
	after = time.Now()
	require.Len(t, f.transport.keys, 2, "an inactive account makes no outbound request")
	inactive := f.state(t)
	require.Equal(t, "failed", inactive.Status)
	require.Equal(t, state.Problems, inactive.Problems)
	require.False(t, inactive.NextRunAt.Before(before.Add(er.FetchInterval)), inactive.NextRunAt)
	require.False(t, inactive.NextRunAt.After(after.Add(er.FetchInterval)), inactive.NextRunAt)
}

func TestRateWorkerFailsOnAnUnusablePoolEvenWhenTheCacheAnswers(t *testing.T) {
	for _, tt := range []struct {
		name        string
		warm        bool
		partial     bool
		disable     string
		wantMessage string
	}{
		{name: "partly cached, inactive account", warm: true, partial: true, disable: `UPDATE cat_integration_accounts SET is_active=false WHERE id=$1`, wantMessage: "INTEGRATION_POOL_UNAVAILABLE"},
		{name: "cached quote, inactive account", warm: true, disable: `UPDATE cat_integration_accounts SET is_active=false WHERE id=$1`, wantMessage: "INTEGRATION_POOL_UNAVAILABLE"},
		{name: "cached quote, disabled pool", warm: true, disable: `UPDATE cat_integration_pools SET is_active=false WHERE id=$1`, wantMessage: errPoolUnavailable.Error()},
		{name: "cold cache, disabled pool", disable: `UPDATE cat_integration_pools SET is_active=false WHERE id=$1`, wantMessage: errPoolUnavailable.Error()},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newRateWorkerFixture(t)
			f.selectSource(t)
			f.addMapping(t, "USDT", "tether")
			requested := 1
			if tt.partial {
				// The fixture's bitcoin price is invalid, so only tether is cached.
				f.addMapping(t, "BTC", "bitcoin")
				requested = 2
			}
			pool := f.createPool(t, "test-demo-key")
			calls := 0
			var lastSuccess *time.Time
			if tt.warm {
				_, err := f.worker.doFetch(f.ctx)
				require.Equal(t, tt.partial, err != nil, err)
				calls = 1
				lastSuccess = f.state(t).LastSuccessAt
				require.NotNil(t, lastSuccess)
			}
			target := pool.ID
			if strings.Contains(tt.disable, "cat_integration_accounts") {
				target = pool.AccountIDs[0]
			}
			_, err := f.db.Exec(f.ctx, tt.disable, target)
			require.NoError(t, err)
			// The fetcher's clock stays put: a warm quote is still inside its TTL.
			f.due(t)
			_, err = f.worker.doFetch(f.ctx)
			require.Error(t, err)
			require.Len(t, f.transport.keys, calls, "an unusable pool makes no outbound request")
			state := f.state(t)
			require.Equal(t, "failed", state.Status)
			require.Zero(t, state.Received)
			require.Len(t, state.Problems, requested)
			for _, problem := range state.Problems {
				require.Equal(t, "provider_error", problem.Code)
				require.Contains(t, problem.Message, tt.wantMessage)
			}
			require.Equal(t, lastSuccess, state.LastSuccessAt)
		})
	}
}

func TestRateWorkerChecksThePoolWithoutTakingItsAccount(t *testing.T) {
	f := newRateWorkerFixture(t)
	f.selectSource(t)
	f.addMapping(t, "USDT", "tether")
	pool := f.createPool(t, "test-demo-key")
	_, err := f.worker.doFetch(f.ctx)
	require.NoError(t, err)
	require.Len(t, f.transport.keys, 1)

	// The only account is recovering: its exhaustion ended and its probe lease is free.
	account := pool.AccountIDs[0]
	_, err = f.db.Exec(f.ctx, `INSERT INTO sys_integration_account_state(account_id,period_start,period_end,exhausted_until) VALUES($1,date_trunc('month',clock_timestamp()),date_trunc('month',clock_timestamp())+interval '1 month',clock_timestamp()-interval '1 minute')
		ON CONFLICT (account_id) DO UPDATE SET exhausted_until=EXCLUDED.exhausted_until,probe_lease_until=NULL`, account)
	require.NoError(t, err)
	type poolState struct {
		AccountID        *id.ID
		Position         int
		SelectionVersion int64
		ProbeLeaseUntil  *time.Time
	}
	read := func() poolState {
		var s poolState
		require.NoError(t, f.db.QueryRow(f.ctx, `SELECT p.account_id,p.position,p.selection_version,a.probe_lease_until FROM sys_integration_pool_state p, sys_integration_account_state a WHERE p.pool_id=$1 AND a.account_id=$2`, pool.ID, account).Scan(&s.AccountID, &s.Position, &s.SelectionVersion, &s.ProbeLeaseUntil))
		return s
	}
	before := read()
	require.Nil(t, before.ProbeLeaseUntil)

	f.due(t)
	work, err := f.worker.doFetch(f.ctx)
	require.NoError(t, err)
	require.Equal(t, 1, work)
	require.Len(t, f.transport.keys, 1, "the cache answered")
	require.Equal(t, "succeeded", f.state(t).Status)
	require.Equal(t, before, read(), "the pool check moved no cursor and took no probe lease")

	// The next request still gets the recovering account.
	f.addMapping(t, "BTC", "bitcoin")
	f.due(t)
	_, err = f.worker.doFetch(f.ctx)
	require.Error(t, err, "the fixture's bitcoin price is invalid")
	require.Equal(t, []string{"test-demo-key", "test-demo-key"}, f.transport.keys)
	require.Equal(t, "partial", f.state(t).Status)
}

func TestRateWorkerKeepsCachedQuotesWhenTheProviderThrottles(t *testing.T) {
	f := newRateWorkerFixture(t)
	f.selectSource(t)
	tether := f.addMapping(t, "USDT", "tether")
	f.addMapping(t, "BTC", "bitcoin")
	f.createPool(t, "test-demo-key")
	_, err := f.worker.doFetch(f.ctx)
	require.Error(t, err, "the fixture's bitcoin price is invalid, so only tether is cached")
	require.Len(t, f.transport.keys, 1)

	f.transport.respond = func(*http.Request) (*http.Response, error) {
		response := coinGeckoResponse(http.StatusTooManyRequests, `{}`)
		response.Header.Set("Retry-After", "1800")
		return response, nil
	}
	f.due(t)
	before := time.Now()
	_, err = f.worker.doFetch(f.ctx)
	require.Error(t, err)
	after := time.Now()
	require.Len(t, f.transport.keys, 2, "bitcoin went to CoinGecko once")
	state := f.state(t)
	require.Equal(t, "partial", state.Status)
	require.Equal(t, 1, state.Received)
	require.Len(t, state.Problems, 1)
	require.NotEqual(t, tether.Currency.ID, *state.Problems[0].CurrencyID)
	require.False(t, state.NextRunAt.Before(before.Add(30*time.Minute)), state.NextRunAt)
	require.False(t, state.NextRunAt.After(after.Add(30*time.Minute)), state.NextRunAt)
}

func TestRateWorkerChecksAFreshPoolFromItsFirstAccount(t *testing.T) {
	f := newRateWorkerFixture(t)
	f.selectSource(t)
	f.addMapping(t, "USDT", "tether")
	pool := f.createPool(t, "first-key", "second-key")
	// Only the second account is unusable: its credentials no longer decrypt.
	_, err := f.db.Exec(f.ctx, `UPDATE cat_integration_accounts SET credentials_enc='\x00'::bytea WHERE id=$1`, pool.AccountIDs[1])
	require.NoError(t, err)
	stateRows := func() int {
		var n int
		require.NoError(t, f.db.QueryRow(f.ctx, `SELECT count(*) FROM sys_integration_pool_state WHERE pool_id=$1`, pool.ID).Scan(&n))
		return n
	}
	require.Zero(t, stateRows(), "a fresh pool has no selection state")

	runtime := integration_repo.NewRuntime(_feedCatalog)
	require.NoError(t, runtime.Available(f.ctx, pool.ID, "default", integrations.CoinGeckoDemo))
	require.Zero(t, stateRows(), "the check writes nothing")

	work, err := f.worker.doFetch(f.ctx)
	require.NoError(t, err)
	require.Equal(t, 1, work)
	require.Equal(t, []string{"first-key"}, f.transport.keys, "Select starts from the same first account")
}
