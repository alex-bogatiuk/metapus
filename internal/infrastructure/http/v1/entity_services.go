package v1

import (
	"context"
	"fmt"

	"github.com/alex-bogatiuk/metapus/internal/application/processing"
	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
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
	_, service := r.processingServices(reads, r.extensionSpecs())
	return service, nil
}

func (r *AutoDocument[T, PT]) processingServices(reads *readaccess.Service, specs []*extensionSpec) (*domain.BaseDocumentService[PT], domain.DocumentService[PT]) {
	return r.assemble(DocumentDeps{
		Numerator: numerator.New(), PolicyEngine: reads.PolicyEngine(),
		EventWriter: postgres.NewEventLogRepo(), OutboxPublisher: postgres.NewOutboxPublisher(),
	}, extendAutoShape(autoShapeFor[T](), specs), specs)
}

// ReadForProcessing is confined to the named command's processing. It checks
// the document's RLS, CEL and field policies and returns no write service.
// The caller selects the fields this processing may disclose.
func (o DocumentOutput[T, PT]) ReadForProcessing(ctx context.Context, key string, uid id.ID, lock bool) (PT, error) {
	reads, ok := readaccess.FromContext(ctx)
	if !ok || !processing.Executing(ctx, key) {
		return nil, apperror.NewForbidden("Нет доступа к обработке документа")
	}
	if err := o.gate().check(ctx); err != nil {
		return nil, err
	}
	return o.doc.projectForProcessing(ctx, reads, uid, lock)
}

// ProjectForProcessing lets the owner expose a narrow task view under a
// processing's own permission. As for DocumentOutput, the caller must select
// only fields intended for that operation. Row, field and option checks apply.
func (r *AutoDocument[T, PT]) ProjectForProcessing(ctx context.Context, key string, uid id.ID, lock bool) (PT, error) {
	reads, ok := readaccess.FromContext(ctx)
	if !ok || !processing.Executing(ctx, key) {
		return nil, apperror.NewForbidden("Нет доступа к обработке документа")
	}
	if err := r.optionGate(r.presentation.Singular).check(ctx); err != nil {
		return nil, err
	}
	return r.projectForProcessing(ctx, reads, uid, lock)
}

// ReadForProcessing reads the processing's own source through its document
// service, with the same permission, option and row checks as a form.
func (r *AutoDocument[T, PT]) ReadForProcessing(ctx context.Context, key string, uid id.ID, lock bool) (PT, error) {
	reads, ok := readaccess.FromContext(ctx)
	if !ok || !processing.Executing(ctx, key) {
		return nil, apperror.NewForbidden("Нет доступа к обработке документа")
	}
	if _, err := reads.Require(ctx, r.EntityDefinition().Key); err != nil {
		return nil, err
	}
	if err := r.optionGate(r.presentation.Singular).check(ctx); err != nil {
		return nil, err
	}
	return r.projectForProcessing(ctx, reads, uid, lock)
}

func (r *AutoDocument[T, PT]) projectForProcessing(ctx context.Context, reads *readaccess.Service, uid id.ID, lock bool) (PT, error) {
	specs := r.extensionSpecs()
	service, _ := r.processingServices(reads, specs)
	read := service.GetByID
	if lock {
		read = service.GetByIDForUpdate
	}
	doc, err := read(ctx, uid)
	if err != nil {
		return nil, err
	}
	entity := r.EntityDefinition().Key
	projected := security.ProjectForRead(doc, security.GetFieldPolicy(ctx, entity, "read"))
	maskExtensions(ctx, entity, specs, []PT{projected})
	return projected, nil
}

// CreateDraftForProcessing runs the registered document's create pipeline,
// including extensions, audit and outbox, without exposing a posting service.
func (o DocumentOutput[T, PT]) CreateDraftForProcessing(ctx context.Context, key string, doc PT) error {
	r := o.doc
	reads, ok := readaccess.FromContext(ctx)
	if !ok || r.readOnly || doc == nil || doc.IsPosted() || !processing.MayWrite(ctx, key, r.EntityDefinition().Permission()+":create") {
		return apperror.NewForbidden("Нет права на создание документа")
	}
	if err := o.gate().check(ctx); err != nil {
		return err
	}
	specs := r.extensionSpecs()
	_, service := r.processingServices(reads, specs)
	return service.Create(ctx, doc)
}

// CreateAndPostForProcessing creates and posts a new document of the base
// inside the named processing's command. The user needs both create and post
// permissions for the document.
func (o DocumentOutput[T, PT]) CreateAndPostForProcessing(ctx context.Context, key string, doc PT) error {
	return o.doc.createAndPostForProcessing(ctx, key, o.gate(), doc)
}

// CreateAndPostForProcessing creates and posts the processing's own document
// inside the named processing's command, applying its option gate, permissions,
// hooks, extensions and event log.
func (r *AutoDocument[T, PT]) CreateAndPostForProcessing(ctx context.Context, key string, doc PT) error {
	return r.createAndPostForProcessing(ctx, key, r.optionGate(r.presentation.Singular), doc)
}

func (r *AutoDocument[T, PT]) createAndPostForProcessing(ctx context.Context, key string, gate optionGate, doc PT) error {
	permission := r.EntityDefinition().Permission()
	if r.readOnly || doc == nil || doc.IsPosted() ||
		!processing.MayWrite(ctx, key, permission+":create") ||
		!processing.MayWrite(ctx, key, permission+":post") {
		return apperror.NewForbidden("Нет права на создание и проведение документа")
	}
	if err := gate.check(ctx); err != nil {
		return err
	}
	writer := r.writer.Load()
	if writer == nil {
		return apperror.NewInternal(fmt.Errorf("document %s is not built", r.EntityDefinition().Key))
	}
	return writer.CreateAndPost(ctx, doc)
}

// documentWriter is the service behind the document's routes, with the
// posting engine of the server.
type documentWriter[PT any] struct{ domain.DocumentService[PT] }

// gate is the option of the add-on that works with the base's document.
func (o DocumentOutput[T, PT]) gate() optionGate {
	return optionGate{opt: o.option, service: options.NewService(o.doc.registry.options, postgres.NewOptionsRepo(), nil), singular: o.doc.presentation.Singular}
}

// UpdateForProcessing changes a stored document inside the named processing's
// command. It locks the document, hands it whole to change and saves it with
// the hooks, extensions, policies and event log of its form; a posted document
// is posted anew. The user needs the permission to update the document and, for
// a posted one, to post it.
func (o DocumentOutput[T, PT]) UpdateForProcessing(ctx context.Context, key string, uid id.ID, change func(PT) error) error {
	return o.doc.updateForProcessing(ctx, key, o.gate(), uid, change)
}

// UpdateForProcessing changes the processing's own document inside the named
// processing's command, applying the document's option gate, permissions,
// row lock, hooks, extensions and event log; a posted document is posted anew.
func (r *AutoDocument[T, PT]) UpdateForProcessing(ctx context.Context, key string, uid id.ID, change func(PT) error) error {
	return r.updateForProcessing(ctx, key, r.optionGate(r.presentation.Singular), uid, change)
}

func (r *AutoDocument[T, PT]) updateForProcessing(ctx context.Context, key string, gate optionGate, uid id.ID, change func(PT) error) error {
	permission := r.EntityDefinition().Permission()
	if r.readOnly || !processing.MayWrite(ctx, key, permission+":update") {
		return apperror.NewForbidden("Нет права на изменение документа")
	}
	if err := gate.check(ctx); err != nil {
		return err
	}
	writer := r.writer.Load()
	if writer == nil {
		return apperror.NewInternal(fmt.Errorf("document %s is not built", r.EntityDefinition().Key))
	}
	doc, err := writer.GetByIDForUpdate(ctx, uid)
	if err != nil {
		return err
	}
	posted := doc.IsPosted()
	if posted && !processing.MayWrite(ctx, key, permission+":post") {
		return apperror.NewForbidden("Нет права на проведение документа")
	}
	if err := change(doc); err != nil {
		return err
	}
	if posted {
		return writer.UpdateAndRepost(ctx, doc)
	}
	return writer.Update(ctx, doc)
}

// CatalogCreator lets a synchronous add-on command create a base catalog
// entry with exactly the service, option and permissions of the catalog.
func CatalogCreator[T entity.DefinitionProvider, PT catalogModel[T]](reg *FactoryRegistry, key string) func(context.Context, PT) error {
	var model T
	def := model.EntityDefinition()
	catalog, ok := reg.catalogByKey(def.Key).(*AutoCatalog[T, PT])
	if !ok || reg.layer.Kind != LayerAddOn || reg.catalogLayers[def.Key].Kind != LayerBase || key == "" {
		panic("catalog creator requires a base catalog and a processing")
	}
	return func(ctx context.Context, row PT) error {
		if row == nil || !processing.MayWrite(ctx, key, def.Permission()+":create") {
			return apperror.NewForbidden("Нет права на создание элемента справочника")
		}
		if err := catalog.optionGate(catalog.presentation.Singular).check(ctx); err != nil {
			return err
		}
		service, err := catalog.ServiceFor(ctx)
		if err != nil {
			return err
		}
		return service.Create(ctx, row)
	}
}

// CreateDraftForProcessing persists a new draft through the same writer as the
// form. A processing may defer posting until it has independent evidence.
func (r *AutoDocument[T, PT]) CreateDraftForProcessing(ctx context.Context, key string, doc PT) error {
	if r.readOnly || doc == nil || doc.IsPosted() || !processing.MayWrite(ctx, key, r.EntityDefinition().Permission()+":create") {
		return apperror.NewForbidden("Нет права на создание документа")
	}
	if err := r.optionGate(r.presentation.Singular).check(ctx); err != nil {
		return err
	}
	writer := r.writer.Load()
	if writer == nil {
		return apperror.NewInternal(fmt.Errorf("document %s is not built", r.EntityDefinition().Key))
	}
	return writer.Create(ctx, doc)
}

// PostForProcessing posts a stored document by ID, never a caller's projection.
func (r *AutoDocument[T, PT]) PostForProcessing(ctx context.Context, key string, uid id.ID) error {
	if r.readOnly || !processing.MayWrite(ctx, key, r.EntityDefinition().Permission()+":post") {
		return apperror.NewForbidden("Нет права на проведение документа")
	}
	if err := r.optionGate(r.presentation.Singular).check(ctx); err != nil {
		return err
	}
	writer := r.writer.Load()
	if writer == nil {
		return apperror.NewInternal(fmt.Errorf("document %s is not built", r.EntityDefinition().Key))
	}
	return writer.Post(ctx, uid)
}
