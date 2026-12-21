package v1

import (
	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
	"github.com/alex-bogatiuk/metapus/internal/domain/posting"
	"github.com/alex-bogatiuk/metapus/internal/domain/printing"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/variants"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	printadapter "github.com/alex-bogatiuk/metapus/internal/infrastructure/printing"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/compiler"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
	"github.com/alex-bogatiuk/metapus/internal/platform"
)

// registerDocumentRoutes registers document endpoints via the Abstract Factory registry.
// Each document type is wired by its DocumentRegistration (see document_factory.go).
// Also populates the metadata registry.
// documentPrinting is what the print template administration needs from the
// document routes: the forms, the renderer and the names of document types.
type documentPrinting struct {
	forms    *printing.PrintFormRegistry
	renderer *printadapter.Renderer
	labels   map[string]string
}

func registerDocumentRoutes(rg *gin.RouterGroup, cfg RouterConfig, factoryReg *FactoryRegistry, reg *metadata.Registry, eventWriter eventlog.Writer) documentPrinting {
	docsGroup := rg.Group("/document")

	// Use injected PostingEngine or create default
	postingEngine := cfg.PostingEngine
	if postingEngine == nil {
		docLocker := postgres.NewDocLocker()
		postingEngine = posting.NewEngine(docLocker)
	}
	// Sequences of documents (entity.SequenceRule) lock before a posting
	// reads anything.
	postingEngine.AddRecorder(postgres.NewSequenceLocker())

	// Install the registry visitor before modules can install a default.
	registryProviders := InstallRegisters(postingEngine, factoryReg)
	var movementProviders []entity.MovementProvider
	for _, module := range cfg.PostingModules {
		movementProviders = append(movementProviders, module.InstallPosting(postingEngine)...)
	}
	movementProviders = append(movementProviders, registryProviders...)
	// Shortage messages name warehouses and items as the user may read them.
	for _, register := range factoryReg.AccumulationRegisters() {
		register.BindNames(postgres.NewRefResolverRepo(reg))
	}

	printRegistry := documentPrintForms(factoryReg)
	printRenderer, printErr := printadapter.NewRenderer()
	if printErr != nil {
		cfg.Logger.Errorw("failed to load print templates", "error", printErr)
	} else {
		printRenderer.WithOverrides(postgres.PrintTemplateRepo{})
	}
	labels := map[string]string{}

	deps := DocumentDeps{
		BaseHandler:      handlers.NewBaseHandler(),
		PostingEngine:    postingEngine,
		Numerator:        cfg.Numerator,
		PolicyEngine:     cfg.PolicyEngine,
		EventWriter:      eventWriter,
		OutboxPublisher:  postgres.NewOutboxPublisher(),
		PrintRegistry:    printRegistry,
		PrintRenderer:    printRenderer,
		PDFRenderer:      cfg.PDFRenderer,
		RelatedDocFinder: postgres.NewRelatedDocRepo(reg),
		StepUpGuard: func(actionCode string) gin.HandlerFunc {
			return middleware.SensitiveActionGuard(cfg.MFARepo, actionCode, cfg.EventLogRepo)
		},
		StepUpChecker:       cfg.MFARepo,
		MovementProviders:   movementProviders,
		MovementRefResolver: postgres.NewRefResolverRepo(reg),
		SettingsRepo:        postgres.NewSettingsRepo(),
	}

	// Build refEndpoints from catalog factories for document metadata
	refEndpoints := map[string]string{
		"parent": "",
	}
	for _, factory := range factoryReg.Catalogs() {
		if rp, ok := factory.(platform.ReferenceProvider); ok {
			for _, refType := range rp.ReferenceTypes() {
				refEndpoints[refType] = "/catalog/" + factory.RoutePrefix()
			}
		}
	}

	// Iterate over registered document factories
	factoryReg.checkBasisRules()
	for _, factory := range factoryReg.Documents() {
		handler := factory.Build(deps)
		caps := documentCapabilitiesForStandardRegistration(factory, handler)
		RegisterDocumentRoutes(docsGroup.Group("/"+factory.RoutePrefix()), handler, factory.Permission(), caps)
		registerDocumentMetadata(factory, factoryReg, reg, refEndpoints, caps)
		if def, ok := reg.Get(factory.EntityName()); ok {
			labels[factory.EntityDefinition().Key] = def.Presentation.Singular
		}
		if basedOn := factoryReg.basedOnMetadata(factory.EntityDefinition().Key); len(basedOn) > 0 {
			if def, ok := reg.Get(factory.EntityName()); ok {
				def.CreateBasedOn = basedOn
				reg.Register(def)
			}
		}
	}

	for _, factory := range factoryReg.CustomDocuments() {
		factory.RegisterRoutes(docsGroup.Group("/"+factory.RoutePrefix()), deps)
		caps := documentCapabilitiesForCustomRegistration(factory)
		registerDocumentMetadata(factory, factoryReg, reg, refEndpoints, caps)
		if def, ok := reg.Get(factory.EntityName()); ok {
			labels[factory.EntityDefinition().Key] = def.Presentation.Singular
		}
	}
	return documentPrinting{forms: printRegistry, renderer: printRenderer, labels: labels}
}

type documentMetadataRegistration interface {
	entity.DefinitionProvider
	RoutePrefix() string
	Permission() string
	EntityName() string
}

func documentCapabilitiesForStandardRegistration(factory DocumentRegistration, handler DocumentRouteHandler) metadata.DocumentCapabilities {
	if provider, ok := factory.(DocumentCapabilitiesProvider); ok {
		return provider.DocumentCapabilities()
	}
	return InferDocumentCapabilities(handler)
}

func documentCapabilitiesForCustomRegistration(factory CustomDocumentRegistration) metadata.DocumentCapabilities {
	if provider, ok := factory.(DocumentCapabilitiesProvider); ok {
		return provider.DocumentCapabilities()
	}
	return metadata.DocumentCapabilities{
		List: true,
		Read: true,
	}
}

func documentActions(factory documentMetadataRegistration) []metadata.EntityActionDef {
	if provider, ok := factory.(DocumentActionsProvider); ok {
		return provider.DocumentActions()
	}
	return nil
}

func registerDocumentMetadata(factory documentMetadataRegistration, factories *FactoryRegistry, reg *metadata.Registry, refEndpoints map[string]string, caps metadata.DocumentCapabilities) {
	// Auto-register metadata (optional: Inspectable, Presentable)
	var def metadata.EntityDef
	if insp, ok := factory.(platform.Inspectable); ok {
		def = metadata.Inspect(insp.EntityStruct(), factory.EntityName(), metadata.TypeDocument)
	} else {
		def = metadata.EntityDef{Name: factory.EntityName(), Type: metadata.TypeDocument}
	}
	if pres, ok := factory.(platform.Presentable); ok {
		def.Presentation = pres.EntityPresentation()
	}
	identity := factory.EntityDefinition()
	def.Key = identity.Key
	def.Option = entityOptionKey(factory)
	def.ReadPermission = identity.Permission() + ":read"
	def.RoutePrefix = identity.Route
	def.Capabilities = &caps
	def.Actions = documentActions(factory)
	def.TableName = identity.Table
	bindMovementSources(&def, factory)
	def.AddOnMovementSources = factories.addOnMovementColumns(def.Key, def.MovementSources)
	metadata.MustBindParts(&def, identity)
	appendExtensionMetadata(&def, factory)
	def.RestoresSequence = identity.Sequence.Restores
	if err := metadata.BindStatuses(&def, identity, func(action string) string { return domain.StatusPermission(identity, action) }); err != nil {
		panic(err)
	}

	def.SetRefEndpoints(refEndpoints)
	def.RLSDimensions = identity.RLSDimensions
	if rls, ok := factory.(platform.RLSProvider); ok {
		def.RLSDimensions = rls.RLSDimensions()
	}
	if insp, ok := factory.(platform.Inspectable); ok && len(def.RLSDimensions) > 0 {
		mustValidateRLSDimensions(factory.EntityName(), insp.EntityStruct(), def.RLSDimensions)
	}
	if sf, ok := factory.(platform.SearchFieldsProvider); ok {
		fields := sf.SearchableFields()
		def.SearchColumns = &metadata.SearchColumns{
			SearchCols:  fields.SearchCols,
			TitleCol:    fields.TitleCol,
			SubtitleCol: fields.SubtitleCol,
		}
	}
	def.ResolveTypedRefs(factories.refNames)
	reg.Register(def)
}

// registerRegisterRoutes registers accumulation register endpoints via the factory registry.
func registerRegisterRoutes(rg *gin.RouterGroup, cfg RouterConfig, factoryReg *FactoryRegistry, metadataReg *metadata.Registry) {
	registers := rg.Group("/registers")
	for _, reg := range factoryReg.Registers() {
		if readable, ok := reg.(ReadMetadataRegistration); ok {
			metadataReg.Register(InspectReadMetadata(readable, metadata.TypeRegister))
		}
		reg.RegisterRoutes(registers.Group("/"+reg.RoutePrefix()), cfg)
	}
	registerAccumulationMetadata(factoryReg, metadataReg)
}

// registerReportRoutes registers report endpoints via the factory registry.
// All reports use the Dataset-based Query Engine.
func registerReportRoutes(rg *gin.RouterGroup, cfg RouterConfig, factoryReg *FactoryRegistry, reg *metadata.Registry) *compiler.Compiler {
	reportsGroup := rg.Group("/reports")

	datasets := factoryReg.Datasets()
	if len(datasets) == 0 {
		return nil
	}

	baseHandler := handlers.NewBaseHandler()
	comp := NewReportCompiler(factoryReg, reg, cfg.PolicyEngine)
	mountDatasetReports(reportsGroup, comp, reg, datasets)

	variantRepo := postgres.NewReportVariantRepo()
	datasetPermissions := make(map[string]string, len(datasets))
	for _, ds := range datasets {
		datasetPermissions[ds.Key] = ds.Permission
	}
	variantSvc := variants.NewService(variantRepo, datasetPermissions)
	variantHandler := handlers.NewReportVariantHandler(baseHandler, variantSvc)

	for _, ds := range datasets {
		reportsGroup.GET("/"+ds.Key+"/variants", middleware.RequirePermission(ds.Permission), variantHandler.GetList(ds.Key))
	}

	reportsGroup.POST("/variants", variantHandler.Create)
	reportsGroup.PUT("/variants/:id", variantHandler.Update)
	reportsGroup.DELETE("/variants/:id", variantHandler.Delete)

	return comp
}

// MountReportRoutes mounts the report of every dataset of factories under
// group as the server does: its metadata, query, export and grouping behind
// the dataset's permission, run by the server's compiler. Tests of a
// configuration call it to reach the server's report handlers.
func MountReportRoutes(group *gin.RouterGroup, factories *FactoryRegistry, reg *metadata.Registry, policies *security.PolicyEngine) *compiler.Compiler {
	comp := NewReportCompiler(factories, reg, policies)
	mountDatasetReports(group, comp, reg, factories.Datasets())
	return comp
}

// mountDatasetReports mounts the report endpoints of datasets under group.
func mountDatasetReports(group *gin.RouterGroup, comp *compiler.Compiler, reg *metadata.Registry, datasets []*schema.Dataset) {
	dsHandler := handlers.NewDatasetReportHandler(handlers.NewBaseHandler(), comp, reg)
	for _, ds := range datasets {
		report := group.Group("/" + ds.Key)
		report.Use(middleware.RequirePermission(ds.Permission))
		report.GET("/metadata", dsHandler.HandleMeta(ds.Key))
		report.POST("", dsHandler.HandleExecute(ds.Key))
		report.POST("/export", dsHandler.HandleExport(ds.Key))
		report.POST("/grouped", dsHandler.HandleGrouped(ds.Key))
		report.POST("/drilldown", dsHandler.HandleDrillDown(ds.Key))
	}
}

// documentPrintForms collects the print forms that document registrations
// declare through PrintFormsProvider.
func documentPrintForms(factoryReg *FactoryRegistry) *printing.PrintFormRegistry {
	registry := printing.NewPrintFormRegistry()
	for _, factory := range factoryReg.Documents() {
		if provider, ok := factory.(PrintFormsProvider); ok {
			for _, form := range provider.PrintForms() {
				registry.Register(factory.EntityDefinition().Key, form)
			}
		}
	}
	return registry
}
