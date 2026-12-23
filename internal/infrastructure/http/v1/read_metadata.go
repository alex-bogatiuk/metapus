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

// InspectReadMetadata is shared by HTTP and scheduled reports. In particular,
// permission and RLS dimensions always come from the same factory registration.
func InspectReadMetadata(factory ReadMetadataRegistration, kind metadata.EntityType) metadata.EntityDef {
	def := metadata.EntityDef{Name: factory.EntityName(), Type: kind}
	if inspector, ok := factory.(platform.Inspectable); ok {
		def = metadata.Inspect(inspector.EntityStruct(), factory.EntityName(), kind)
	}
	if provider, ok := factory.(entity.DefinitionProvider); ok {
		identity := provider.EntityDefinition()
		def.Key = identity.Key
		def.ReadPermission = identity.Permission() + ":read"
		def.RoutePrefix = identity.Route
		def.TableName = identity.Table
		def.RLSDimensions = maps.Clone(identity.RLSDimensions)
		metadata.MustBindParts(&def, identity)
		metadata.BindHierarchy(&def, identity)
	} else if kind == metadata.TypeRegister {
		def.Key = deriveEntityKey(factory.Permission())
		def.ReadPermission = factory.Permission() + ":read"
		def.RoutePrefix = factory.RoutePrefix()
		if table, ok := factory.(platform.TableNameProvider); ok {
			def.TableName = table.TableName()
		}
	} else {
		panic("readable entity requires a definition: " + factory.EntityName())
	}

	if rls, ok := factory.(platform.RLSProvider); ok {
		def.RLSDimensions = rls.RLSDimensions()
	}
	if inspector, ok := factory.(platform.Inspectable); ok && len(def.RLSDimensions) > 0 {
		mustValidateRLSDimensions(factory.EntityName(), inspector.EntityStruct(), def.RLSDimensions)
	}
	if pres, ok := factory.(platform.Presentable); ok {
		def.Presentation = pres.EntityPresentation()
	}
	bindMovementSources(&def, factory)
	return def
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

func BuildReadRegistry(factories *FactoryRegistry) *metadata.Registry {
	registry := metadata.NewRegistry()
	register := func(factory ReadMetadataRegistration, kind metadata.EntityType) {
		def := InspectReadMetadata(factory, kind)
		if kind == metadata.TypeCatalog {
			catalog := factory.(CatalogRegistration)
			bindCatalogOwnerMetadata(&def, catalog.EntityDefinition(), factories)
		}
		if kind == metadata.TypeDocument {
			def.AddOnMovementSources = factories.addOnMovementColumns(def.Key, def.MovementSources)
		}
		appendExtensionMetadata(&def, factory)
		def.ResolveTypedRefs(factories.refNames)
		registry.Register(def)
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
		if readable, ok := factory.(ReadMetadataRegistration); ok {
			register(readable, metadata.TypeRegister)
		}
	}
	registerAccumulationMetadata(factories, registry)
	factories.bindOwnerReferenceMappings(registry)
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
	var models []ReadMetadataRegistration
	add := func(f ReadMetadataRegistration) {
		d := f.(entity.DefinitionProvider).EntityDefinition()
		r.refNames[d.Key] = f.EntityName()
		allRefNames[d.Key] = f.EntityName()
		tables[f.EntityName()] = d.Table
		if pres, ok := f.(platform.Presentable); ok {
			labels[d.Name] = pres.EntityPresentation().Singular
		}
		models = append(models, f)
	}
	for _, f := range r.catalogs {
		add(f)
	}
	for _, f := range r.documents {
		add(f)
	}
	for _, f := range r.customDocuments {
		add(f)
	}
	for _, f := range models {
		if rp, ok := f.(platform.ReferenceProvider); ok {
			for _, alias := range rp.ReferenceTypes() {
				if _, taken := allRefNames[alias]; !taken {
					allRefNames[alias] = f.EntityName()
				}
			}
		}
	}
	for _, f := range models {
		if inspector, ok := f.(platform.Inspectable); ok {
			identity := f.(entity.DefinitionProvider).EntityDefinition()
			d := metadata.Inspect(inspector.EntityStruct(), f.EntityName(), metadata.TypeDocument)
			d.TableName = identity.Table
			d.RLSDimensions = maps.Clone(identity.RLSDimensions)
			if rls, ok := f.(platform.RLSProvider); ok {
				d.RLSDimensions = rls.RLSDimensions()
			}
			metadata.MustBindParts(&d, identity)
			appendExtensionMetadata(&d, f)
			d.ResolveTypedRefs(r.refNames)
			fields = r.bindModelOptions(fields, identity.Key, d)
			for _, field := range d.Fields {
				hasRefs = hasRefs || field.Type == metadata.TypeTypedRef
			}
			for _, part := range d.TableParts {
				for _, field := range part.Columns {
					hasRefs = hasRefs || field.Type == metadata.TypeTypedRef
				}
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
			fields = r.bindDimension(fields, reg.Schema().Key, dim.Column, dim.Column, dim.Option, currencyCols[dim.Column], false)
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
			lockOrder := postgres.TypedLockTableOrder(registry)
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
					domain.BindTypedReferenceGuard(d.ReadModel, postgres.NewTypedGuard(r.typedRegistry, d.Name, r.settings, r.information...), typedFilterIndex(d))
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
