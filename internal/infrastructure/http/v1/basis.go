package v1

import (
	"context"
	"fmt"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// BasisRule fills a new document from another one (ввод на основании): a
// goods issue from a customer order, say. The configuration declares it with
// Basis and adds it with FactoryRegistry.RegisterBasis; the platform then
// serves the draft at GET /document/<target>/based-on/<source key>/:id and
// offers it on the source's form («Создать на основании»).
type BasisRule interface {
	// SourceKey and TargetKey are the documents' entity keys.
	SourceKey() string
	TargetKey() string
	// Label names the action for people ("Расходная накладная").
	Label() string
	source() entity.Definition
	target() entity.Definition
	keep(draft reflect.Value, source id.ID)
	fill(ctx context.Context, source, target any) error
}

type basisRule[S, T entity.DefinitionProvider, PS documentModel[S], PT documentModel[T]] struct {
	label  string
	link   string // the target's field that keeps the source
	filler func(context.Context, PS, PT) error
}

// Basis declares that a document T is filled from a document S. fill copies
// what the new document takes from the source; it runs in a read-only
// transaction so it may hold an option (HoldOption) and read registers (what
// an order still awaits, say), and writes nothing. The platform has already
// set the target's link to the source and its date, and the source is
// read as its GET reads it: with the user's record and field policies.
//
// The link is the target's Basis (entity.TypedRef) that lists the source in
// refs. A target without a Basis that is entered only on S may keep it in an
// ordinary reference instead, its only writable *id.ID with ref:<source key>;
// unlike Basis, such a field can belong to a functional option.
func Basis[S, T entity.DefinitionProvider, PS documentModel[S], PT documentModel[T]](label string, fill func(ctx context.Context, source PS, target PT) error) BasisRule {
	rule := basisRule[S, T, PS, PT]{label: label, filler: fill}
	rule.link = basisLink(reflect.TypeFor[T](), rule.SourceKey())
	if rule.link == "" {
		panic(fmt.Sprintf("basis %s → %s: declare a writable Basis entity.TypedRef with db and json name basis and the source key in refs, or, without a Basis, one writable *id.ID with ref:%[1]s", rule.SourceKey(), rule.TargetKey()))
	}
	return rule
}

// basisLink names the field of the target that keeps the source, "" when the
// target declares none.
func basisLink(target reflect.Type, source string) string {
	if f, ok := target.FieldByName("Basis"); ok {
		if f.Type == reflect.TypeFor[entity.TypedRef]() && f.Tag.Get("db") == "basis" && strings.Split(f.Tag.Get("json"), ",")[0] == "basis" &&
			slices.Contains(strings.Split(autoMetaValue(f, "refs"), "|"), source) && !autoReadOnly(f) {
			return f.Name
		}
		return ""
	}
	var link string
	for f := range target.Fields() {
		if f.Type != reflect.TypeFor[*id.ID]() || autoRefKey(f) != source || autoReadOnly(f) {
			continue
		}
		if link != "" {
			return "" // which of the two is not for the platform to guess
		}
		link = f.Name
	}
	return link
}

// keep links the draft to the document it is filled from.
func (b basisRule[S, T, PS, PT]) keep(draft reflect.Value, source id.ID) {
	link := draft.FieldByName(b.link)
	if link.Type() == reflect.TypeFor[*id.ID]() {
		link.Set(reflect.ValueOf(&source))
		return
	}
	link.Set(reflect.ValueOf(entity.NewTypedRef(b.source().EntityName(), source)))
}

func (b basisRule[S, T, PS, PT]) SourceKey() string { return b.source().Key }
func (b basisRule[S, T, PS, PT]) TargetKey() string { return b.target().Key }
func (b basisRule[S, T, PS, PT]) Label() string     { return b.label }

func (b basisRule[S, T, PS, PT]) source() entity.Definition {
	var s S
	return s.EntityDefinition()
}

func (b basisRule[S, T, PS, PT]) target() entity.Definition {
	var t T
	return t.EntityDefinition()
}

func (b basisRule[S, T, PS, PT]) fill(ctx context.Context, source, target any) error {
	s, ok := source.(PS)
	if !ok {
		return fmt.Errorf("basis %s: source has type %T", b.SourceKey(), source)
	}
	t, ok := target.(PT)
	if !ok {
		return fmt.Errorf("basis %s: target has type %T", b.TargetKey(), target)
	}
	return b.filler(ctx, s, t)
}

// RegisterBasis adds a rule that fills a new document from another one. Both
// documents are declared registrations (registry.Document); a source and
// target pair is declared once.
func (r *FactoryRegistry) RegisterBasis(rule BasisRule) {
	for _, existing := range r.basis {
		if existing.SourceKey() == rule.SourceKey() && existing.TargetKey() == rule.TargetKey() {
			panic(fmt.Sprintf("duplicate basis rule %s → %s", rule.SourceKey(), rule.TargetKey()))
		}
	}
	if rule.SourceKey() == rule.TargetKey() {
		panic("a basis rule fills a document of another type; copy fills the same: " + rule.SourceKey())
	}
	r.basis = append(r.basis, rule)
}

func (r *FactoryRegistry) basisRulesTo(target string) []BasisRule {
	var rules []BasisRule
	for _, rule := range r.basis {
		if rule.TargetKey() == target {
			rules = append(rules, rule)
		}
	}
	return rules
}

// basisSource is a document registration that reads its documents for a
// basis rule; AutoDocument is one once built.
type basisSource interface {
	readForBasis(ctx context.Context, docID id.ID) (any, error)
}

// readBasis reads the source document of a rule.
func (r *FactoryRegistry) readBasis(ctx context.Context, key string, docID id.ID) (any, error) {
	for _, doc := range r.documents {
		if doc.EntityDefinition().Key != key {
			continue
		}
		source, ok := doc.(basisSource)
		if !ok {
			break
		}
		return source.readForBasis(ctx, docID)
	}
	return nil, apperror.NewInternal(fmt.Errorf("document %s cannot be a basis: it is not a declared registration", key))
}

// checkBasisRules makes sure every rule joins two declared documents; a
// mistake is found when the router is built.
func (r *FactoryRegistry) checkBasisRules() {
	declared := map[string]bool{}
	for _, doc := range r.documents {
		if _, ok := doc.(basisSource); ok {
			declared[doc.EntityDefinition().Key] = true
		}
	}
	for _, rule := range r.basis {
		if !declared[rule.SourceKey()] || !declared[rule.TargetKey()] {
			panic(fmt.Sprintf("basis rule %s → %s joins a document that is not a declared registration", rule.SourceKey(), rule.TargetKey()))
		}
	}
}

// basedOnMetadata is what the source's form offers: one entry per rule.
func (r *FactoryRegistry) basedOnMetadata(source string) []metadata.CreateBasedOnDef {
	var result []metadata.CreateBasedOnDef
	for _, rule := range r.basis {
		if rule.SourceKey() != source {
			continue
		}
		target := rule.target()
		var option string
		for _, doc := range r.documents {
			if doc.EntityDefinition().Key == target.Key {
				option = entityOptionKey(doc)
				break
			}
		}
		result = append(result, metadata.CreateBasedOnDef{
			Target: target.Key, Label: rule.Label(), RoutePrefix: target.Route, Permission: target.Permission() + ":create", Option: option,
		})
	}
	return result
}

// BasisRoute is the draft route of one basis rule on its target document.
type BasisRoute struct {
	SourceKey        string
	SourcePermission string
	Handler          gin.HandlerFunc
}

// DocumentBasisHandler is a document handler that serves drafts filled from
// other documents.
type DocumentBasisHandler interface {
	BasisRoutes() []BasisRoute
}

// autoDocumentHandler adds to a declared document's handler its basis
// routes, its pick columns, its part fills, its related documents, its history, the status
// history of its status model and the state of the sequence it restores; the embedded
// handler keeps its optional interfaces.
type autoDocumentHandler[PT, C, U any] struct {
	*handlers.BaseDocumentHandler[PT, C, U]
	objectHistory
	objectFiles
	routes        []BasisRoute
	picks         []PickRoute
	fills         []PartFillRoute
	related       *handlers.RelatedDocumentsHandler
	statusHistory gin.HandlerFunc
	sequence      gin.HandlerFunc
	print         printRoutes
}

func (h autoDocumentHandler[PT, C, U]) BasisRoutes() []BasisRoute { return h.routes }

func (h autoDocumentHandler[PT, C, U]) GetRelatedDocuments(c *gin.Context) {
	h.related.GetRelatedDocuments(c)
}

func (h autoDocumentHandler[PT, C, U]) StatusHistory() gin.HandlerFunc { return h.statusHistory }

func (h autoDocumentHandler[PT, C, U]) SequenceState() gin.HandlerFunc { return h.sequence }

// basisReader is how a built AutoDocument reads its documents for a rule.
type basisReader struct {
	read func(ctx context.Context, docID id.ID) (any, error)
}

func (r *AutoDocument[T, PT]) readForBasis(ctx context.Context, docID id.ID) (any, error) {
	reader := r.reader.Load()
	if reader == nil {
		return nil, apperror.NewInternal(fmt.Errorf("document %s is not built", r.EntityDefinition().Key))
	}
	return reader.read(ctx, docID)
}

// storeBasisReader keeps the built service's read for rules whose source is
// this document: the document as GET reads it, record policies applied by
// the service and the read field policy masked.
func (r *AutoDocument[T, PT]) storeBasisReader(get func(context.Context, id.ID) (PT, error), specs []*extensionSpec) {
	key := r.EntityDefinition().Key
	r.reader.Store(&basisReader{read: func(ctx context.Context, docID id.ID) (any, error) {
		doc, err := get(ctx, docID)
		if err != nil {
			return nil, err
		}
		if policy := security.GetFieldPolicy(ctx, key, "read"); policy != nil {
			security.MaskForRead(doc, policy)
		}
		maskExtensions(ctx, key, specs, []PT{doc})
		return doc, nil
	}})
}

// chooseReferences puts into the draft what the user chose before it is filled:
// ?warehouseId=… names a reference of the header by its JSON key. The rule fills
// the rest around it. The link to the source is not for the query to change.
func chooseReferences(draft reflect.Value, writable []string, query url.Values) error {
	for name, values := range query {
		field, ok := draftReference(draft, writable, name)
		if !ok {
			return apperror.NewValidation("В документе нет реквизита, который можно выбрать заранее").WithDetail("field", name)
		}
		chosen, err := id.Parse(values[0])
		if err != nil || id.IsNil(chosen) || len(values) > 1 {
			return apperror.NewValidation("Выберите одно значение").WithDetail("field", name)
		}
		if field.Kind() == reflect.Pointer {
			field.Set(reflect.ValueOf(&chosen))
		} else {
			field.Set(reflect.ValueOf(chosen))
		}
	}
	return nil
}

// draftReference finds an empty writable reference of the header.
func draftReference(draft reflect.Value, writable []string, name string) (reflect.Value, bool) {
	for _, field := range writable {
		f, ok := draft.Type().FieldByName(field)
		if !ok || strings.Split(f.Tag.Get("json"), ",")[0] != name || autoRefKey(f) == "" ||
			f.Type != reflect.TypeFor[id.ID]() && f.Type != reflect.TypeFor[*id.ID]() {
			continue
		}
		value := draft.FieldByIndex(f.Index)
		return value, value.IsZero()
	}
	return reflect.Value{}, false
}

// basisRoutes are the draft routes of the rules whose target is this
// document. Each reads the source, fills a new draft and answers it as the
// document's GET would, without storing it.
func (r *AutoDocument[T, PT]) basisRoutes(h *handlers.BaseDocumentHandler[PT, AutoCreate[T], AutoUpdate[T]], shape *autoShape, gate optionGate) []BasisRoute {
	if r.registry == nil {
		return nil
	}
	var routes []BasisRoute
	for _, rule := range r.registry.basisRulesTo(r.EntityDefinition().Key) {
		source := rule.source()
		routes = append(routes, BasisRoute{
			SourceKey:        source.Key,
			SourcePermission: source.Permission(),
			Handler: func(c *gin.Context) {
				ctx := c.Request.Context()
				sourceID, err := id.Parse(c.Param("id"))
				if err != nil {
					h.Error(c, apperror.NewValidation("invalid id format"))
					return
				}
				if err := gate.check(ctx); err != nil {
					h.Error(c, err)
					return
				}
				doc, err := r.registry.readBasis(ctx, source.Key, sourceID)
				if err != nil {
					h.Error(c, err)
					return
				}
				draft := PT(newAutoModel[T](reflect.Value{}, entity.DocumentKind))
				v := reflect.ValueOf(draft).Elem()
				rule.keep(v, sourceID)
				v.FieldByName("Date").Set(reflect.ValueOf(time.Now().UTC()))
				if err := chooseReferences(v, shape.writable, c.Request.URL.Query()); err != nil {
					h.Error(c, err)
					return
				}
				if err := postgres.ReadSnapshot(ctx, func(txCtx context.Context) error {
					return rule.fill(txCtx, doc, draft)
				}); err != nil {
					h.Error(c, err)
					return
				}
				answerDraft(c, h, shape, draft)
			},
		})
	}
	return routes
}
