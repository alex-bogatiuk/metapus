package v1

import (
	"fmt"
	"maps"
	"reflect"
	"strings"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/compiler"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
	"github.com/alex-bogatiuk/metapus/internal/platform"
)

type ReadMetadataRegistration interface {
	EntityName() string
	Permission() string
	RoutePrefix() string
}

// describeEntity is the metadata of one registered entity, the same for the
// server, the worker and reports. Only what exists once routes are mounted, a
// document's capabilities, is added by the server (bindCapabilities).
func describeEntity(factory ReadMetadataRegistration, kind metadata.EntityType, factories *FactoryRegistry) metadata.EntityDef {
	def := metadata.EntityDef{Name: factory.EntityName(), Type: kind}
	inspectable, inspected := factory.(platform.Inspectable)
	if inspected {
		def = metadata.Inspect(inspectable.EntityStruct(), factory.EntityName(), kind)
	}
	bindMovementSources(&def, factory)
	if provider, ok := factory.(entity.DefinitionProvider); ok {
		identity := provider.EntityDefinition()
		def.Key = identity.Key
		def.ReadPermission = identity.Permission() + ":read"
		def.RoutePrefix = identity.Route
		def.TableName = identity.Table
		def.Option = entityOptionKey(factory)
		def.RLSDimensions = maps.Clone(identity.RLSDimensions)
		metadata.MustBindParts(&def, identity)
		metadata.BindCode(&def, identity)
		metadata.BindHierarchy(&def, identity)
		if kind == metadata.TypeCatalog {
			bindCatalogOwnerMetadata(&def, identity, factories)
		}
		appendExtensionMetadata(&def, factory)
		markMassEdit(&def, factory)
		_, def.History = factory.(keepsHistory)
		if files, ok := factory.(keepsFiles); ok {
			def.Attachments = files.keepsFiles()
		}
		if kind == metadata.TypeDocument {
			describeDocument(&def, factory, identity, factories)
		}
	} else if kind == metadata.TypeRegister {
		def.Key = deriveEntityKey(factory.Permission())
		def.ReadPermission = factory.Permission() + ":read"
		def.RoutePrefix = factory.RoutePrefix()
		if table, ok := factory.(platform.TableNameProvider); ok {
			def.TableName = table.TableName()
		}
		if register, ok := factory.(RegisterRegistration); ok {
			def.RegisterKind = register.RegisterKind()
		}
	} else {
		panic("readable entity requires a definition: " + factory.EntityName())
	}

	if rls, ok := factory.(platform.RLSProvider); ok {
		def.RLSDimensions = rls.RLSDimensions()
	}
	if inspected && len(def.RLSDimensions) > 0 {
		mustValidateRLSDimensions(factory.EntityName(), inspectable.EntityStruct(), def.RLSDimensions)
	}
	if pres, ok := factory.(platform.Presentable); ok {
		def.Presentation = pres.EntityPresentation()
	}
	if auto, ok := factory.(autoSearchable); ok {
		if fields := auto.searchFields(); fields != nil {
			def.SearchColumns = &metadata.SearchColumns{SearchCols: fields.SearchCols, TitleCol: fields.TitleCol, SubtitleCol: fields.SubtitleCol}
		}
	}
	if scanner, ok := factory.(interface{ scans() bool }); ok {
		def.Scan = scanner.scans()
	}
	def.ResolveTypedRefs(factories.refNames)
	return def
}

func describeDocument(def *metadata.EntityDef, factory ReadMetadataRegistration, identity entity.Definition, factories *FactoryRegistry) {
	def.AddOnMovementSources = factories.addOnMovementColumns(def.Key, def.MovementSources)
	if provider, ok := factory.(DocumentActionsProvider); ok {
		def.Actions = provider.DocumentActions()
	}
	def.RestoresSequence = identity.Sequence.Restores
	if err := metadata.BindStatuses(def, identity, func(action string) string { return domain.StatusPermission(identity, action) }); err != nil {
		panic(err)
	}
	def.CreateBasedOn = factories.basedOnMetadata(def.Key)
	bindPickColumns(def, factory)
	bindPartFills(def, factory)
}

// bindCapabilities adds to a document's metadata what its mounted routes serve.
func bindCapabilities(reg *metadata.Registry, entityName string, caps metadata.DocumentCapabilities) {
	def, ok := reg.Get(entityName)
	if !ok {
		panic("metadata of a mounted entity is missing: " + entityName)
	}
	def.Capabilities = &caps
	reg.Register(def)
}

func bindMovementSources(def *metadata.EntityDef, factory ReadMetadataRegistration) {
	if sources, ok := factory.(platform.MovementSourceProvider); ok {
		def.MovementSources = sources.MovementSources()
	}
}

// mustValidateRLSDimensions verifies at registration time that every RLS DB
// column declared by an entity actually exists on its Go model's db tags.
func mustValidateRLSDimensions(entityName string, sample any, dims map[string]string) {
	if sample == nil || len(dims) == 0 {
		return
	}
	cols := map[string]bool{}
	collectStructDBColumns(reflect.TypeOf(sample), cols)
	for dim, col := range dims {
		if !cols[col] {
			panic(fmt.Sprintf("entity %q: RLS dimension %q references unknown db column %q", entityName, dim, col))
		}
	}
}

func collectStructDBColumns(t reflect.Type, out map[string]bool) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return
	}
	for i := range t.NumField() {
		f := t.Field(i)
		if f.Anonymous {
			collectStructDBColumns(f.Type, out)
			continue
		}
		tag := strings.Split(f.Tag.Get("db"), ",")[0]
		if tag != "" && tag != "-" {
			out[tag] = true
		}
	}
}

// BuildReadRegistry describes every registered entity and register. The server
// adds to it what its routes serve; the worker and reports read it as it is.
func BuildReadRegistry(factories *FactoryRegistry) *metadata.Registry {
	registry := metadata.NewRegistry()
	register := func(factory ReadMetadataRegistration, kind metadata.EntityType) {
		registry.Register(describeEntity(factory, kind, factories))
		if refs, ok := factory.(platform.ReferenceProvider); ok {
			for _, ref := range refs.ReferenceTypes() {
				registry.RegisterReferenceMapping(ref, factory.EntityName())
			}
		}
	}
	for _, factory := range factories.Catalogs() {
		register(factory, metadata.TypeCatalog)
	}
	for _, factory := range factories.Documents() {
		register(factory, metadata.TypeDocument)
	}
	for _, factory := range factories.CustomDocuments() {
		register(factory, metadata.TypeDocument)
	}
	for _, factory := range factories.Registers() {
		register(factory, metadata.TypeRegister)
	}
	registerAccumulationMetadata(factories, registry)
	registerInformationMetadata(factories, registry)
	for _, def := range factories.policyRecords {
		if _, exists := registry.ByKey(def.Key); exists {
			panic("duplicate processing policy: " + def.Key)
		}
		registry.Register(def)
	}
	return registry
}

// ResolveMetadata binds references, field options and report datasets after all layers have registered.
func (r *FactoryRegistry) ResolveMetadata() {
	var fields []options.Field
	r.refNames = map[string]string{}
	allRefNames := map[string]string{}
	labels := map[string]string{}
	tables := map[string]string{}
	hasRefs := false
	type model struct {
		ReadMetadataRegistration
		kind metadata.EntityType
	}
	var models []model
	add := func(f ReadMetadataRegistration, kind metadata.EntityType) {
		d := f.(entity.DefinitionProvider).EntityDefinition()
		r.refNames[d.Key] = f.EntityName()
		allRefNames[d.Key] = f.EntityName()
		tables[f.EntityName()] = d.Table
		if pres, ok := f.(platform.Presentable); ok {
			labels[d.Name] = pres.EntityPresentation().Singular
		}
		models = append(models, model{f, kind})
	}
	for _, f := range r.catalogs {
		add(f, metadata.TypeCatalog)
	}
	for _, f := range r.documents {
		add(f, metadata.TypeDocument)
	}
	for _, f := range r.customDocuments {
		add(f, metadata.TypeDocument)
	}
	for _, f := range models {
		if rp, ok := f.ReadMetadataRegistration.(platform.ReferenceProvider); ok {
			for _, alias := range rp.ReferenceTypes() {
				if _, taken := allRefNames[alias]; !taken {
					allRefNames[alias] = f.EntityName()
				}
			}
		}
	}
	for _, f := range models {
		d := describeEntity(f.ReadMetadataRegistration, f.kind, r)
		fields = r.bindModelOptions(fields, d.Key, d)
		fields = r.bindPartFillOptions(fields, d.Key, f.ReadMetadataRegistration)
		r.checkOwnerFields(d)
		for _, field := range d.Fields {
			hasRefs = hasRefs || field.Type == metadata.TypeTypedRef
		}
		for _, part := range d.TableParts {
			for _, field := range part.Columns {
				hasRefs = hasRefs || field.Type == metadata.TypeTypedRef
			}
		}
	}
	// Registers resolve their composite dimensions before any registry
	// describes them: report datasets bind against the resolved names.
	resolve := func(path string, keys []string) []string { return metadata.ResolveRefNames(path, keys, r.refNames) }
	for _, reg := range r.accumulation {
		reg.Schema().BindTypedRefs(resolve, labels)
		currencyCols := map[string]bool{}
		for _, res := range reg.Schema().Resources {
			if res.Currency != "" {
				currencyCols[res.Currency] = true
			}
		}
		rlsCols := map[string]bool{}
		for _, col := range reg.Schema().RLSDimensions {
			rlsCols[col] = true
		}
		if option := reg.Schema().Option; option != "" {
			r.checkFieldOption(r.registerOwners[reg.Schema().Key].Kind, reg.Schema().Key, "option", option)
			fields = append(fields, options.Field{Entity: reg.Schema().Key, Option: option})
		}
		for _, dim := range reg.Schema().Dimensions {
			fields = r.bindDimension(fields, reg.Schema().Key, dim.Column, dim.JSON, dim.Option, currencyCols[dim.Column], rlsCols[dim.Column])
		}
		hasRefs = hasRefs || reg.Schema().HasTypedRefs()
	}
	for _, reg := range r.information {
		reg.Schema().BindTypedRefs(resolve, tables)
		currencyCols := map[string]bool{}
		for _, res := range reg.Schema().Resources {
			if res.Currency != "" {
				currencyCols[res.Currency] = true
			}
		}
		for _, dim := range reg.Schema().Dimensions {
			fields = r.bindDimension(fields, reg.Schema().Key, dim.Column, dim.JSON, dim.Option, currencyCols[dim.Column], false)
		}
		hasRefs = hasRefs || reg.Schema().HasTypedRefs()
	}
	hasRefs = r.resolveSettings(allRefNames, tables) || hasRefs
	r.fieldOptions = options.NewFields(options.NewService(r.options, postgres.NewOptionsRepo(), nil), fields)
	if hasRefs || len(r.datasets) > 0 {
		registry := BuildReadRegistry(r)
		for j, ds := range r.datasets {
			r.datasets[j] = compiler.BindDataset(registry, ds)
		}
		if hasRefs {
			guards := postgres.NewTypedGuards(registry, r.settings, r.information...)
			lockOrder := guards.TableOrder()
			for _, reg := range r.information {
				if reg.Schema().HasTypedRefs() {
					reg.Schema().SetLockOrder(lockOrder)
					reg.Schema().SetRefNames(allRefNames)
				}
			}
			for _, reg := range r.accumulation {
				if reg.Schema().HasTypedRefs() {
					reg.Schema().SetLockOrder(lockOrder)
					reg.Schema().SetRefTables(tables)
					reg.Schema().SetRefNames(allRefNames)
				}
			}
			r.typedRegistry = registry
			for _, d := range r.typedRegistry.List() {
				if d.ReadModel != nil && (d.Type == metadata.TypeCatalog || d.Type == metadata.TypeDocument) {
					domain.BindTypedReferenceGuard(d.ReadModel, guards.ForEntity(d.Name), typedFilterIndex(d))
				}
			}
		}
	}
}

func typedFilterIndex(d metadata.EntityDef) map[string][]string {
	fields := map[string][]string{}
	register := func(prefix string, columns []metadata.FieldDef) {
		for _, field := range columns {
			if field.Type == metadata.TypeTypedRef {
				col := field.DBColumn
				if field.Extension != nil {
					col = field.Extension.Column
				}
				fields[prefix+col] = field.AllowedRefTypes
			}
		}
	}
	register("", d.Fields)
	for _, part := range d.TableParts {
		register(part.Name+".", part.Columns)
		register(entity.SnakeCase(part.Name)+".", part.Columns)
	}
	return fields
}

// ProcessingPolicy publishes the fields of a private record for the security
// profile editor. It grants no generic list, lookup or write endpoint. The
// owning commands apply the policies before projecting or changing a record.
func ProcessingPolicy[T any](r *FactoryRegistry, key, label, owner string) {
	def := metadata.Inspect(new(T), key, metadata.TypeProcessing)
	def.Key = key
	def.ReadPermission = "processing:" + owner + ":run"
	def.Presentation = metadata.Presentation{Singular: label, Plural: label}
	r.policyRecords = append(r.policyRecords, def)
}
