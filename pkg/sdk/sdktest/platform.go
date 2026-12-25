package sdktest

import (
	"context"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/configuration"
	"github.com/alex-bogatiuk/metapus/internal/core/numerator"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/auth"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
	"github.com/alex-bogatiuk/metapus/internal/domain/integrations"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
	"github.com/alex-bogatiuk/metapus/internal/domain/security_profile"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/contracts"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/contracts/spec"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/jsoncodec"
	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/providerpolicy"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/readpolicy"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/compiler"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
	"github.com/alex-bogatiuk/metapus/internal/platform/telemetry"
)

// The functions below assemble parts of the platform that its processes
// assemble themselves. A configuration's tests call them to check one part
// without starting a process; its code has no need of them.

// Compose assembles the factory registry of the application: the platform's
// shared entities, the configuration's, then each client extension.
func Compose(cfg configuration.Configuration, extensions ...func(*v1.FactoryRegistry)) *v1.FactoryRegistry {
	return configuration.Compose(cfg, extensions...)
}

// Assemble checks and assembles the base and optional add-on as one configuration.
func Assemble(cfg configuration.Configuration) (configuration.Configuration, error) {
	return configuration.Assemble(cfg)
}

// Permissions returns every permission of the assembled application.
func Permissions(cfg configuration.Configuration, extensions ...func(*v1.FactoryRegistry)) []auth.Permission {
	return configuration.Permissions(cfg, extensions...)
}

// HTTPContractBundles returns every wire contract of the assembled application.
func HTTPContractBundles(cfg configuration.Configuration, extensions ...func(*v1.FactoryRegistry)) []spec.Bundle {
	return configuration.HTTPContractBundles(cfg, extensions...)
}

// HTTPContracts lists the platform's DTO contracts and those of the bundles.
func HTTPContracts(bundles ...spec.Bundle) []contracts.Contract {
	return contracts.Registry(bundles...)
}

// HTTPRoutes lists the platform's route contracts and those of the bundles.
func HTTPRoutes(bundles ...spec.Bundle) []contracts.RouteContract {
	return contracts.Routes(bundles...)
}

// MarshalResponse serializes an HTTP response as the server does.
func MarshalResponse(v any) ([]byte, error) { return jsoncodec.Marshal(v) }

// ErrorHandler is the server's middleware that answers with a handler's error.
func ErrorHandler() gin.HandlerFunc { return middleware.ErrorHandler() }

// RegisterCatalogRoutes registers the standard routes of a catalog.
func RegisterCatalogRoutes(group *gin.RouterGroup, handler v1.CatalogRouteHandler, permission string) {
	v1.RegisterCatalogRoutes(group, handler, permission)
}

// RegisterDocumentRoutes registers the standard routes of a document that
// caps allows.
func RegisterDocumentRoutes(group *gin.RouterGroup, handler v1.DocumentRouteHandler, permission string, caps metadata.DocumentCapabilities) {
	v1.RegisterDocumentRoutes(group, handler, permission, caps)
}

// RegisterProcessingRoutes registers the routes of every declared processing.
// checker confirms the runs of sensitive commands; events records them.
func RegisterProcessingRoutes(group *gin.RouterGroup, factories *v1.FactoryRegistry, checker middleware.StepUpChecker, events middleware.DirectEventWriter) {
	v1.RegisterProcessingRoutes(group, factories, checker, events)
}

// BuildReadRegistry builds the metadata registry the server serves.
func BuildReadRegistry(factories *v1.FactoryRegistry) *metadata.Registry {
	return v1.BuildReadRegistry(factories)
}

// NewMetadataRegistry creates an empty metadata registry.
func NewMetadataRegistry() *metadata.Registry { return metadata.NewRegistry() }

// InspectMetadata describes a model from its fields and tags.
func InspectMetadata(model any, name string, kind metadata.EntityType) metadata.EntityDef {
	return metadata.Inspect(model, name, kind)
}

// NewReadService creates the authorized read service over a repository.
func NewReadService(reg readaccess.Registry, repo readaccess.Repository, policies *security.PolicyEngine) *readaccess.Service {
	return readaccess.New(reg, repo, policies)
}

// NewAuthorizedReadService creates the authorized read service over PostgreSQL.
func NewAuthorizedReadService(reg *metadata.Registry, policies *security.PolicyEngine) *readaccess.Service {
	return postgres.NewAuthorizedReadService(reg, policies)
}

// WithReadService stores the authorized read service in the context.
func WithReadService(ctx context.Context, s *readaccess.Service) context.Context {
	return readaccess.WithService(ctx, s)
}

// NewMarkedObjectsRepo creates the repository of the deletion of marked
// objects. events may be nil.
func NewMarkedObjectsRepo(registry *metadata.Registry, events eventlog.Writer) *postgres.MarkedObjectsRepo {
	return postgres.NewMarkedObjectsRepo(registry, events)
}

// NewRefFinderRepo creates the repository of "Найти ссылки".
func NewRefFinderRepo(registry *metadata.Registry) *postgres.RefFinderRepo {
	return postgres.NewRefFinderRepo(registry)
}

// NewRelatedDocRepo creates the finder of a document's related documents.
func NewRelatedDocRepo(registry *metadata.Registry) *postgres.RelatedDocRepo {
	return postgres.NewRelatedDocRepo(registry)
}

// NewRefResolverRepo creates the authorized resolver of references.
func NewRefResolverRepo(registry *metadata.Registry) *postgres.RefResolverRepo {
	return postgres.NewRefResolverRepo(registry)
}

// NewCompiler creates the report compiler of the given datasets.
func NewCompiler(reg *metadata.Registry, datasets []*schema.Dataset, reads *readaccess.Service, bindings ...map[string]readpolicy.DatasetExecutor) *compiler.Compiler {
	return compiler.NewCompiler(reg, datasets, reads, bindings...)
}

// NewPolicyEngine creates the engine of CEL policies. Call Stop when done.
func NewPolicyEngine() (*security.PolicyEngine, error) { return security.NewPolicyEngine() }

// WithFieldPolicies adds field policies, keyed "entity:action", to the context.
func WithFieldPolicies(ctx context.Context, policies map[string]*security.FieldPolicy) context.Context {
	return security.WithFieldPolicies(ctx, policies)
}

// WithPolicyRules adds policy rules to the context.
func WithPolicyRules(ctx context.Context, rules []security.PolicyRule) context.Context {
	return security.WithPolicyRules(ctx, rules)
}

// ProjectForRead returns a copy of source with the fields policy hides cleared.
func ProjectForRead[T any](source T, policy *security.FieldPolicy) T {
	return security.ProjectForRead(source, policy)
}

// BuildSecurityContext resolves the RLS, FLS and CEL policies of a profile.
func BuildSecurityContext(profile *security_profile.SecurityProfile, isAdmin bool) *security_profile.SecurityContext {
	return security_profile.BuildSecurityContext(profile, isAdmin)
}

// NewAccountService creates the service of integration accounts.
func NewAccountService(repo integrations.AccountRepository, num numerator.Generator, catalog *integrations.Catalog) *domain.CatalogService[*integrations.Account] {
	return integrations.NewAccountService(repo, num, catalog)
}

// AcquireProvider takes a slot of a provider's capacity as a call to it does.
func AcquireProvider(endpoint string, c providerpolicy.Capacity) (*providerpolicy.Admission, error) {
	return providerpolicy.Acquire(endpoint, c)
}

// IsBulk reports whether ctx carries the bulk mark of providerpolicy.WithBulk.
func IsBulk(ctx context.Context) bool { return providerpolicy.IsBulk(ctx) }

// RetryAfter reads a Retry-After header as a provider call does.
func RetryAfter(value string, now time.Time) time.Time { return providerpolicy.RetryAfter(value, now) }

// ConfigureTracing installs trace propagation as the processes do.
func ConfigureTracing(ctx context.Context, serviceName, serviceVersion string, getenv func(string) string) (func(context.Context) error, error) {
	return telemetry.ConfigureTracing(ctx, serviceName, serviceVersion, getenv)
}
