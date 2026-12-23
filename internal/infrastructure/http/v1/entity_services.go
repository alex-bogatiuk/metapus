package v1

import (
	"context"
	"fmt"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/numerator"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

// catalogFor builds the catalog as its routes do, for the user of ctx: with
// the hooks, the event log, the policies and the owner of its service.
func (r *FactoryRegistry) catalogFor(ctx context.Context, key string) (CatalogRouteHandler, error) {
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return nil, apperror.NewForbidden("authorized reader is unavailable")
	}
	deps := CatalogDeps{
		BaseHandler: handlers.NewBaseHandler(), Numerator: numerator.New(), PolicyEngine: reads.PolicyEngine(),
		EventWriter: postgres.NewEventLogRepo(), ownership: newCatalogOwnership(r),
	}
	handler := r.catalogByKey(key).Build(deps)
	if _, owned := deps.ownership.catalogs[key]; owned {
		for other := range deps.ownership.catalogs {
			if other != key {
				deps.ownership.bind(other, r.catalogByKey(other).Build(deps))
			}
		}
		deps.ownership.bind(key, handler)
	}
	return handler, nil
}

// ServiceFor returns the service behind the catalog's routes for the user of
// ctx, for a processing that writes the catalog: a write runs the same hooks,
// extensions, policies and event log. Checking the permission is up to the
// caller, as it is up to the routes. The catalog must be registered.
func (r *AutoCatalog[T, PT]) ServiceFor(ctx context.Context) (*domain.CatalogService[PT], error) {
	handler, err := r.registry.catalogFor(ctx, r.EntityDefinition().Key)
	if err != nil {
		return nil, err
	}
	return handler.(importCatalogHandler[PT, AutoCreate[T], AutoUpdate[T]]).editor.(catalogMassEditor[T, PT]).service, nil
}

// ServiceFor returns the service of a read-only document for the user of ctx:
// what the processing that keeps the document creates it with. The document
// must be registered; one with posting is written through its routes.
func (r *AutoDocument[T, PT]) ServiceFor(ctx context.Context) (domain.DocumentService[PT], error) {
	if !r.readOnly {
		return nil, apperror.NewInternal(fmt.Errorf("document %s is not read-only", r.EntityDefinition().Key))
	}
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return nil, apperror.NewForbidden("authorized reader is unavailable")
	}
	specs := r.extensionSpecs()
	_, service := r.assemble(DocumentDeps{
		Numerator: numerator.New(), PolicyEngine: reads.PolicyEngine(),
		EventWriter: postgres.NewEventLogRepo(), OutboxPublisher: postgres.NewOutboxPublisher(),
	}, extendAutoShape(autoShapeFor[T](), specs), specs)
	return service, nil
}
