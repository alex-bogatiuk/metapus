package rate_feed

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shopspring/decimal"

	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/domain/integrations"
	er "github.com/alex-bogatiuk/metapus/internal/domain/registers/exchange_rate"
	integrationhttp "github.com/alex-bogatiuk/metapus/internal/infrastructure/integrations"
)

const (
	_coingeckoBaseURL = "https://api.coingecko.com/api/v3"
	_httpTimeout      = 15 * time.Second
	_maxBatch         = 250
	_quoteCacheTTL    = 30 * time.Second
)

type cachedCoinQuote struct {
	rate              decimal.Decimal
	providerUpdatedAt time.Time
	receivedAt        time.Time
	expiresAt         time.Time
}

type coinQuoteCache struct {
	mu      sync.Mutex
	entries map[string]cachedCoinQuote
}

type CoinGeckoFetcher struct {
	client  *http.Client
	baseURL string
	now     func() time.Time
	cache   *coinQuoteCache
}

var errPoolUnavailable = errors.New("пул аккаунтов CoinGecko отсутствует или недоступен")

func NewCoinGeckoFetcher() *CoinGeckoFetcher {
	return &CoinGeckoFetcher{
		client:  &http.Client{Timeout: _httpTimeout},
		baseURL: _coingeckoBaseURL,
		now:     func() time.Time { return time.Now().UTC() },
		cache:   &coinQuoteCache{entries: make(map[string]cachedCoinQuote)},
	}
}

func (f *CoinGeckoFetcher) FetchRates(ctx context.Context, mappings []er.Mapping, rpm int) er.FetchResult {
	result := er.FetchResult{Observations: make([]er.Observation, 0, len(mappings)), Problems: []er.Problem{}, Requested: len(mappings)}
	lookup := make(map[string][]er.Mapping, len(mappings))
	for _, m := range mappings {
		lookup[m.ExternalID] = append(lookup[m.ExternalID], m)
	}
	now := f.now()
	ids := make([]string, 0, len(lookup))
	if f.cache != nil {
		f.cache.mu.Lock()
		for k := range lookup {
			if cached, ok := f.cache.entries[f.baseURL+"\x00"+k]; ok && now.Before(cached.expiresAt) {
				for _, m := range lookup[k] {
					result.Observations = append(result.Observations, er.Observation{
						Mapping:           m,
						Rate:              cached.rate,
						ProviderUpdatedAt: cached.providerUpdatedAt,
						ReceivedAt:        cached.receivedAt,
					})
				}
				continue
			}
			ids = append(ids, k)
		}
		f.cache.mu.Unlock()
	} else {
		for k := range lookup {
			ids = append(ids, k)
		}
	}
	if len(ids) == 0 {
		return result
	}
	sort.Strings(ids)
	var next time.Time
	for start := 0; start < len(ids); start += _maxBatch {
		if !waitUntil(ctx, next) {
			result.Problems = append(result.Problems, er.Problem{Code: "cancelled", Message: "Получение остановлено"})
			break
		}
		batch := ids[start:min(start+_maxBatch, len(ids))]
		raw, received, retry, err := f.fetchBatch(ctx, batch)
		next = time.Now().Add(time.Minute / time.Duration(max(1, rpm)))
		if retry != nil {
			result.RetryAt = retry
		}
		if err != nil {
			for _, coin := range batch {
				for _, m := range lookup[coin] {
					cid := m.Currency.ID
					result.Problems = append(result.Problems, er.Problem{CurrencyID: &cid, Code: "provider_error", Message: err.Error()})
				}
			}
			if retry != nil || ctx.Err() != nil {
				break
			}
			continue
		}
		for _, coin := range batch {
			var prices map[string]json.Number
			pairErr := json.Unmarshal(raw[coin], &prices)
			price, priceErr := decimal.NewFromString(prices["usd"].String())
			stamp, stampErr := prices["last_updated_at"].Int64()
			updated := time.Unix(stamp, 0).UTC()
			code, message := "", ""
			switch {
			case len(raw[coin]) == 0:
				code, message = "pair_missing", "Провайдер не вернул цену"
			case pairErr != nil:
				code, message = "invalid_pair", "Провайдер вернул некорректные данные пары"
			case stampErr != nil || stamp <= 0 || updated.After(received):
				code, message = "invalid_timestamp", "Провайдер вернул некорректное время котировки"
			case priceErr != nil:
				code, message = "invalid_price", "Провайдер вернул некорректную цену"
			default:
				if err := er.ValidatePrice(price, 1); err != nil {
					code, message = "invalid_price", err.Error()
				}
			}
			if code == "" && f.cache != nil {
				f.cache.mu.Lock()
				f.cache.entries[f.baseURL+"\x00"+coin] = cachedCoinQuote{
					rate:              price,
					providerUpdatedAt: updated,
					receivedAt:        received,
					expiresAt:         received.Add(_quoteCacheTTL),
				}
				f.cache.mu.Unlock()
			}
			for _, m := range lookup[coin] {
				if code != "" {
					cid := m.Currency.ID
					result.Problems = append(result.Problems, er.Problem{CurrencyID: &cid, Code: code, Message: message})
					continue
				}
				result.Observations = append(result.Observations, er.Observation{Mapping: m, Rate: price, ProviderUpdatedAt: updated, ReceivedAt: received})
			}
		}
	}
	return result
}
func waitUntil(ctx context.Context, at time.Time) bool {
	if err := ctx.Err(); err != nil {
		return false
	}
	delay := time.Until(at)
	if delay <= 0 {
		return true
	}
	t := time.NewTimer(delay)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
func (f *CoinGeckoFetcher) fetchBatch(ctx context.Context, ids []string) (map[string]json.RawMessage, time.Time, *time.Time, error) {
	u, err := url.Parse(f.baseURL + "/simple/price")
	if err != nil {
		return nil, time.Time{}, nil, fmt.Errorf("некорректный адрес провайдера")
	}
	q := u.Query()
	q.Set("ids", strings.Join(ids, ","))
	q.Set("vs_currencies", "usd")
	q.Set("include_last_updated_at", "true")
	q.Set("precision", "full")
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, time.Time{}, nil, fmt.Errorf("не удалось создать запрос провайдера")
	}
	req.Header.Set("Accept", "application/json")
	resp, err := f.client.Do(req)
	if err != nil {
		if retry, reason, ok := f.poolFailure(err); ok {
			return nil, time.Time{}, retry, reason
		}
		return nil, time.Time{}, nil, fmt.Errorf("не удалось получить ответ CoinGecko")
	}
	defer func() { _ = resp.Body.Close() }()
	received := f.now()
	if resp.StatusCode != http.StatusOK {
		var retry *time.Time
		if resp.StatusCode == http.StatusTooManyRequests {
			t := received.Add(er.FetchInterval)
			if seconds, e := strconv.ParseInt(resp.Header.Get("Retry-After"), 10, 32); e == nil && seconds > 0 {
				t = received.Add(time.Duration(seconds) * time.Second)
			} else if parsed, e := http.ParseTime(resp.Header.Get("Retry-After")); e == nil {
				t = parsed
			}
			retry = &t
		}
		return nil, received, retry, fmt.Errorf("CoinGecko: HTTP %d", resp.StatusCode)
	}
	const maxBody = 4 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil || len(body) > maxBody {
		return nil, received, nil, fmt.Errorf("не удалось прочитать ответ CoinGecko")
	}
	received = f.now()
	var raw map[string]json.RawMessage
	if err = json.Unmarshal(body, &raw); err != nil {
		return nil, received, nil, fmt.Errorf("некорректный ответ CoinGecko")
	}
	return raw, received, nil, nil
}

// PoolUnavailable fails every pair of an attempt whose pool has no usable
// account. The shared cache is not consulted: its quotes were paid for by other
// pools and count only for a source that could make the request itself.
func (f *CoinGeckoFetcher) PoolUnavailable(mappings []er.Mapping, err error) er.FetchResult {
	retry, reason, ok := f.poolFailure(err)
	if !ok {
		reason = errPoolUnavailable
	}
	result := er.FetchResult{Observations: []er.Observation{}, Problems: []er.Problem{}, Requested: len(mappings), RetryAt: retry}
	for _, m := range mappings {
		cid := m.Currency.ID
		result.Problems = append(result.Problems, er.Problem{CurrencyID: &cid, Code: "provider_error", Message: reason.Error()})
	}
	if len(mappings) == 0 {
		result.Problems = append(result.Problems, er.Problem{Code: "provider_error", Message: reason.Error()})
	}
	return result
}

// poolFailure recognises a failure to obtain an account of the source's pool:
// no request reached CoinGecko, so the message names the pool, not the provider.
func (f *CoinGeckoFetcher) poolFailure(err error) (*time.Time, error, bool) {
	var unavailable *integrations.PoolUnavailableError
	if errors.As(err, &unavailable) {
		var retry *time.Time
		if unavailable.RetryAt.After(f.now()) {
			retry = &unavailable.RetryAt
		}
		return retry, unavailable.Unwrap(), true
	}
	if errors.Is(err, integrationhttp.ErrUnavailable) {
		return nil, errPoolUnavailable, true
	}
	return nil, nil, false
}
