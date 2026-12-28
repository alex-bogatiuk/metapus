package v1

import (
	"context"
	"fmt"
	"reflect"
	"sync/atomic"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/contracts/spec"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/catalog_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/document_repo"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
	"github.com/alex-bogatiuk/metapus/internal/platform"
)

// Declarative registration: an applied module declares a model and registers
// it in one line; storage, service, CRUD routes, wire contracts, metadata and
// permissions are derived from the model and its Definition.
//
//	type Vehicle struct {
//		entity.Catalog
//		Plate string `db:"plate" json:"plate" meta:"label:Госномер" binding:"required"`
//	}
//	func (Vehicle) EntityDefinition() entity.Definition { return Definition }
//
//	reg.RegisterCatalog(v1.Catalog[Vehicle](metadata.Presentation{Singular: "ТС", Plural: "Транспорт"}))
//
// The wire projection follows one rule (see autoShape); business behaviour
// stays on the model (Validate, CanPost, movement sources) or in hooks added
// with Configure. An entity that needs its own DTOs or custom routes keeps an
// explicit registration (CatalogRegistrationFor).

// catalogModel is satisfied by *T for a catalog model T.
type catalogModel[T any] interface {
	*T
	entity.CatalogEntity
}

// documentModel is satisfied by *T for a document model T.
type documentModel[T any] interface {
	*T
	domain.DocumentEntity
}

// AutoCatalog is a catalog registration derived from its model.
type AutoCatalog[T entity.DefinitionProvider, PT catalogModel[T]] struct {
	EntityRegistration[T]
	autoRegistry
	presentation metadata.Presentation
	configure    []func(*domain.CatalogService[PT])
	service      func(CatalogDeps) *domain.CatalogService[PT]
	references   []string
	search       *platform.SearchFields
	listSearch   []domain.ListSearchField
	responseName string
	massEdit     []string // json names of the fields open for bulk change
	scan         ScanFunc
}

// Catalog declares a catalog from its model T, which embeds entity.Catalog
// and returns its Definition from EntityDefinition.
func Catalog[T entity.DefinitionProvider, PT catalogModel[T]](presentation metadata.Presentation) *AutoCatalog[T, PT] {
	r := &AutoCatalog[T, PT]{presentation: presentation}
	autoShapeFor[T]() // fail at registration, not on the first request
	return r
}

// Configure adds hooks or settings to the catalog service when it is built.
func (r *AutoCatalog[T, PT]) Configure(fn func(*domain.CatalogService[PT])) *AutoCatalog[T, PT] {
	r.configure = append(r.configure, fn)
	return r
}

// Option requires opt when creating a catalog item.
func (r *AutoCatalog[T, PT]) Option(opt *options.Option) *AutoCatalog[T, PT] {
	r.setOption(r.EntityDefinition().Key, opt)
	return r
}

// Service builds the catalog on the entity's own domain service (its
// repository, hooks and business rules) instead of the generic one; the
// registration still derives DTOs, routes, contracts, event log and policies.
func (r *AutoCatalog[T, PT]) Service(build func(CatalogDeps) *domain.CatalogService[PT]) *AutoCatalog[T, PT] {
	r.service = build
	return r
}

// References adds reference keys other models may use for this catalog in
// meta:"ref:<key>" besides its entity key.
func (r *AutoCatalog[T, PT]) References(keys ...string) *AutoCatalog[T, PT] {
	r.references = keys
	return r
}

// ResponseName names the response contract when the standard <Name>Response
// is taken by another contract; the list and tree contracts follow it.
func (r *AutoCatalog[T, PT]) ResponseName(name string) *AutoCatalog[T, PT] {
	r.responseName = name
	return r
}

// Search sets the columns the global search matches and shows; without it a
// catalog is searched by name and code.
func (r *AutoCatalog[T, PT]) Search(fields platform.SearchFields) *AutoCatalog[T, PT] {
	r.search = &fields
	return r
}

// ListSearch extends the generic catalog repository's name and code search
// for both lists and selection dialogs. Inaccessible paths never match.
func (r *AutoCatalog[T, PT]) ListSearch(fields ...domain.ListSearchField) *AutoCatalog[T, PT] {
	r.listSearch = append(r.listSearch, fields...)
	return r
}

func (r *AutoCatalog[T, PT]) EntityPresentation() metadata.Presentation { return r.presentation }
func (r *AutoCatalog[T, PT]) ReferenceTypes() []string {
	if len(r.references) > 0 {
		return r.references
	}
	return []string{r.EntityDefinition().Key}
}

// SearchableFields is declared only through Search; see autoSearchable.
func (r *AutoCatalog[T, PT]) searchFields() *platform.SearchFields { return r.search }

func (r *AutoCatalog[T, PT]) HTTPContracts() spec.Bundle {
	shape := autoShapeFor[T]()
	bundle := spec.EntityOf(r.EntityDefinition(), metadata.DocumentCapabilities{}, shape.create, shape.update, shape.listRow, shape.read, r.responseName)
	bundle.AddRoute(r.EntityDefinition(), "POST", "/import/preview", "ImportPreviewRequest", "ImportPreviewResponse")
	bundle.AddRoute(r.EntityDefinition(), "POST", "/import", "ImportCatalogRequest", "ImportCatalogResponse")
	bundle.AddRoute(r.EntityDefinition(), "GET", "/:id/history", "", "ObjectHistoryResponse")
	bundle.AddRoute(r.EntityDefinition(), "GET", "/:id/history/:recordId", "", "ObjectVersionResponse")
	attachmentContracts(&bundle, r.EntityDefinition())
	if r.scan != nil {
		bundle.AddRoute(r.EntityDefinition(), "GET", scanPath, "", "ScanResponse")
	}
	return bundle
}

func (r *AutoCatalog[T, PT]) Build(deps CatalogDeps) CatalogRouteHandler {
	def := r.EntityDefinition()
	specs := r.extensionSpecs()
	shape := extendAutoShape(autoShapeFor[T](), specs)
	var service *domain.CatalogService[PT]
	if r.service != nil {
		service = r.service(deps)
		service.SetPolicyEngine(deps.PolicyEngine)
	} else {
		repo := catalog_repo.NewCatalogRepoForDefinition(def, postgres.ExtractDBColumns[T](), func() PT { return new(T) })
		repo.SetListSearch(r.listSearch...)
		service = domain.NewCatalogService(domain.CatalogServiceConfig[PT]{Definition: &def, Repo: repo, Numerator: deps.Numerator, PolicyEngine: deps.PolicyEngine})
	}
	gate := r.optionGate(r.presentation.Singular)
	installOptionHook(service.Hooks(), gate)
	for _, fn := range r.configure {
		fn(service)
	}
	r.installExtensions(service)
	service.RecordEvents(deps.EventWriter, changeDiff[T](def, metadata.TypeCatalog, r))
	service.Hooks().On(domain.TransactionDelete, func(ctx context.Context, item PT) error {
		return postgres.NewAttachmentRepo().DeleteOf(ctx, def.Key, item.GetID())
	})
	tables := r.referenceTables(shape)
	resolveRefs, mapWithRefs := autoReferenceMappers[PT](shape, tables, r.registry)
	resolveRefs, mapWithRefs = maskedExtensionMappers(def.Key, specs, shape, tables, resolveRefs, mapWithRefs)
	resolveListRefs, mapListRow := autoListRowMappers[PT](def.Key, specs, shape, tables, r.registry)
	handler := handlers.NewCatalogHandler(deps.BaseHandler, handlers.CatalogHandlerConfig[PT, AutoCreate[T], AutoUpdate[T]]{
		Service:          service,
		EntityName:       def.Key,
		ResolveRefs:      resolveRefs,
		MapToDTOWithRefs: mapWithRefs,
		ResolveListRefs:  resolveListRefs,
		MapToListRow:     mapListRow,
		MapCreateDTO: func(req AutoCreate[T]) PT {
			model := newAutoModel[T](req.value, entity.CatalogKind)
			shape.applyAutoRequest(req.value, model)
			return model
		},
		MapUpdateDTO: func(req AutoUpdate[T], existing PT) PT {
			shape.applyAutoRequest(req.value, existing)
			reflect.ValueOf(existing).Elem().FieldByName("Version").SetInt(req.value.FieldByName("Version").Int())
			return existing
		},
		MapToDTO:     func(model PT) any { return shape.response(model, tables, nil) },
		NewCreateDTO: func() AutoCreate[T] { return AutoCreate[T]{shape: shape} },
		NewUpdateDTO: func() AutoUpdate[T] { return AutoUpdate[T]{shape: shape} },
	})
	im := newImporter[T, PT](def, shape, service, r.knownReferences(), gate)
	if def.Owner != "" {
		im.ownership = deps.ownership
		for i := range im.fields {
			if im.fields[i].name == "ownerId" {
				im.fields[i].label = r.registry.ownerLabel(def.Owner)
				im.fields[i].refKey = def.Owner
				im.fields[i].refTable = r.registry.catalogByKey(def.Owner).EntityDefinition().Table
			}
		}
	}
	editor := catalogMassEditor[T, PT]{importer: im, open: r.massEditFields(), resolve: resolveRefs, project: mapWithRefs}
	return importCatalogHandler[PT, AutoCreate[T], AutoUpdate[T]]{
		CatalogHandler: handler, preview: im.preview, run: im.run, editor: editor,
		objectHistory: newObjectHistory(r, metadata.TypeCatalog, r.registry, service.GetByID),
		objectFiles:   newObjectFiles(def, deps.EventWriter, service.GetByID, service.AuthorizeUpdate, nil),
		scan:          newScanHandler(def.Key, r.scan),
	}
}

// autoDocumentCapabilities is the generic surface of a declared document.
var autoDocumentCapabilities = metadata.DocumentCapabilities{
	List: true, Read: true, Create: true, Update: true, Delete: true, SetDeletionMark: true,
	Post: true, Unpost: true, Repost: true, ExportList: true, Movements: true, RelatedDocuments: true,
	BatchAction: true, BatchActionByFilter: true, Copy: true,
}

// AutoDocument is a document registration derived from its model: the header
// and the table parts its Definition declares.
type AutoDocument[T entity.DefinitionProvider, PT documentModel[T]] struct {
	EntityRegistration[T]
	autoRegistry
	presentation metadata.Presentation
	configure    []func(*domain.BaseDocumentService[PT])
	reader       atomic.Pointer[basisReader]
	writer       atomic.Pointer[documentWriter[PT]]
	protect      protectFiles[PT]
	print        autoPrint[PT]
	picks        []autoPick[PT]
	fills        []autoFill[PT]
	listViews    []metadata.ListViewDef
	readOnly     bool
	fixed        bool
}

// Document declares a document from its model T, which embeds entity.Document
// and returns its Definition from EntityDefinition. Each table part in the
// Definition is a []Line field of T named by the part's Field; its rows are
// stored, validated and served with the header (see autoShape and
// document_repo.PartStore).
func Document[T entity.DefinitionProvider, PT documentModel[T]](presentation metadata.Presentation) *AutoDocument[T, PT] {
	r := &AutoDocument[T, PT]{presentation: presentation}
	autoShapeFor[T]()
	return r
}

func (*AutoDocument[T, PT]) documentModelType() reflect.Type { return reflect.TypeFor[PT]() }

// Configure adds hooks or settings to the document service when it is built.
func (r *AutoDocument[T, PT]) Configure(fn func(*domain.BaseDocumentService[PT])) *AutoDocument[T, PT] {
	r.configure = append(r.configure, fn)
	return r
}

// Option requires opt when creating a document.
func (r *AutoDocument[T, PT]) Option(opt *options.Option) *AutoDocument[T, PT] {
	r.setOption(r.EntityDefinition().Key, opt)
	return r
}

// ReadOnly leaves the document its list, form and export: a processing or
// another service of the configuration writes it, users only read it.
func (r *AutoDocument[T, PT]) ReadOnly() *AutoDocument[T, PT] {
	r.readOnly = true
	return r
}

// FixedWhenPosted closes a posted document to changes: its posting is a
// signature, so it is cancelled before the document is written again.
func (r *AutoDocument[T, PT]) FixedWhenPosted() *AutoDocument[T, PT] {
	r.fixed = true
	return r
}

func (r *AutoDocument[T, PT]) EntityPresentation() metadata.Presentation { return r.presentation }
func (r *AutoDocument[T, PT]) DocumentCapabilities() metadata.DocumentCapabilities {
	caps := autoDocumentCapabilities
	if r.readOnly {
		caps = metadata.DocumentCapabilities{List: true, Read: true, ExportList: true}
	}
	if r.fixed {
		caps.Repost = false
	}
	caps.PrintForms = len(r.print.forms) > 0
	return caps
}

func (r *AutoDocument[T, PT]) HTTPContracts() spec.Bundle {
	def := r.EntityDefinition()
	shape := autoShapeFor[T]()
	bundle := spec.EntityOf(def, r.DocumentCapabilities(), shape.create, shape.update, shape.listRow, shape.read, "")
	if r.registry != nil {
		for _, rule := range r.registry.basisRulesTo(def.Key) {
			bundle.AddRoute(def, "GET", "/based-on/"+rule.SourceKey()+"/:id", "", def.Name+"Response")
		}
	}
	r.pickContracts(&bundle, shape)
	r.fillContracts(&bundle, shape)
	bundle.AddRoute(def, "GET", "/:id/history", "", "ObjectHistoryResponse")
	bundle.AddRoute(def, "GET", "/:id/history/:recordId", "", "ObjectVersionResponse")
	if r.keepsFiles() {
		attachmentContracts(&bundle, def)
	}
	if def.Statuses.Declared() {
		bundle.AddRoute(def, "GET", "/:id/status-history", "", "DocumentStatusHistoryResponse")
	}
	if def.Sequence.Restores != "" {
		bundle.AddRoute(def, "GET", "/:id/sequence", "", "SequenceStateResponse")
	}
	for i := range bundle.Routes {
		route := &bundle.Routes[i]
		if route.Response == def.Name+"Response" {
			for _, part := range def.Parts {
				route.ResponseParts = append(route.ResponseParts, part.Field)
			}
		}
	}
	for _, part := range shape.parts {
		bundle.Contracts = append(bundle.Contracts,
			spec.Contract{Name: def.Name + part.contract + "LineRequest", Type: part.create, Direction: spec.Input},
			spec.Contract{Name: def.Name + part.contract + "LineResponse", Type: part.read, Direction: spec.Output})
	}
	return bundle
}

// assemble builds the document's service, plain and with the event log and the
// outbox around it.
func (r *AutoDocument[T, PT]) assemble(deps DocumentDeps, shape *autoShape, specs []*extensionSpec) (*domain.BaseDocumentService[PT], domain.DocumentService[PT]) {
	def := r.EntityDefinition()
	repo := document_repo.NewDocumentRepoForDefinition(def, postgres.ExtractDBColumns[T](), func() PT { return new(T) })
	partNames := make([]string, 0, len(shape.parts))
	for _, part := range def.Parts {
		partNames = append(partNames, part.Field)
	}
	for _, s := range specs {
		if s.added != nil {
			partNames = append(partNames, s.added.Field)
		}
	}
	service := domain.NewBaseDocumentService(domain.BaseDocumentServiceConfig[PT]{
		Definition: &def, Repo: repo, PostingEngine: deps.PostingEngine, Numerator: deps.Numerator, PolicyEngine: deps.PolicyEngine,
		EntityName: def.Key,
		Parts:      autoDocumentParts[T, PT](def),
		PartNames:  partNames,
	})
	installOptionHook(service.GetHooks(), r.optionGate(r.presentation.Singular))
	for _, fn := range r.configure {
		fn(service)
	}
	r.installExtensions(service)
	for _, s := range specs {
		if s.part != nil {
			repo.RegisterPartReferences(s.part.Field, s.table(), postgres.ExtractFilterFieldsOf(s.model))
		}
	}
	r.installPartExtensions(service, shape)
	r.installAddedParts(service, repo)
	service.RecordEvents(deps.EventWriter, changeDiff[T](def, metadata.TypeDocument, r))
	// Automation rules react to every document: the outbox records each
	// committed change, as for the hand-written crypto registrations.
	return service, domain.Chain[PT](
		domain.WithFailureLog[PT](def.Key, deps.EventWriter),
		domain.WithOutboxEvents[PT](def.Key, deps.OutboxPublisher),
	)(service)
}

func (r *AutoDocument[T, PT]) Build(deps DocumentDeps) DocumentRouteHandler {
	def := r.EntityDefinition()
	specs := r.extensionSpecs()
	shape := extendAutoShape(autoShapeFor[T](), specs)
	service, decorated := r.assemble(deps, shape, specs)
	gate := r.optionGate(r.presentation.Singular)
	tables := r.referenceTables(shape)
	resolveRefs, mapWithRefs := autoReferenceMappers[PT](shape, tables, r.registry)
	resolveRefs, mapWithRefs = maskedExtensionMappers(def.Key, specs, shape, tables, resolveRefs, mapWithRefs)
	resolveListRefs, mapListRow := autoListRowMappers[PT](def.Key, specs, shape, tables, r.registry)
	r.storeBasisReader(service.GetByID, specs)
	r.writer.Store(&documentWriter[PT]{decorated})
	handler := handlers.NewBaseDocumentHandler(deps.BaseHandler, handlers.BaseDocumentHandlerConfig[PT, AutoCreate[T], AutoUpdate[T]]{
		Service:          decorated,
		EntityName:       def.Key,
		ResolveRefs:      resolveRefs,
		MapToDTOWithRefs: mapWithRefs,
		ResolveListRefs:  resolveListRefs,
		MapToListRow:     mapListRow,
		MapCreateDTO: func(req AutoCreate[T]) (PT, error) {
			model := newAutoModel[T](req.value, entity.DocumentKind)
			shape.applyAutoRequest(req.value, model)
			if err := shape.computeAutoCalcs(model); err != nil {
				return nil, err
			}
			return model, nil
		},
		MapUpdateDTO: func(req AutoUpdate[T], existing PT) (PT, error) {
			shape.applyAutoRequest(req.value, existing)
			reflect.ValueOf(existing).Elem().FieldByName("Version").SetInt(req.value.FieldByName("Version").Int())
			if err := shape.computeAutoCalcs(existing); err != nil {
				return nil, err
			}
			return existing, nil
		},
		MapToDTO:            func(model PT) any { return shape.response(model, tables, nil) },
		IsPostImmediately:   func(req AutoCreate[T]) bool { return req.value.FieldByName("PostImmediately").Bool() },
		NewCreateDTO:        func() AutoCreate[T] { return AutoCreate[T]{shape: shape} },
		NewUpdateDTO:        func() AutoUpdate[T] { return AutoUpdate[T]{shape: shape} },
		MovementProviders:   deps.MovementProviders,
		MovementRefResolver: deps.MovementRefResolver,
		SettingsRepo:        deps.SettingsRepo,
	})
	wrapped := autoDocumentHandler[PT, AutoCreate[T], AutoUpdate[T]]{
		BaseDocumentHandler: handler,
		routes:              r.basisRoutes(handler, shape, gate),
		picks:               r.pickRoutes(handler, shape, gate),
		fills:               r.fillRoutes(handler, shape, gate),
		related:             handlers.NewRelatedDocumentsHandler(deps.RelatedDocFinder, def.Name),
		objectHistory:       newObjectHistory(r, metadata.TypeDocument, r.registry, service.GetByID),
	}
	if r.keepsFiles() {
		wrapped.objectFiles = newObjectFiles(def, deps.EventWriter, service.GetByID, service.AuthorizeUpdate, r.protect)
	}
	if def.Statuses.Declared() {
		wrapped.statusHistory = statusHistoryHandler(def, service.GetByID)
	}
	if def.Sequence.Restores != "" {
		wrapped.sequence = sequenceStateHandler(def, service.GetByID)
	}
	if len(r.print.forms) > 0 {
		wrapped.print = r.printHandler(deps, def, decorated)
	}
	return wrapped
}

// autoDocumentParts is the store of the document's table parts, nil when the
// Definition declares none.
func autoDocumentParts[T any, PT documentModel[T]](def entity.Definition) domain.DocumentParts[PT] {
	if len(def.Parts) == 0 {
		return nil
	}
	return document_repo.NewPartStore[PT](def)
}

// autoRegistry gives a declared registration the registry it was added to, so
// Build can find the tables of the entities its references point to.
type autoRegistry struct {
	registry         *FactoryRegistry
	functionalOption *options.Option
}

func (a *autoRegistry) bindRegistry(r *FactoryRegistry) { a.registry = r }

// referenceTables maps each reference key of the shape to the table of the
// registered catalog or document that answers to it (its entity key or one
// of its ReferenceTypes). An unknown key is a declaration error.
func (a *autoRegistry) referenceTables(shape *autoShape) map[string]string {
	tables := map[string]string{}
	refs := shape.allRefs()
	if len(refs) == 0 {
		return tables
	}
	known := a.knownReferences()
	for _, ref := range refs {
		if ref.typed {
			continue
		}
		target, ok := known[ref.key]
		if !ok && ref.extension == nil && shape.self.Key != "" && ref.key == shape.self.Key {
			// A hierarchical catalog knows its own table without a registry.
			target, ok = shape.self, true
		}
		if !ok && ref.extension != nil && a.registry != nil {
			for _, d := range a.registry.customDocuments {
				if def := d.EntityDefinition(); def.Key == ref.key {
					target, ok = def, true
					break
				}
			}
		}
		if !ok {
			panic(fmt.Sprintf("declared reference %s → %q: no registered entity answers to this key", ref.field, ref.key))
		}
		if ref.extension != nil && target.Kind == entity.DocumentKind {
			panic(fmt.Sprintf("extension %s of %s: field %s references %q; add-on references to documents are not supported yet",
				ref.extension.owner, ref.extension.target.Key, ref.field, ref.key))
		}
		tables[ref.key] = target.Table
	}
	return tables
}

func (a *autoRegistry) knownReferences() map[string]entity.Definition {
	known := map[string]entity.Definition{}
	if a.registry == nil {
		return known
	}
	add := func(reg any, def entity.Definition) {
		known[def.Key] = def
		if provider, ok := reg.(platform.ReferenceProvider); ok {
			for _, key := range provider.ReferenceTypes() {
				if _, taken := known[key]; !taken {
					known[key] = def
				}
			}
		}
	}
	for _, c := range a.registry.catalogs {
		add(c, c.EntityDefinition())
	}
	for _, d := range a.registry.documents {
		add(d, d.EntityDefinition())
	}
	return known
}

// autoReferenceMappers resolves the shape's references for a page of models
// through the authorized reference reader; nil when it has none.
func autoReferenceMappers[PT any](shape *autoShape, tables map[string]string, factories *FactoryRegistry) (func(context.Context, ...PT) (any, error), func(PT, any) any) {
	if len(shape.allRefs()) == 0 {
		return nil, nil
	}
	resolve := func(ctx context.Context, models ...PT) (any, error) {
		resolver := postgres.NewReferenceResolver()
		seen := map[entity.TypedRef]bool{}
		var requests []domain.RefResolveRequest
		for _, model := range models {
			for _, pair := range shape.collectRefs(resolver, tables, model) {
				if !seen[pair] {
					seen[pair] = true
					requests = append(requests, domain.RefResolveRequest{RefType: pair.Type, RefID: pair.ID})
				}
			}
		}
		result, err := resolver.Resolve(ctx)
		if err != nil || len(requests) == 0 {
			return result, err
		}
		if factories == nil || factories.typedRegistry == nil {
			return nil, fmt.Errorf("unresolved typed reference metadata")
		}
		reg := factories.typedRegistry
		resolved, err := postgres.NewPresentationResolver(reg).ResolveRefs(ctx, requests)
		if err != nil {
			return nil, err
		}
		for _, r := range resolved {
			if result[r.RefType] == nil {
				result[r.RefType] = map[string]postgres.RefDisplay{}
			}
			d, _ := reg.Get(r.RefType)
			result[r.RefType][r.RefID.String()] = postgres.RefDisplay{ID: r.RefID.String(), Name: r.Presentation, TypeLabel: d.Presentation.Singular}
		}
		return result, nil
	}
	mapWithRefs := func(model PT, refs any) any {
		resolved, _ := refs.(postgres.ResolvedRefs)
		return shape.response(model, tables, resolved)
	}
	return resolve, mapWithRefs
}

// autoListRowMappers masks extensions and resolves only the header reference
// displays included in the active list projection (never table-part refs, and
// zero DB queries when no reference display is included).
func autoListRowMappers[PT any](entityName string, specs []*extensionSpec, shape *autoShape, tables map[string]string, factories *FactoryRegistry) (
	func(context.Context, map[string]bool, ...PT) (any, error),
	func(PT, any, map[string]bool) any,
) {
	resolve := func(ctx context.Context, included map[string]bool, models ...PT) (any, error) {
		if len(specs) > 0 {
			maskExtensions(ctx, entityName, specs, models)
		}
		if len(shape.refs) == 0 || (included != nil && !shape.hasRequestedRef(included)) {
			return noRefs{}, nil
		}
		resolver := postgres.NewReferenceResolver()
		seen := map[entity.TypedRef]bool{}
		var requests []domain.RefResolveRequest
		for _, model := range models {
			for _, pair := range shape.collectHeaderRefs(resolver, tables, model, included) {
				if !seen[pair] {
					seen[pair] = true
					requests = append(requests, domain.RefResolveRequest{RefType: pair.Type, RefID: pair.ID})
				}
			}
		}
		result, err := resolver.Resolve(ctx)
		if err != nil || len(requests) == 0 {
			return result, err
		}
		if factories == nil || factories.typedRegistry == nil {
			return nil, fmt.Errorf("unresolved typed reference metadata")
		}
		reg := factories.typedRegistry
		resolved, err := postgres.NewPresentationResolver(reg).ResolveRefs(ctx, requests)
		if err != nil {
			return nil, err
		}
		for _, r := range resolved {
			if result[r.RefType] == nil {
				result[r.RefType] = map[string]postgres.RefDisplay{}
			}
			d, _ := reg.Get(r.RefType)
			result[r.RefType][r.RefID.String()] = postgres.RefDisplay{ID: r.RefID.String(), Name: r.Presentation, TypeLabel: d.Presentation.Singular}
		}
		return result, nil
	}
	mapRow := func(model PT, refs any, included map[string]bool) any {
		resolved, _ := refs.(postgres.ResolvedRefs)
		return shape.listRowResponse(model, tables, resolved, included)
	}
	return resolve, mapRow
}

// autoSearchable is implemented by declared catalogs that set Search.
type autoSearchable interface{ searchFields() *platform.SearchFields }
