package rate_feed

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/integrations"
	er "github.com/alex-bogatiuk/metapus/internal/domain/registers/exchange_rate"
	integrationhttp "github.com/alex-bogatiuk/metapus/internal/infrastructure/integrations"
)

func mapping(coin string) er.Mapping {
	return er.Mapping{Currency: er.CurrencyRef{ID: id.New()}, ExternalID: coin, IsActive: true, Version: 1}
}
func TestCoinGeckoFetcherLeavesAuthorizationToTheTransport(t *testing.T) {
	at := time.Now().UTC().Truncate(time.Second)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(r.Header.Values("x-cg-demo-api-key")) != 0 {
			t.Error("fetcher sent an authorization header without the integration transport")
		}
		if r.URL.Query().Get("precision") != "full" || r.URL.Query().Get("include_last_updated_at") != "true" || r.URL.Query().Get("vs_currencies") != "usd" {
			t.Error("invalid provider contract")
		}
		_, _ = fmt.Fprintf(w, `{"ok":{"usd":0.123456789123456789,"last_updated_at":%d},"future":{"usd":1,"last_updated_at":%d},"tiny":{"usd":0.0000000000000000001,"last_updated_at":%d},"nostamp":{"usd":1},"zero":{"usd":0,"last_updated_at":%d}}`, at.Unix(), at.Add(time.Hour).Unix(), at.Unix(), at.Unix())
	}))
	defer server.Close()
	f := NewCoinGeckoFetcher()
	f.baseURL = server.URL
	result := f.FetchRates(context.Background(), []er.Mapping{mapping("ok"), mapping("ok"), mapping("future"), mapping("tiny"), mapping("nostamp"), mapping("zero"), mapping("absent")}, 1000)
	require.Equal(t, 7, result.Requested)
	require.Len(t, result.Observations, 2)
	require.Len(t, result.Problems, 5)
	require.Equal(t, "0.123456789123456789", result.Observations[0].Rate.String())
}
func TestCoinGeckoBatchLimitAndFanout(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		coins := strings.Split(r.URL.Query().Get("ids"), ",")
		if len(coins) > 250 {
			t.Error("batch exceeds 250")
		}
		_, _ = fmt.Fprint(w, `{}`)
	}))
	defer server.Close()
	f := NewCoinGeckoFetcher()
	f.baseURL = server.URL
	var mappings []er.Mapping
	for i := range 251 {
		mappings = append(mappings, mapping(fmt.Sprintf("coin-%d", i)))
	}
	mappings = append(mappings, mappings[0])
	result := f.FetchRates(context.Background(), mappings, 60000)
	require.Equal(t, int32(2), calls.Load())
	require.Equal(t, 252, result.Requested)
	require.Empty(t, result.Observations)
	require.Len(t, result.Problems, 252)
}
func TestCoinGeckoRetryAndTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "1800")
		w.WriteHeader(429)
	}))
	defer server.Close()
	f := NewCoinGeckoFetcher()
	f.baseURL = server.URL
	result := f.FetchRates(context.Background(), []er.Mapping{mapping("tether")}, 30)
	require.NotNil(t, result.RetryAt)
	require.True(t, result.RetryAt.After(time.Now().Add(29*time.Minute)))
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer slow.Close()
	f.baseURL = slow.URL
	f.client.Timeout = 20 * time.Millisecond
	result = f.FetchRates(context.Background(), []er.Mapping{mapping("tether")}, 30)
	require.Empty(t, result.Observations)
	require.Len(t, result.Problems, 1)
	require.Equal(t, 15*time.Second, NewCoinGeckoFetcher().client.Timeout)
}

func TestCoinGeckoQuoteCacheAcrossTenants(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		ids := r.URL.Query().Get("ids")
		switch ids {
		case "bitcoin,tether":
			_, _ = fmt.Fprintf(w, `{"bitcoin":{"usd":65000,"last_updated_at":%d},"tether":{"usd":1,"last_updated_at":%d}}`, now.Unix(), now.Unix())
		case "ethereum":
			_, _ = fmt.Fprintf(w, `{"ethereum":{"usd":3200,"last_updated_at":%d}}`, now.Unix())
		default:
			_, _ = fmt.Fprintf(w, `{"bitcoin":{"usd":66000,"last_updated_at":%d}}`, now.Unix())
		}
	}))
	defer server.Close()

	f := NewCoinGeckoFetcher()
	f.baseURL = server.URL
	f.now = func() time.Time { return now }

	// Tenant 1 fetches bitcoin + tether -> 1 HTTP call
	res1 := f.FetchRates(context.Background(), []er.Mapping{mapping("bitcoin"), mapping("tether")}, 1000)
	require.Equal(t, int32(1), calls.Load())
	require.Len(t, res1.Observations, 2)

	// Tenant 2 fetches bitcoin + tether within TTL -> 0 additional HTTP calls
	now = now.Add(10 * time.Second)
	res2 := f.FetchRates(context.Background(), []er.Mapping{mapping("bitcoin"), mapping("tether")}, 1000)
	require.Equal(t, int32(1), calls.Load())
	require.Len(t, res2.Observations, 2)

	// Tenant 3 fetches bitcoin + ethereum within TTL -> only ethereum hits HTTP
	res3 := f.FetchRates(context.Background(), []er.Mapping{mapping("bitcoin"), mapping("ethereum")}, 1000)
	require.Equal(t, int32(2), calls.Load())
	require.Len(t, res3.Observations, 2)

	// After TTL expires, bitcoin is fetched again
	now = now.Add(31 * time.Second)
	res4 := f.FetchRates(context.Background(), []er.Mapping{mapping("bitcoin")}, 1000)
	require.Equal(t, int32(3), calls.Load())
	require.Len(t, res4.Observations, 1)
	require.Equal(t, "66000", res4.Observations[0].Rate.String())
}

func TestCoinGeckoNamesThePoolWhenNoRequestLeft(t *testing.T) {
	now := time.Now().UTC()
	retryAt := now.Add(time.Hour)
	for _, tt := range []struct {
		name      string
		give      error
		wantRetry *time.Time
		wantText  string
	}{
		{name: "exhausted accounts", give: &integrations.PoolUnavailableError{Reason: integrations.Exhausted, RetryAt: retryAt}, wantRetry: &retryAt, wantText: "Нет доступных аккаунтов интеграции"},
		{name: "past retry time", give: &integrations.PoolUnavailableError{RetryAt: now.Add(-time.Minute)}, wantText: "Нет доступных аккаунтов интеграции"},
		{name: "disabled pool behind the transport", give: fmt.Errorf("transport: %w", fmt.Errorf("%w: account selection failed", integrationhttp.ErrUnavailable)), wantText: errPoolUnavailable.Error()},
		{name: "disabled pool before the request", give: fmt.Errorf("Пул интеграции отсутствует или отключён"), wantText: errPoolUnavailable.Error()},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := NewCoinGeckoFetcher()
			f.now = func() time.Time { return now }
			m := mapping("tether")
			result := f.PoolUnavailable([]er.Mapping{m}, tt.give)
			require.Empty(t, result.Observations)
			require.Equal(t, 1, result.Requested)
			require.Equal(t, tt.wantRetry, result.RetryAt)
			require.Len(t, result.Problems, 1)
			require.Equal(t, &m.Currency.ID, result.Problems[0].CurrencyID)
			require.Equal(t, "provider_error", result.Problems[0].Code)
			require.Contains(t, result.Problems[0].Message, tt.wantText)
		})
	}
	t.Run("no mappings", func(t *testing.T) {
		result := NewCoinGeckoFetcher().PoolUnavailable(nil, &integrations.PoolUnavailableError{})
		require.Len(t, result.Problems, 1)
		require.Nil(t, result.Problems[0].CurrencyID)
	})
}
