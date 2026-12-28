// Package registry declares a configuration's catalogs and documents. A
// model declared with Catalog or Document gets its storage, HTTP routes, wire
// contracts, metadata, permissions and, for a document, posting. An add-on
// declares its own fields for a catalog or a document of its base or of the
// platform with Extend.
package registry

import (
	"context"

	core "github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/auth"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
	"github.com/alex-bogatiuk/metapus/internal/platform"
)

type (
	// Registry collects the application's registrations
	// (configuration.Configuration.Register adds to it).
	Registry = v1.FactoryRegistry
	// Presentation names an entity in the user interface.
	Presentation = metadata.Presentation
	// SearchFields defines the columns in global search.
	SearchFields = platform.SearchFields
	// ListSearchField is a text field or reference path for catalog search.
	ListSearchField = domain.ListSearchField
	// MovementSourceProvider declares which fields of a document disclose
	// each column of its register movements (field policies).
	MovementSourceProvider = platform.MovementSourceProvider
	// BasisRule fills a new document from another (ввод на основании); add
	// it with Registry.RegisterBasis.
	BasisRule = v1.BasisRule
)

// Option is a configuration's functional option descriptor.
type Option = options.Option

// OptionSetting sets defaults or dependencies at construction.
type OptionSetting = options.Setting

// NewOption constructs a functional option descriptor.
func NewOption(key, label string, settings ...OptionSetting) *Option {
	return options.NewOption(key, label, settings...)
}

// OptionEnabledByDefault enables an option when the tenant has no stored value.
func OptionEnabledByDefault() OptionSetting { return options.EnabledByDefault() }

// OptionDependsOn requires the given options to be enabled first.
func OptionDependsOn(opts ...*Option) OptionSetting { return options.DependsOn(opts...) }

// OptionCanDisable lets check refuse to switch the option off, for example
// while the objects it adds still hold something. It runs in the transaction
// of the change; its error reaches the user as it is.
func OptionCanDisable(check func(context.Context) error) OptionSetting {
	return options.CanDisable(check)
}

// HoldOption returns the function that tells whether opt is enabled and keeps
// it so until the caller's transaction ends: a posting that is only right with
// the option on calls it, and a change of the option waits for the posting.
func HoldOption(reg *Registry, opt *Option) func(context.Context) (bool, error) {
	return v1.HoldOption(reg, opt)
}

// DeclareOption registers the option in the current base or add-on.
func DeclareOption(reg *Registry, opt *Option) { v1.DeclareOption(reg, opt) }

// Role is a role that comes with the configuration, or permissions it adds to
// an existing one.
type Role = auth.DeclaredRole

// The platform's roles a configuration may add permissions to.
const (
	RoleAccountant = auth.RoleAccountant
	RoleManager    = auth.RoleManager
	RoleUser       = auth.RoleUser
)

// DeclareRole declares the role; the migration run syncs it into each tenant.
func DeclareRole(reg *Registry, role Role) { v1.DeclareRole(reg, role) }

// CatalogModel is satisfied by *T for a catalog model T.
type CatalogModel[T any] interface {
	*T
	core.CatalogEntity
}

// DocumentModel is satisfied by *T for a document model T.
type DocumentModel[T any] interface {
	*T
	domain.DocumentEntity
}

type (
	// AutoCatalog is a catalog declared from its model.
	AutoCatalog[T core.DefinitionProvider, PT CatalogModel[T]] = v1.AutoCatalog[T, PT]
	// AutoDocument is a document declared from its model.
	AutoDocument[T core.DefinitionProvider, PT DocumentModel[T]] = v1.AutoDocument[T, PT]
	// PrintDataBuilder fills a print form of a document (AutoDocument.Print).
	PrintDataBuilder[PT any] = v1.PrintDataBuilder[PT]
	// PickColumns are the columns the catalog in the form shows beside the
	// items of a table part (AutoDocument.PickColumns).
	PickColumns[PT any] = v1.PickColumns[PT]
	// PickQuery is a document's draft and the items to answer for.
	PickQuery[PT any] = v1.PickQuery[PT]
	// PickAnswer is the columns' values by item.
	PickAnswer[R any] = v1.PickAnswer[R]
	// ScanMatch is an item a scanned code may mean (AutoCatalog.Scan).
	ScanMatch = v1.ScanMatch
	// ScanCell is a value a scan puts into another column of the line.
	ScanCell = v1.ScanCell
	// ListView is a ready view of a document's list (AutoDocument.ListViews):
	// a permanent key, a name and the conditions by the field's JSON name.
	ListView = metadata.ListViewDef
	// ListViewFilter is one condition: Operator "eq" or "neq" with a value,
	// "in" or "nin" with a list.
	ListViewFilter = metadata.ListViewFilter
)

// NewPickColumns declares pick columns by the exported fields of R (json name,
// meta label, type). fill gets the draft as the form holds it: not checked,
// any field may be empty. It reads, checks the user's rights to what it
// shows and writes nothing.
func NewPickColumns[PT, R any](fill func(context.Context, PickQuery[PT]) (PickAnswer[R], error)) PickColumns[PT] {
	return v1.NewPickColumns[PT, R](fill)
}

// Catalog declares a catalog from its model T, which embeds entity.Catalog
// and returns its Definition from EntityDefinition. Add it with
// Registry.RegisterCatalog.
func Catalog[T core.DefinitionProvider, PT CatalogModel[T]](presentation Presentation) *AutoCatalog[T, PT] {
	return v1.Catalog[T, PT](presentation)
}

// Document declares a document from its model T, which embeds
// entity.Document; each table part of its Definition is a []Line field.
// Add it with Registry.RegisterDocument.
func Document[T core.DefinitionProvider, PT DocumentModel[T]](presentation Presentation) *AutoDocument[T, PT] {
	return v1.Document[T, PT](presentation)
}

type DocumentOutput[T core.DefinitionProvider, PT DocumentModel[T]] = v1.DocumentOutput[T, PT]

// DocumentOutputs lets an add-on contribute forms and read a base document
// under the permission of a processing, preserving row and field policies.
// Creating a draft also requires the document's create permission.
func DocumentOutputs[T core.DefinitionProvider, PT DocumentModel[T]](reg *Registry, opt *Option) DocumentOutput[T, PT] {
	return v1.DocumentOutputs[T, PT](reg, opt)
}

// Basis declares that a document of type T is filled from a document of
// type S: fill copies what the new document takes from the source and may
// read registers, but writes nothing. The platform sets the new document's
// basis and date, serves the draft at
// GET /document/<target route>/based-on/<source key>/:id and offers it on the
// source's form. Both documents are declared with Document.
func Basis[S, T core.DefinitionProvider, PS DocumentModel[S], PT DocumentModel[T]](label string, fill func(ctx context.Context, source PS, target PT) error) BasisRule {
	return v1.Basis[S, T, PS, PT](label, fill)
}

// ExtensibleModel is satisfied by *T for a catalog or a document model T:
// the models an add-on extends with Extend.
type ExtensibleModel[T any] interface {
	*T
	core.Extensible
	GetID() id.ID
}

type (
	// Extension is an add-on's extension of a catalog or a document,
	// declared with Extend.
	Extension[T core.DefinitionProvider, E any, PT ExtensibleModel[T]] = v1.Extension[T, E, PT]
	// ExtensionRegistration is an extension to add with
	// Registry.RegisterExtension.
	ExtensionRegistration = v1.ExtensionRegistration
)

// Extend declares the fields E that the add-on addOn (its Name) adds to the
// catalog or the document of model T, of its base or of the platform,
// declared with Catalog or Document: the exported fields of E with a db
// column (the json name in snake case) and a json name, with meta labels,
// readOnly and binding rules as on a model. They are stored in the add-on's
// table <entity table>__<addOn>, one row per item or document, whose id is
// its id (PRIMARY KEY REFERENCES the entity's table ON DELETE CASCADE),
// created by the add-on's migration. The platform reads and writes them with
// the item or the document's header in its transaction and serves them
// beside the entity's fields: in its HTTP bodies, list, filters and search,
// in its form in the group named group, in a catalog's file import and under
// its field policies. A document's extension is saved with the header by
// every save, posting and repost. AddMovements can read these fields when
// recording to the add-on's own registers. Compute read-only fields in
// OnWrite and configure list search by a column with Search. Add the
// extension with Registry.RegisterExtension.
func Extend[T core.DefinitionProvider, E any, PT ExtensibleModel[T]](addOn, group string) *Extension[T, E, PT] {
	return v1.Extend[T, E, PT](addOn, group)
}

// PartExtension is the add-on's fields E of a document T's declared lines L.
type PartExtension[T core.DefinitionProvider, L, E any, PT ExtensibleModel[T]] = v1.PartExtension[T, L, E, PT]

// ExtendPart declares an add-on's fields E for the table part partKey of a
// document T declared with Document. Its exported scalar fields are stored
// in <part table>__<addOn> by line_id. Add it with Registry.RegisterExtension.
func ExtendPart[T core.DefinitionProvider, L, E any, PT ExtensibleModel[T]](addOn, partKey string) *PartExtension[T, L, E, PT] {
	return v1.ExtendPart[T, L, E, PT](addOn, partKey)
}

// AddedPart is an add-on's own table part with lines L on document T.
type AddedPart[T core.DefinitionProvider, L any, PT ExtensibleModel[T]] = v1.AddedPart[T, L, PT]

// AddPart declares a part stored in <document table>__<addOn>__<key>.
// Add it with Registry.RegisterExtension.
func AddPart[T core.DefinitionProvider, L any, PT ExtensibleModel[T]](addOn, key, label string) *AddedPart[T, L, PT] {
	return v1.AddPart[T, L, PT](addOn, key, label)
}

// AddedMovements is an add-on's source of register movements for a document.
type AddedMovements[T core.DefinitionProvider, PT DocumentModel[T]] = v1.AddedMovements[T, PT]

// AddMovements declares a pure source for the add-on's own registers.
// Register it with Registry.RegisterExtension. Read extension values with
// Read and ReadLine, which leave the document's extension slots intact.
func AddMovements[T core.DefinitionProvider, PT DocumentModel[T]](addOn string, fn func(context.Context, PT, *accumulation.Movements) error) *AddedMovements[T, PT] {
	return v1.AddMovements[T, PT](addOn, fn)
}

// Point names a base configuration's replacement point for interface I.
type Point[I any] = v1.Point[I]

// DeclaredPoint is a point bound to a registry. Use Get when configuring a
// service after assembly.
type DeclaredPoint[I any] = v1.DeclaredPoint[I]

// NewPoint creates a descriptor for an interface and a snake_case key.
func NewPoint[I any](key string) *Point[I] {
	return v1.NewPoint[I](key)
}

// DeclarePoint binds a point to its default implementation in the base's Register.
func DeclarePoint[I any](reg *Registry, point *Point[I], base I) *DeclaredPoint[I] {
	return v1.DeclarePoint(reg, point, base)
}

// ReplacePoint registers a wrapper around the base implementation in the
// add-on's Register. Assembly calls wrap once.
func ReplacePoint[I any](reg *Registry, point *Point[I], wrap func(next I) I) {
	v1.ReplacePoint(reg, point, wrap)
}

// CatalogCreator authorizes a synchronous processing to use a base catalog's create pipeline.
func CatalogCreator[T core.DefinitionProvider, PT CatalogModel[T]](reg *Registry, key string) func(context.Context, PT) error {
	return v1.CatalogCreator[T, PT](reg, key)
}
