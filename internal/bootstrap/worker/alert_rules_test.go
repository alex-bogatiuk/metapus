package worker

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"github.com/alex-bogatiuk/metapus/pkg/logger"
)

// An alert on a renamed metric or message stays silent and nobody notices.
// The names the rules use are therefore compared with what a panic leaves.
func TestAlertRulesMatchWhatAPanicReports(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	previous := otel.GetMeterProvider()
	otel.SetMeterProvider(provider)
	t.Cleanup(func() { otel.SetMeterProvider(previous); _ = provider.Shutdown(context.Background()) })
	core, logs := observer.New(zapcore.ErrorLevel)
	ctx := logger.WithLogger(t.Context(), &logger.Logger{SugaredLogger: zap.New(core).Sugar()})

	w, registry := newRefreshFixture(t)
	registry.broken.Store(true)
	w.tryRefresh(ctx, new(sync.WaitGroup), map[string]context.CancelFunc{}, new(sync.Mutex))

	var data metricdata.ResourceMetrics
	require.NoError(t, reader.Collect(t.Context(), &data))
	var counters []string
	for _, scope := range data.ScopeMetrics {
		for _, m := range scope.Metrics {
			sum, ok := m.Data.(metricdata.Sum[int64])
			if !ok || len(sum.DataPoints) != 1 {
				continue
			}
			component, _ := sum.DataPoints[0].Attributes.Value(attribute.Key("component"))
			require.Equal(t, "tenants", component.AsString())
			// The name Prometheus gives an OTLP counter.
			counters = append(counters, strings.ReplaceAll(m.Name, ".", "_")+"_total")
		}
	}
	require.Len(t, counters, 1)
	rules, err := os.ReadFile("../../../deployments/monitoring/prometheus-rules.yml")
	require.NoError(t, err)
	require.Contains(t, string(rules), "increase("+counters[0]+"[")

	require.Len(t, logs.All(), 1)
	record := logs.All()[0]
	require.Contains(t, record.ContextMap(), "tenant_id")
	rules, err = os.ReadFile("../../../deployments/monitoring/loki-rules.yml")
	require.NoError(t, err)
	require.Contains(t, string(rules), `|= "`+record.Message+`"`)
}
