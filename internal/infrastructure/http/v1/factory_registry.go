// Package v1 provides HTTP API version 1.
// factory_registry.go — Extensible registry for catalog and document factories.
// Replaces hardcoded var slices, enabling client extensions without core modification.
package v1

import (
	"fmt"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/application/processing"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/domain/auth"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
	"github.com/alex-bogatiuk/metapus/internal/domain/settings"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/contracts/spec"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/readpolicy"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/register_repo"
	"github.com/alex-bogatiuk/metapus/internal/platform"
)

// RegisterRegistration is a register with a table and routes of its own, for
// one no declarative kind (accumulation, information) fits. Its description is
// mandatory: metadata, the role editor and security profiles know the register
// only from it. The routes check Permission()+":read" and read records through
// readaccess, which applies the profile's field policies and rules.
type RegisterRegistration interface {
	// ReadMetadataRegistration names the register, its URL path segment and
	// its permission base "register:<key>".
	ReadMetadataRegistration
	// Inspectable gives the record whose fields the metadata describes.
	platform.Inspectable
	platform.Presentable
	platform.TableNameProvider
	// RegisterKind is the kind the register is listed under.
	RegisterKind() metadata.RegisterKind
	// RegisterRoutes builds the handler and mounts routes on the group.
	RegisterRoutes(group *gin.RouterGroup, cfg RouterConfig)
}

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
type FactoryRegistry struct {
	policyRecords      []metadata.EntityDef
	processings        *processing.Registry
	fieldOptions       *options.Fields
	typedRegistry      *metadata.Registry
	refNames           map[string]string
	datasetExecutors   map[string]readpolicy.DatasetExecutor
	catalogs           []CatalogRegistration
	documents          []DocumentRegistration
	customDocuments    []CustomDocumentRegistration
	registers          []RegisterRegistration
	accumulation       []accumulation.Declared
	information        []information.Declared
	settings           []settings.DeclaredGroup
	settingTables      map[string]string
	basis              []BasisRule
	datasets           []*schema.Dataset
	extensions         []ExtensionRegistration
	layer              RegistrationLayer
	registerOwners     map[string]RegistrationLayer
	documentOwners     map[string]RegistrationLayer
	catalogLayers      map[string]RegistrationLayer
	movementSources    []registeredMovementSource
	points             map[string]pointRegistration
	options            []options.Declared
	roles              []auth.DeclaredRole
	declarationsClosed bool
	pointsResolved     bool
}

// LayerKind identifies which application layer contributes a registration.
type LayerKind int

const (
	LayerPlatform LayerKind = iota + 1
	LayerBase
	LayerAddOn
	LayerExtensions
)

// RegistrationLayer names the layer currently contributing registrations.
type RegistrationLayer struct {
	Kind LayerKind
	Name string
}

// RegisterInLayer labels registrations made by fn. It is an assembly
// function and is deliberately absent from the SDK registry API.
func RegisterInLayer(reg *FactoryRegistry, layer RegistrationLayer, fn func(*FactoryRegistry)) {
	previous := reg.layer
	reg.layer = layer
	defer func() { reg.layer = previous }()
	fn(reg)
}

// NewFactoryRegistry creates an empty registry.
func NewFactoryRegistry() *FactoryRegistry {
	return &FactoryRegistry{processings: processing.NewRegistry(parameterViolation)}
}

// RegisterCatalog adds a catalog factory to the registry.
func (r *FactoryRegistry) RegisterCatalog(reg CatalogRegistration) {
	if r.declarationsClosed {
		panic("catalog declarations are closed: " + reg.EntityDefinition().Key)
	}
	r.validateEntity(reg, entity.CatalogKind)
	r.checkEntityOption(reg)
	r.bind(reg)
	r.catalogs = append(r.catalogs, reg)
	if r.catalogLayers == nil {
		r.catalogLayers = make(map[string]RegistrationLayer)
	}
	r.catalogLayers[reg.EntityDefinition().Key] = r.layer
}

// RegisterDocument adds a document factory to the registry.
func (r *FactoryRegistry) RegisterDocument(reg DocumentRegistration) {
	r.validateEntity(reg, entity.DocumentKind)
	r.checkEntityOption(reg)
	r.bind(reg)
	r.documents = append(r.documents, reg)
	r.rememberDocumentOwner(reg)
}

// RegisterCustomDocument adds a document-scoped workflow that does not expose
// the standard CRUD/post/unpost route set.
func (r *FactoryRegistry) RegisterCustomDocument(reg CustomDocumentRegistration) {
	r.validateEntity(reg, entity.DocumentKind)
	r.customDocuments = append(r.customDocuments, reg)
	r.rememberDocumentOwner(reg)
}

func (r *FactoryRegistry) rememberDocumentOwner(reg entity.DefinitionProvider) {
	if r.documentOwners == nil {
		r.documentOwners = make(map[string]RegistrationLayer)
	}
	r.documentOwners[reg.EntityDefinition().Key] = r.layer
}

// bind lets a declared registration look up other registrations at Build.
func (r *FactoryRegistry) bind(reg any) {
	if b, ok := reg.(interface{ bindRegistry(*FactoryRegistry) }); ok {
		b.bindRegistry(r)
	}
}

type entityIdentity interface {
	entity.DefinitionProvider
	EntityName() string
	RoutePrefix() string
	Permission() string
}

func (r *FactoryRegistry) validateEntity(reg entityIdentity, kind entity.Kind) {
	if reg.EntityName() == "" || reg.RoutePrefix() == "" || !strings.HasPrefix(reg.Permission(), string(kind)+":") {
		panic(fmt.Sprintf("invalid %s registration: %q", kind, reg.EntityName()))
	}
	def := reg.EntityDefinition()
	if err := def.Validate(); err != nil {
		panic(err)
	}
	if def.Kind != kind || def.EntityName() != reg.EntityName() || def.RoutePrefix() != reg.RoutePrefix() || def.Permission() != reg.Permission() {
		panic("entity registration disagrees with its definition: " + reg.EntityName())
	}

	check := func(existing entityIdentity, existingKind entity.Kind) {
		if strings.EqualFold(existing.EntityName(), reg.EntityName()) || existing.Permission() == reg.Permission() || (existingKind == kind && existing.RoutePrefix() == reg.RoutePrefix()) {
			panic("duplicate entity registration: " + reg.EntityName())
		}
		if !existing.EntityDefinition().Sequence.SplitsLike(def.Sequence) {
			panic(fmt.Sprintf("entities %s and %s split one sequence of documents differently", existing.EntityName(), reg.EntityName()))
		}
	}
	for _, existing := range r.catalogs {
		check(existing, entity.CatalogKind)
	}
	for _, existing := range r.documents {
		check(existing, entity.DocumentKind)
	}
	for _, existing := range r.customDocuments {
		check(existing, entity.DocumentKind)
	}
}

// RegisterRegister adds a register with a table and routes of its own.
func (r *FactoryRegistry) RegisterRegister(reg RegisterRegistration) {
	if kind := reg.RegisterKind(); kind != metadata.KindAccumulation && kind != metadata.KindInformation {
		panic(fmt.Sprintf("register %q has unknown kind %q", reg.EntityName(), kind))
	}
	r.registers = append(r.registers, reg)
}

// RegisterAccumulation adds a declarative accumulation register and binds
// it to the platform's PostgreSQL store. Documents that implement
// accumulation.Source move it when posted, its movements show in the
// document's movements, and the tenant migration checks its tables. Keys and
// tables are unique.
func (r *FactoryRegistry) RegisterAccumulation(reg accumulation.Declared) {
	schema := reg.Schema()
	for _, existing := range r.accumulation {
		if existing.Schema().Key == schema.Key || existing.Schema().Table == schema.Table {
			panic("duplicate accumulation register: " + schema.Key)
		}
	}
	for _, existing := range r.information {
		checkRegisterCollision(schema, existing.Schema())
	}
	r.rememberRegisterOwner(schema.Key)
	reg.Bind(register_repo.NewAccumulationStore())
	r.accumulation = append(r.accumulation, reg)
}

// RegisterInformation adds a declarative information register and binds it
// to the platform's PostgreSQL store. A Recorder register is posted by the
// documents that record it; the tenant migration checks its table.
func (r *FactoryRegistry) RegisterInformation(reg information.Declared) {
	schema := reg.Schema()
	for _, existing := range r.information {
		if existing.Schema().Key == schema.Key || existing.Schema().Table == schema.Table {
			panic("duplicate information register: " + schema.Key)
		}
	}
	for _, existing := range r.accumulation {
		checkRegisterCollision(existing.Schema(), schema)
	}
	r.rememberRegisterOwner(schema.Key)
	reg.Bind(register_repo.NewInformationStore())
	r.information = append(r.information, reg)
}

func (r *FactoryRegistry) rememberRegisterOwner(key string) {
	if r.registerOwners == nil {
		r.registerOwners = make(map[string]RegistrationLayer)
	}
	r.registerOwners[key] = r.layer
}

func checkRegisterCollision(acc *accumulation.Schema, info *information.Schema) {
	if acc.Key == info.Key || info.Table == acc.Table || info.Table == acc.MovementsTable() || info.Table == acc.BalancesTable() {
		panic(fmt.Sprintf("accumulation register %q conflicts with information register %q", acc.Key, info.Key))
	}
}

// InformationRegisters returns the declarative information registers.
func (r *FactoryRegistry) InformationRegisters() []information.Declared {
	return slices.Clone(r.information)
}

// AccumulationRegisters returns the declarative accumulation registers.
func (r *FactoryRegistry) AccumulationRegisters() []accumulation.Declared {
	return slices.Clone(r.accumulation)
}

// Catalogs returns all registered catalog factories.
func (r *FactoryRegistry) Catalogs() []CatalogRegistration {
	return r.catalogs
}

// Documents returns all registered document factories.
func (r *FactoryRegistry) Documents() []DocumentRegistration {
	return r.documents
}

// CustomDocuments returns all custom document workflow registrations.
func (r *FactoryRegistry) CustomDocuments() []CustomDocumentRegistration {
	return r.customDocuments
}

// Registers returns the registers with routes of their own.
func (r *FactoryRegistry) Registers() []RegisterRegistration {
	return r.registers
}

// RegisterProcessing contributes a non-CRUD scenario to this configuration stack.
func (r *FactoryRegistry) RegisterProcessing(d processing.Declaration) {
	if r.declarationsClosed {
		panic("processing declarations are closed")
	}
	r.processings.Register(d)
}

// RegisterDataset adds a declarative dataset to the registry.
func (r *FactoryRegistry) RegisterDataset(ds *schema.Dataset) {
	r.datasets = append(r.datasets, ds)
}

// Datasets returns all registered datasets.
func (r *FactoryRegistry) Datasets() []*schema.Dataset {
	return r.datasets
}

func (r *FactoryRegistry) RegisterDatasetExecutor(key string, executor readpolicy.DatasetExecutor) {
	if r.datasetExecutors == nil {
		r.datasetExecutors = make(map[string]readpolicy.DatasetExecutor)
	}
	if _, exists := r.datasetExecutors[key]; exists {
		panic("duplicate dataset executor: " + key)
	}
	r.datasetExecutors[key] = executor
}
func (r *FactoryRegistry) DatasetExecutors() map[string]readpolicy.DatasetExecutor {
	result := make(map[string]readpolicy.DatasetExecutor, len(r.datasetExecutors))
	for key, executor := range r.datasetExecutors {
		result[key] = executor
	}
	return result
}

// HTTPContracts collects each registered module's wire boundary. There is no
// separate catalog/document list in the generator.
func (r *FactoryRegistry) HTTPContracts() spec.Bundle {
	return r.HTTPContractsWithBase(nil)
}

// AddOnHTTPContracts registers an add-on on the already assembled lower
// layers and emits only the add-on's contracts. Its declarations can still
// resolve the real base documents they target.
func AddOnHTTPContracts(reg *FactoryRegistry, layer RegistrationLayer, register func(*FactoryRegistry)) spec.Bundle {
	baseRoutes := reg.HTTPContracts().Routes
	catalogs, docs, custom, extensions := len(reg.catalogs), len(reg.documents), len(reg.customDocuments), len(reg.extensions)
	RegisterInLayer(reg, layer, register)
	own := FactoryRegistry{
		catalogs: reg.catalogs[catalogs:], documents: reg.documents[docs:],
		customDocuments: reg.customDocuments[custom:], extensions: reg.extensions[extensions:],
	}
	return own.HTTPContractsWithBase(baseRoutes)
}

// HTTPContractsWithBase supplies lower-layer routes to contract generation.
func (r *FactoryRegistry) HTTPContractsWithBase(baseRoutes []spec.RouteContract) spec.Bundle {
	var result spec.Bundle
	add := func(provider spec.Provider) {
		bundle := provider.HTTPContracts()
		result.Contracts = append(result.Contracts, bundle.Contracts...)
		result.Routes = append(result.Routes, bundle.Routes...)
	}
	for _, registration := range r.Catalogs() {
		add(registration)
	}
	for _, registration := range r.Documents() {
		add(registration)
	}
	for _, registration := range r.CustomDocuments() {
		add(registration)
	}
	extensions := groupedExtensionContracts(r.extensions, slices.Concat(baseRoutes, result.Routes))
	result.Contracts = append(result.Contracts, extensions.Contracts...)
	result.Routes = append(result.Routes, extensions.Routes...)
	return result
}
