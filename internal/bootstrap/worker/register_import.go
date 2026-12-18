package worker

import (
	"context"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/application/registerimport"
	"github.com/alex-bogatiuk/metapus/internal/configuration"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/importing"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/auth_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/register_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/security_repo"
)

func (w *MultiTenantWorker) tenantComponents(policies *security.PolicyEngine, part configuration.TenantWorker) []configuration.Component {
	var components []configuration.Component
	if w.Jobs.platform() {
		components = append(components, w.registerImportComponent(policies))
	}
	if w.Jobs.configuration() {
		components = append(components, part.Components...)
	}
	return components
}

func (w *MultiTenantWorker) registerImportComponent(policies *security.PolicyEngine) configuration.Component {
	registry := v1.BuildReadRegistry(w.factories)
	reads := postgres.NewAuthorizedReadService(registry, policies)
	principals := readaccess.NewPrincipalLoader(auth_repo.NewUserRepo(), security_repo.NewProfileRepo())
	jobs := register_repo.NewImportJobs(postgres.NewEventLogRepo(), postgres.NewNotificationRepo(), w.factories.InformationRegisters()...)
	executor := registerimport.Worker{
		Service: registerimport.NewService(jobs, register_repo.ImportTransaction, importing.OpenRegisterPreview,
			postgres.ImportCatalogLookup(registry), w.factories.InformationRegisters()),
		Attempts:           jobs,
		ClassifyApplyError: register_repo.ClassifyImportApplyError,
		Open:               importing.OpenRegisterFile,
		Stage: func(ctx context.Context, plan registerimport.Plan) (registerimport.Stage, error) {
			return register_repo.NewImportStage(ctx, plan, reads)
		},
		Principal:    principals.ContextFor,
		FieldOptions: w.factories.FieldOptions(),
	}
	return configuration.Component{Name: "register-import", Supervised: true, Run: executor.Run}
}
