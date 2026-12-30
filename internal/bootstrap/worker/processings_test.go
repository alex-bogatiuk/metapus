package worker

import (
	"context"
	"testing"

	"github.com/alex-bogatiuk/metapus/internal/application/operation"
	"github.com/alex-bogatiuk/metapus/internal/application/processing"
	"github.com/alex-bogatiuk/metapus/internal/configuration"
	"github.com/alex-bogatiuk/metapus/internal/configuration/none"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/stretchr/testify/require"
)

func TestProcessingWorkerSelection(t *testing.T) {
	type params struct{}
	factories := configuration.Compose(none.New(), func(r *v1.FactoryRegistry) {
		r.RegisterProcessing(processing.Definition[params]{Key: "stock", Label: "Остатки", Subsystem: "Склад",
			Commands: []processing.Command[params]{
				{Key: "check", Label: "Проверить", Run: func(context.Context, params) (processing.Result, error) { return processing.Result{}, nil }},
				{Key: "apply", Label: "Применить", Background: func(context.Context, operation.Run[params]) (processing.Result, error) {
					return processing.Result{}, nil
				}},
			}})
	})
	for jobs, want := range map[Jobs][]string{JobsPlatform: {"equipment.delivery"}, JobsConfiguration: {"processing.change_catalog.run", "processing.stock.apply"}, JobsAll: {"equipment.delivery", "processing.change_catalog.run", "processing.stock.apply"}} {
		w := MultiTenantWorker{Jobs: jobs, factories: factories}
		var got []string
		for _, c := range w.tenantComponents(nil, configuration.TenantWorker{}) {
			require.True(t, c.Supervised)
			require.NotNil(t, c.Run)
			got = append(got, c.Name)
		}
		require.Equal(t, want, got)
	}
}
