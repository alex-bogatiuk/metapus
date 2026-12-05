package cryptohandlers

import (
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/alex-bogatiuk/metapus/internal/configuration/crypto/application/cryptoapp"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
)

func TestMerchantPaymentResponseCarriesEventIndex(t *testing.T) {
	raw, err := os.ReadFile("../../../../../../../api/openapi/merchant-v1.yaml")
	require.NoError(t, err)
	var document map[string]any
	require.NoError(t, yaml.Unmarshal(raw, &document))
	schemas := document["components"].(map[string]any)["schemas"].(map[string]any)
	payment := schemas["Payment"].(map[string]any)
	required := payment["required"].([]any)
	properties := payment["properties"].(map[string]any)

	now := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	nonce := int64(4)
	sources := []cryptoapp.MerchantInvoicePayment{
		{ID: id.New(), TxHash: "native-tx", EventKind: "native_value", EventIndex: 0, DetectedAt: now},
		{
			ID: id.New(), TxHash: "log-tx", EventKind: "contract_log", EventIndex: 7, DetectedAt: now,
			SourceNonce: &nonce, SourceAddress: "sender", ReplacementTxHash: "replacement-tx", ConfirmedAt: &now,
		},
	}
	responses := merchantPaymentResponses(sources)
	require.Len(t, responses, len(sources))
	for i, source := range sources {
		t.Run(source.EventKind, func(t *testing.T) {
			wire, err := json.Marshal(responses[i])
			require.NoError(t, err)
			var fields map[string]json.RawMessage
			require.NoError(t, json.Unmarshal(wire, &fields))
			require.NotContains(t, fields, "logIndex")
			require.Equal(t, strconv.Quote(source.EventKind), string(fields["eventKind"]))
			require.Equal(t, strconv.FormatInt(source.EventIndex, 10), string(fields["eventIndex"]))

			keys := slices.Collect(maps.Keys(fields))
			if source.ConfirmedAt == nil {
				require.ElementsMatch(t, required, keys)
			} else {
				require.ElementsMatch(t, slices.Collect(maps.Keys(properties)), keys)
			}
		})
	}
}

func TestParseMerchantInvoiceListFilter(t *testing.T) {
	gin.SetMode(gin.TestMode)
	merchantID := id.New()

	tests := []struct {
		name         string
		giveRawQuery string
		wantStatuses []string
		wantLimit    int
		wantErr      bool
	}{
		{
			name:         "valid filters with multiple statuses and time ranges",
			giveRawQuery: "status=completed,confirmed&currency=USDT-TRC20&orderId=ord-1&customerId=cust-1&createdFrom=2026-05-01T00:00:00Z&createdTo=2026-05-02T00:00:00Z&limit=25",
			wantStatuses: []string{"completed", "confirmed"},
			wantLimit:    25,
		},
		{
			name:         "rejects unknown status",
			giveRawQuery: "status=completed,unknown_state",
			wantErr:      true,
		},
		{
			name:         "rejects limit above 100",
			giveRawQuery: "limit=101",
			wantErr:      true,
		},
		{
			name:         "rejects inverted createdFrom and createdTo",
			giveRawQuery: "createdFrom=2026-05-02T00:00:00Z&createdTo=2026-05-01T00:00:00Z",
			wantErr:      true,
		},
		{
			name:         "rejects inverted completedFrom and completedTo",
			giveRawQuery: "completedFrom=2026-05-02T00:00:00Z&completedTo=2026-05-01T00:00:00Z",
			wantErr:      true,
		},
		{
			name:         "rejects invalid RFC3339 timestamp",
			giveRawQuery: "completedFrom=2026-05-01",
			wantErr:      true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			req := httptest.NewRequest(http.MethodGet, "/merchant/v1/invoices?"+tt.giveRawQuery, nil)
			c.Request = req

			got, err := parseMerchantInvoiceListFilter(c, merchantID)
			if (err != nil) != tt.wantErr {
				t.Fatalf("parseMerchantInvoiceListFilter() error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}
			if got.Limit != tt.wantLimit {
				t.Fatalf("Limit = %d, want %d", got.Limit, tt.wantLimit)
			}
			if len(got.Statuses) != len(tt.wantStatuses) {
				t.Fatalf("len(Statuses) = %d, want %d", len(got.Statuses), len(tt.wantStatuses))
			}
			for i := range tt.wantStatuses {
				if got.Statuses[i] != tt.wantStatuses[i] {
					t.Fatalf("Statuses[%d] = %q, want %q", i, got.Statuses[i], tt.wantStatuses[i])
				}
			}
		})
	}
}
