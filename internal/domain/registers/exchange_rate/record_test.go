package exchange_rate

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
)

// Every field of the record can be hidden, and hiding it removes exactly its
// key from the response.
func TestQuoteRestrictLeavesOutHiddenFields(t *testing.T) {
	now := time.Now()
	full := Quote{ID: id.New(), Currency: CurrencyRef{ID: id.New()}, BaseCurrency: CurrencyRef{ID: id.New()}, Source: SourceRef{ID: id.New()},
		Rate: decimal.RequireFromString("0.5"), Multiplier: 1, ProviderUpdatedAt: now, ReceivedAt: now, RecordedAt: now, Version: 1, MappingVersion: 1, FeedAttemptID: id.New()}
	keys := func(q Quote) map[string]json.RawMessage {
		raw, err := json.Marshal(q)
		require.NoError(t, err)
		out := map[string]json.RawMessage{}
		require.NoError(t, json.Unmarshal(raw, &out))
		return out
	}
	quoteKeys := map[string]string{"currencyId": "currency", "baseCurrencyId": "baseCurrency", "rateSourceId": "source"}
	record := reflect.TypeFor[Record]()
	require.Len(t, keys(full), record.NumField())
	for field := range record.Fields() {
		hidden, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		if hidden == "id" {
			continue
		}
		t.Run(hidden, func(t *testing.T) {
			want := keys(full)
			key := hidden
			if renamed, ok := quoteKeys[hidden]; ok {
				key = renamed
			}
			require.Contains(t, want, key)
			delete(want, key)
			require.Equal(t, want, keys(full.Restrict(func(name string) bool { return name != hidden })))
		})
	}
}
