package worker

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/configuration"
	"github.com/alex-bogatiuk/metapus/internal/configuration/none"
)

func TestValidateProductionEnvironmentRequiresMetricExport(t *testing.T) {
	env := map[string]string{"APP_ENV": "production"}
	require.ErrorContains(t, validateProductionEnvironment(func(key string) string { return env[key] }), "OTEL_EXPORTER_OTLP")
	env["OTEL_EXPORTER_OTLP_ENDPOINT"] = "https://otel-collector:4317"
	require.NoError(t, validateProductionEnvironment(func(key string) string { return env[key] }))
	require.NoError(t, validateProductionEnvironment(func(string) string { return "" }), "development needs no export")
}

// A process that runs only the configuration's part starts none of the
// platform's components, and a platform process none of the
// configuration's (WORKER_JOBS).
func TestWorkerJobsSplitTheComponents(t *testing.T) {
	for value, want := range map[string]Jobs{"": JobsAll, "all": JobsAll, "platform": JobsPlatform, " configuration ": JobsConfiguration} {
		got, err := ParseJobs(value)
		if err != nil || got != want {
			t.Fatalf("%q: got %q, %v", value, got, err)
		}
	}
	if _, err := ParseJobs("processing"); err == nil {
		t.Fatal("an unknown value must stop the worker")
	}
	part := configuration.TenantWorker{Components: []configuration.Component{{Name: "crypto_processing"}}}
	names := func(jobs Jobs) []string {
		w := &MultiTenantWorker{Jobs: jobs, factories: configuration.Compose(none.New())}
		var out []string
		for _, c := range w.tenantComponents(nil, part) {
			out = append(out, c.Name)
		}
		return out
	}
	if got := names(JobsConfiguration); !slices.Equal(got, []string{"processing.change_catalog.run", "crypto_processing"}) {
		t.Fatalf("configuration only: %v", got)
	}
	if got := names(JobsPlatform); !slices.Equal(got, []string{"equipment.delivery"}) {
		t.Fatalf("platform only: %v", got)
	}
	if got := names(JobsAll); !slices.Equal(got, []string{"equipment.delivery", "processing.change_catalog.run", "crypto_processing"}) {
		t.Fatalf("everything: %v", got)
	}
}
