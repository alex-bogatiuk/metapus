package v1

import (
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/compiler"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// NewReportCompiler builds the report compiler of an assembled application
// from its factory registry. The HTTP report routes and the worker's
// scheduled reports both use it, so they see the same datasets and the same
// executors, and read a date parameter as a day in the tenant's time zone.
func NewReportCompiler(factories *FactoryRegistry, reg *metadata.Registry, policies *security.PolicyEngine) *compiler.Compiler {
	c := compiler.NewCompiler(reg, factories.Datasets(), postgres.NewAuthorizedReadService(reg, policies), factories.DatasetExecutors())
	c.SetFieldOptions(factories.fieldOptions)
	c.SetLocation(postgres.LocationOrUTC)
	return c
}
