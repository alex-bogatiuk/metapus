package worker

import (
	"context"
	"maps"
	"slices"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/configuration"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/equipmentworker"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/equipment_repo"
)

// tenantComponents are the background processings of the stack, those of the
// platform included, and the components of the configuration.
func (w *MultiTenantWorker) tenantComponents(policies *security.PolicyEngine, part configuration.TenantWorker) []configuration.Component {
	var components []configuration.Component
	if w.Jobs.platform() {
		delivery := equipmentworker.Worker{Store: equipment_repo.New(nil, nil), Signals: w.equipmentSignals}
		components = append(components, configuration.Component{Name: "equipment.delivery", Supervised: true, Run: func(ctx context.Context, ready func(bool)) error {
			ready(true)
			return delivery.Run(ctx)
		}})
	}
	if !w.Jobs.configuration() {
		return components
	}
	if w.factories != nil {
		reads := postgres.NewAuthorizedReadService(v1.BuildReadRegistry(w.factories), policies)
		queues := v1.ProcessingQueues(w.factories, func(ctx context.Context) (context.Context, error) {
			return w.factories.FieldOptions().Rebind(readaccess.WithService(ctx, reads))
		})
		for _, code := range slices.Sorted(maps.Keys(queues)) {
			components = append(components, configuration.Component{Name: code, Supervised: true, Run: queues[code].Run})
		}
	}
	return append(components, part.Components...)
}
