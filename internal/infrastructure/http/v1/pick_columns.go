package v1

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/contracts/spec"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// maxPickItems bounds one request: the catalog in the form loads pages of 50.
const maxPickItems = 200

// PickQuery asks what a document would know of items not in it yet. Document
// is the draft as the form holds it, not checked and not stored: only its
// header is set, and any field may be empty. New tells a document that was
// never saved.
type PickQuery[PT any] struct {
	Document PT
	New      bool
	Items    []id.ID
}

// PickAnswer is the columns' values by item; an item without a row shows
// empty cells. Hidden names the columns (json names) the user may not see.
// Notes tell the user what to fill in to see the rest ("Выберите склад, ...").
type PickAnswer[R any] struct {
	Rows   map[id.ID]R
	Hidden []string
	Notes  []string
}

// PickColumns are columns the catalog in the form («Каталог») shows beside
// the items of a table part; declare them with NewPickColumns.
type PickColumns[PT any] interface {
	row() reflect.Type
	fill(ctx context.Context, q PickQuery[PT]) (rows map[string]any, hidden, notes []string, err error)
}

type pickColumns[PT, R any] struct {
	filler func(context.Context, PickQuery[PT]) (PickAnswer[R], error)
}

// NewPickColumns declares the columns by the exported fields of R: json name,
// meta label and type, as on a table part's line. fill reads and writes nothing.
func NewPickColumns[PT, R any](fill func(context.Context, PickQuery[PT]) (PickAnswer[R], error)) PickColumns[PT] {
	return pickColumns[PT, R]{filler: fill}
}

func (pickColumns[PT, R]) row() reflect.Type { return reflect.TypeFor[R]() }

func (p pickColumns[PT, R]) fill(ctx context.Context, q PickQuery[PT]) (map[string]any, []string, []string, error) {
	answer, err := p.filler(ctx, q)
	if err != nil {
		return nil, nil, nil, err
	}
	rows := make(map[string]any, len(answer.Rows))
	for item, row := range answer.Rows {
		rows[item.String()] = row
	}
	return rows, answer.Hidden, answer.Notes, nil
}

type autoPick[PT any] struct {
	part, item string
	columns    PickColumns[PT]
}

// PickColumns gives the catalog in the form of the table part named part (its
// JSON name) columns of its own, such as the free stock and the price. item is
// the entity key of the catalog the part picks from: the columns are asked
// only for items the user may read. The user needs the right to create or
// update the document.
func (r *AutoDocument[T, PT]) PickColumns(part, item string, columns PickColumns[PT]) *AutoDocument[T, PT] {
	if !slices.ContainsFunc(r.EntityDefinition().Parts, func(p entity.Part) bool { return p.Field == part }) {
		panic(fmt.Sprintf("document %s: pick columns of an unknown table part %q", r.EntityDefinition().Key, part))
	}
	if slices.ContainsFunc(r.picks, func(p autoPick[PT]) bool { return p.part == part }) {
		panic(fmt.Sprintf("document %s: duplicate pick columns of table part %q", r.EntityDefinition().Key, part))
	}
	r.picks = append(r.picks, autoPick[PT]{part: part, item: item, columns: columns})
	return r
}

// pickColumnsProvider is a document registration with pick columns.
type pickColumnsProvider interface {
	pickColumnDefs() map[string][]metadata.FieldDef
}

func (r *AutoDocument[T, PT]) pickColumnDefs() map[string][]metadata.FieldDef {
	defs := make(map[string][]metadata.FieldDef, len(r.picks))
	for _, pick := range r.picks {
		defs[pick.part] = metadata.InspectTablePart(pick.part, "", "", pick.columns.row()).Columns
	}
	return defs
}

func bindPickColumns(def *metadata.EntityDef, factory ReadMetadataRegistration) {
	provider, ok := factory.(pickColumnsProvider)
	if !ok {
		return
	}
	defs := provider.pickColumnDefs()
	for i := range def.TableParts {
		def.TableParts[i].PickColumns = defs[def.TableParts[i].Name]
	}
}

func pickPath(part string) string { return "/pick-columns/" + part }

// draftHeaderType is the header of a document as the form holds it: the
// fields a form may write, all optional.
func draftHeaderType(shape *autoShape) reflect.Type {
	var header []reflect.StructField
	for _, name := range shape.writable {
		if name == "Attributes" {
			continue
		}
		f, _ := shape.create.FieldByName(name)
		t := f.Type
		if t.Kind() != reflect.Pointer && t != reflect.TypeFor[entity.TypedRef]() {
			t = reflect.PointerTo(t)
		}
		jsonName, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		header = append(header, reflect.StructField{Name: name, Type: t, Tag: reflect.StructTag(`json:"` + jsonName + `,omitempty"`)})
	}
	return reflect.StructOf(header)
}

// pickRequestType is the body: the draft's header and the items.
func pickRequestType(shape *autoShape) reflect.Type {
	return reflect.StructOf([]reflect.StructField{
		{Name: "New", Type: reflect.TypeFor[bool](), Tag: `json:"new"`},
		{Name: "Document", Type: draftHeaderType(shape), Tag: `json:"document"`},
		{Name: "ItemIDs", Type: reflect.TypeFor[[]id.ID](), Tag: reflect.StructTag(fmt.Sprintf(`json:"itemIds" binding:"required,min=1,max=%d"`, maxPickItems))},
	})
}

func pickResponseType(row reflect.Type) reflect.Type {
	return reflect.StructOf([]reflect.StructField{
		{Name: "Rows", Type: reflect.MapOf(reflect.TypeFor[string](), row), Tag: `json:"rows"`},
		{Name: "Hidden", Type: reflect.TypeFor[[]string](), Tag: `json:"hidden"`},
		{Name: "Notes", Type: reflect.TypeFor[[]string](), Tag: `json:"notes"`},
	})
}

func (r *AutoDocument[T, PT]) pickContracts(bundle *spec.Bundle, shape *autoShape) {
	def := r.EntityDefinition()
	for _, pick := range r.picks {
		part := shape.parts[slices.IndexFunc(def.Parts, func(p entity.Part) bool { return p.Field == pick.part })]
		name := def.Name + part.contract + "Pick"
		bundle.Contracts = append(bundle.Contracts,
			spec.Contract{Name: name + "Row", Type: pick.columns.row(), Direction: spec.Output},
			spec.Contract{Name: name + "Request", Type: pickRequestType(shape), Direction: spec.Input},
			spec.Contract{Name: name + "Response", Type: pickResponseType(pick.columns.row()), Direction: spec.Output})
		bundle.AddRoute(def, "POST", pickPath(pick.part), name+"Request", name+"Response")
	}
}

// PickRoute answers the pick columns of one table part.
type PickRoute struct {
	Path    string
	Handler gin.HandlerFunc
}

// DocumentPickHandler is a document handler that serves pick columns.
type DocumentPickHandler interface {
	PickRoutes() []PickRoute
}

func (h autoDocumentHandler[PT, C, U]) PickRoutes() []PickRoute { return h.picks }

func (r *AutoDocument[T, PT]) pickRoutes(h *handlers.BaseDocumentHandler[PT, AutoCreate[T], AutoUpdate[T]], shape *autoShape, gate optionGate) []PickRoute {
	var routes []PickRoute
	for _, pick := range r.picks {
		requestType := pickRequestType(shape)
		routes = append(routes, PickRoute{Path: pickPath(pick.part), Handler: func(c *gin.Context) {
			ctx := c.Request.Context()
			body := reflect.New(requestType)
			if !h.BindJSON(c, body.Interface()) {
				return
			}
			if err := gate.check(ctx); err != nil {
				h.Error(c, err)
				return
			}
			items, err := readablePickItems(ctx, pick.item, body.Elem().FieldByName("ItemIDs").Interface().([]id.ID))
			if err != nil {
				h.Error(c, err)
				return
			}
			q := PickQuery[PT]{Document: headerDraft[T, PT](body.Elem().FieldByName("Document")), New: body.Elem().FieldByName("New").Bool(), Items: items}
			rows, hidden, notes, err := pick.columns.fill(ctx, q)
			if err != nil {
				h.Error(c, err)
				return
			}
			c.JSON(http.StatusOK, gin.H{"rows": rows, "hidden": append([]string{}, hidden...), "notes": append([]string{}, notes...)})
		}})
	}
	return routes
}

// headerDraft is a new document with the header of a request; without a date
// it is of now.
func headerDraft[T entity.DefinitionProvider, PT documentModel[T]](header reflect.Value) PT {
	draft := PT(newAutoModel[T](reflect.Value{}, entity.DocumentKind))
	target := reflect.ValueOf(draft).Elem()
	for f, value := range header.Fields() {
		field := target.FieldByName(f.Name)
		switch {
		case value.Type() == field.Type():
			field.Set(value)
		case !value.IsNil():
			field.Set(value.Elem())
		}
	}
	if date := target.FieldByName("Date"); date.IsZero() {
		date.Set(reflect.ValueOf(time.Now().UTC()))
	}
	return draft
}

// readablePickItems leaves the items the user may read, so an id alone tells
// nothing about an item the user's profile hides.
func readablePickItems(ctx context.Context, key string, items []id.ID) ([]id.ID, error) {
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return nil, apperror.NewInternal(fmt.Errorf("pick columns: no read access in the request"))
	}
	rows, err := reads.ReadIDsWithDeletionMarked(ctx, key, items)
	if err != nil {
		return nil, err
	}
	readable := make([]id.ID, len(rows))
	for i, row := range rows {
		readable[i] = row.ID
	}
	return readable, nil
}
