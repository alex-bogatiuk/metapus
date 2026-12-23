// Package v1 registers a configuration's entities and routes in the
// platform's HTTP API.
package v1

import (
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/domain/posting"
	core "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
)

type (
	// CatalogDeps holds shared dependencies injected into every catalog factory.
	CatalogDeps = core.CatalogDeps
	// CatalogRegistration is the Abstract Factory interface for catalog types.
	// This is the REQUIRED contract — all methods must be implemented.
	//
	// Optional interfaces (checked via type assertion — see internal/platform/):
	//   - platform.Presentable      — EntityPresentation() metadata.Presentation
	//   - platform.Inspectable      — EntityStruct() interface{}
	//   - platform.ReferenceProvider — ReferenceTypes() []string
	//
	// Adding a new catalog type:
	//  1. Create model, repo, service (embed CatalogService).
	//  2. Create handler (CatalogHandler[T, CreateDTO, UpdateDTO]).
	//  3. Implement CatalogRegistration (+ optional interfaces for metadata).
	//  4. Register via FactoryRegistry (see factory_registry.go).
	CatalogRegistration = core.CatalogRegistration
	// CatalogRegistrationFor shares standard typed DTOs and routes between built-in
	// entities and extensions. Build remains the entity's explicit composition root.
	CatalogRegistrationFor[T entity.DefinitionProvider, Create any, Update any, Read any] = core.CatalogRegistrationFor[T, Create, Update, Read]
	// CatalogRouteHandler defines the interface for catalog handlers.
	// All catalog handlers must implement these methods.
	CatalogRouteHandler = core.CatalogRouteHandler
	// CustomDocumentRegistration registers document-like workflows that need
	// metadata and document-scoped routes, but intentionally do not expose the
	// standard CRUD/post/unpost route set.
	CustomDocumentRegistration = core.CustomDocumentRegistration
	// DocumentActionsProvider exposes explicit custom document actions in metadata.
	DocumentActionsProvider = core.DocumentActionsProvider
	// DocumentCapabilitiesProvider lets a document registration override the
	// standard handler-derived capability set.
	DocumentCapabilitiesProvider = core.DocumentCapabilitiesProvider
	// DocumentDeps holds shared dependencies injected into every document factory.
	DocumentDeps = core.DocumentDeps
	// DocumentRegistration is the Abstract Factory interface for document types.
	// This is the REQUIRED contract — all methods must be implemented.
	//
	// Optional interfaces (checked via type assertion — see internal/platform/):
	//   - platform.Presentable      — EntityPresentation() metadata.Presentation
	//   - platform.Inspectable      — EntityStruct() interface{}
	//
	// Adding a new document type:
	//  1. Create model, repo, service (embed BaseDocumentService).
	//  2. Create handler (embed BaseDocumentHandler).
	//  3. Implement DocumentRegistration (+ optional interfaces for metadata).
	//  4. Register via FactoryRegistry (see factory_registry.go).
	DocumentRegistration = core.DocumentRegistration
	// DocumentRepostHandler is an optional interface for documents that support
	// atomic update-and-repost (1C-style "Write and post document").
	DocumentRepostHandler = core.DocumentRepostHandler
	// DocumentRouteHandler defines the interface for document handlers.
	// All document handlers must implement these methods.
	DocumentRouteHandler = core.DocumentRouteHandler
	// EntityRegistration derives transport identity from the domain model. Its zero
	// value is ready to use, so registrations cannot forget to initialize identity.
	EntityRegistration[T entity.DefinitionProvider] = core.EntityRegistration[T]
	// FactoryRegistry is the extensible registry of all entity factories.
	// Clients add their own factories via Register methods without modifying core files.
	//
	// Usage (composition root / main.go):
	//
	//	reg := configuration.Compose(cfg, extensions.Register) // the configuration's entities, then client extensions
	//
	//	router := v1.NewRouter(v1.RouterConfig{
	//	    Registry: reg,
	//	    // ...
	//	})
	FactoryRegistry = core.FactoryRegistry
	// PrintFormsProvider declares the print forms of a document type. The router
	// registers them under the document's definition key before building handlers.
	PrintFormsProvider = core.PrintFormsProvider
	// RouteContext exposes the platform router groups and shared dependencies.
	RouteContext = core.RouteContext
	// RouteModule mounts one configuration's routes on the platform router.
	// Modules run after the platform routes are registered, so Metadata is complete.
	RouteModule = core.RouteModule
	// RouterConfig holds router configuration for multi-tenant architecture.
	RouterConfig = core.RouterConfig
)

// InstallRegisters installs a registry's declarative register recorders,
// movement sources and balance control. Post through the extended document
// service so the movement sources receive the document's add-on data.
func InstallRegisters(engine *posting.Engine, reg *registry.Registry) []entity.MovementProvider {
	return core.InstallRegisters(engine, reg)
}
