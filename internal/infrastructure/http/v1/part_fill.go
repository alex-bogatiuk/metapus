package v1

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"slices"

	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/contracts/spec"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// autoFill is a command of the form that fills a table part (1C «Заполнить»).
type autoFill[PT any] struct {
	part, label string
	fill        func(context.Context, PT) error
	option      *options.Option
}

// FillPart gives the form a command above the table part named part (its JSON
// name): the goods a warehouse holds go into a stock count, say. fill gets the
// document as the form holds it, not checked and not stored, with its header
// only, and puts the lines into the part. It runs in a transaction, so
// it may hold an option (HoldOption), and must write nothing. The form
// replaces its lines with them, asking first when it has any.
//
// The user needs the right to create or update the document. What else they
// may see is up to fill: it leaves out or refuses what they may not read.
//
// With an option the command belongs to it: while the option is off the form
// does not offer the command and the server refuses it.
func (r *AutoDocument[T, PT]) FillPart(part, label string, fill func(context.Context, PT) error, option ...*options.Option) *AutoDocument[T, PT] {
	if !slices.ContainsFunc(r.EntityDefinition().Parts, func(p entity.Part) bool { return p.Field == part }) {
		panic(fmt.Sprintf("document %s: fill of an unknown table part %q", r.EntityDefinition().Key, part))
	}
	if slices.ContainsFunc(r.fills, func(f autoFill[PT]) bool { return f.part == part }) {
		panic(fmt.Sprintf("document %s: duplicate fill of table part %q", r.EntityDefinition().Key, part))
	}
	if label == "" || fill == nil {
		panic(fmt.Sprintf("document %s: the fill of table part %q needs a label and a function", r.EntityDefinition().Key, part))
	}
	if len(option) > 1 || len(option) == 1 && option[0] == nil {
		panic(fmt.Sprintf("document %s: the fill of table part %q belongs to one option", r.EntityDefinition().Key, part))
	}
	command := autoFill[PT]{part: part, label: label, fill: fill}
	if len(option) == 1 {
		command.option = option[0]
	}
	r.fills = append(r.fills, command)
	return r
}

// partFillProvider is a document registration with part fills.
type partFillProvider interface {
	partFillLabels() map[string]string
	partFillOptions() map[string]string
}

func (r *AutoDocument[T, PT]) partFillLabels() map[string]string {
	labels := make(map[string]string, len(r.fills))
	for _, f := range r.fills {
		labels[f.part] = f.label
	}
	return labels
}

// partFillOptions are the option keys of the parts whose fill belongs to one.
func (r *AutoDocument[T, PT]) partFillOptions() map[string]string {
	keys := map[string]string{}
	for _, f := range r.fills {
		if f.option != nil {
			keys[f.part] = f.option.Key()
		}
	}
	return keys
}

// bindPartFillOptions hides the fill commands of disabled options: a binding
// with a part and no name is the part's command.
func (r *FactoryRegistry) bindPartFillOptions(bindings []options.Field, key string, factory ReadMetadataRegistration) []options.Field {
	provider, ok := factory.(partFillProvider)
	if !ok {
		return bindings
	}
	keys := provider.partFillOptions()
	for _, part := range slices.Sorted(maps.Keys(keys)) {
		r.checkFieldOption(r.documentOwners[key].Kind, key, part, keys[part])
		bindings = append(bindings, options.Field{Entity: key, Part: part, Option: keys[part]})
	}
	return bindings
}

func bindPartFills(def *metadata.EntityDef, factory ReadMetadataRegistration) {
	provider, ok := factory.(partFillProvider)
	if !ok {
		return
	}
	labels := provider.partFillLabels()
	for i := range def.TableParts {
		def.TableParts[i].FillLabel = labels[def.TableParts[i].Name]
	}
}

func partFillPath(part string) string { return "/fill/" + part }

func partFillRequestType(shape *autoShape) reflect.Type {
	return reflect.StructOf([]reflect.StructField{
		{Name: "Document", Type: draftHeaderType(shape), Tag: `json:"document"`},
	})
}

func (r *AutoDocument[T, PT]) fillContracts(bundle *spec.Bundle, shape *autoShape) {
	def := r.EntityDefinition()
	for _, f := range r.fills {
		part := shape.parts[slices.IndexFunc(def.Parts, func(p entity.Part) bool { return p.Field == f.part })]
		request := def.Name + part.contract + "FillRequest"
		bundle.Contracts = append(bundle.Contracts, spec.Contract{Name: request, Type: partFillRequestType(shape), Direction: spec.Input})
		bundle.AddRoute(def, "POST", partFillPath(f.part), request, def.Name+"Response")
	}
}

// PartFillRoute fills one table part.
type PartFillRoute struct {
	Path    string
	Handler gin.HandlerFunc
}

// DocumentPartFillHandler is a document handler that serves part fills.
type DocumentPartFillHandler interface {
	PartFillRoutes() []PartFillRoute
}

func (h autoDocumentHandler[PT, C, U]) PartFillRoutes() []PartFillRoute { return h.fills }

// fillRoutes answer the filled draft as the document's GET would, without
// storing it.
func (r *AutoDocument[T, PT]) fillRoutes(h *handlers.BaseDocumentHandler[PT, AutoCreate[T], AutoUpdate[T]], shape *autoShape, gate optionGate) []PartFillRoute {
	var routes []PartFillRoute
	for _, f := range r.fills {
		requestType := partFillRequestType(shape)
		routes = append(routes, PartFillRoute{Path: partFillPath(f.part), Handler: func(c *gin.Context) {
			ctx := c.Request.Context()
			body := reflect.New(requestType)
			if !h.BindJSON(c, body.Interface()) {
				return
			}
			if err := gate.check(ctx); err != nil {
				h.Error(c, err)
				return
			}
			if f.option != nil && options.Hidden(ctx, r.EntityDefinition().Key, f.part, "") {
				h.Error(c, apperror.NewBusinessRule(apperror.CodeOptionDisabled,
					fmt.Sprintf("Команда «%s» недоступна: опция «%s» выключена. Включите её в настройках.", f.label, f.option.Label())).WithDetail("option", f.option.Key()))
				return
			}
			draft := headerDraft[T, PT](body.Elem().FieldByName("Document"))
			err := postgres.MustGetTxManager(ctx).RunInTransaction(ctx, func(ctx context.Context) error { return f.fill(ctx, draft) })
			if err != nil {
				h.Error(c, err)
				return
			}
			answerDraft(c, h, shape, draft)
		}})
	}
	return routes
}

// answerDraft answers a document the server has filled and not stored as the
// document's GET would.
func answerDraft[T entity.DefinitionProvider, PT documentModel[T]](c *gin.Context, h *handlers.BaseDocumentHandler[PT, AutoCreate[T], AutoUpdate[T]], shape *autoShape, draft PT) {
	for _, part := range shape.parts {
		if part.added {
			part.lines(draft, true)
		}
	}
	if err := shape.computeAutoCalcs(draft); err != nil {
		h.Error(c, err)
		return
	}
	refs, err := h.ResolveRefs(c.Request.Context(), draft)
	if err != nil {
		h.Error(c, err)
		return
	}
	h.ApplyFLSRead(c, draft)
	c.JSON(http.StatusOK, h.ToDTO(draft, refs))
}
