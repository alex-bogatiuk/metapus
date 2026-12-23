package v1

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/gin-gonic/gin/binding"

	"github.com/alex-bogatiuk/metapus/internal/application/operation"
	"github.com/alex-bogatiuk/metapus/internal/application/processing"
	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/httpvalue"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/numerator"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
	"github.com/alex-bogatiuk/metapus/pkg/logger"
)

// Bulk change of catalog items (групповое изменение): the user picks items in
// a list and new values of fields the registration opened with MassEdit. The
// preview shows the old and the new values and fixes the IDs and the versions;
// the run changes exactly these items, one per transaction, each through the
// catalog's own service, and skips an item whose version has moved on.

const (
	_massEditKey = "change_catalog"
	// _massEditLimit keeps the outcome of every item in the operation's journal.
	_massEditLimit = operation.MaxErrors
	_massEditPage  = 200
)

// massEditClosed are the standard fields that identify an item or are its
// structure: they are never changed for many items at once.
var massEditClosed = []string{"code", "name", "ownerId", "isFolder", "attributes", "version"}

type massEditParams struct {
	Catalog string          `json:"catalog" meta:"label:Справочник" binding:"required"`
	Items   []massEditItem  `json:"items" meta:"label:Объекты" binding:"required,min=1"`
	Fields  []massEditValue `json:"fields" meta:"label:Новые значения" binding:"required,min=1"`
}

// massEditItem is one item of the selection. The preview answers its version;
// Name is what the preview showed, kept for the outcome.
type massEditItem struct {
	ID      id.ID  `json:"id" meta:"label:Объект" binding:"required"`
	Version int    `json:"version" meta:"label:Версия" binding:"min=0"`
	Name    string `json:"name" meta:"label:Наименование" binding:"max=500"`
}

type massEditValue struct {
	Field string    `json:"field" meta:"label:Реквизит" binding:"required"`
	Value wireValue `json:"value" meta:"label:Новое значение"`
}

// wireValue is a field's value as the catalog's update request carries it.
type wireValue struct{ raw json.RawMessage }

func (v *wireValue) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	raw, err := dec.ReadValue()
	if err != nil {
		return err
	}
	v.raw = bytes.Clone(raw)
	return nil
}

func (v wireValue) MarshalJSONTo(enc *jsontext.Encoder) error {
	if len(v.raw) == 0 {
		return enc.WriteToken(jsontext.Null)
	}
	return enc.WriteValue(jsontext.Value(v.raw))
}

// The states of an item in the preview.
const (
	massEditChange    = "change"
	massEditUnchanged = "unchanged"
	massEditProblem   = "problem"
)

type massEditPreview struct {
	Fields []massEditField `json:"fields"`
	Rows   []massEditRow   `json:"rows"`
}

type massEditField struct {
	Field string `json:"field"`
	Label string `json:"label"`
	massEditCell
}

// massEditCell is a value and, for a reference, its presentation.
type massEditCell struct {
	Value   json.RawMessage `json:"value"`
	Display string          `json:"display,omitempty"`
}

type massEditRow struct {
	ID      id.ID  `json:"id"`
	Version int    `json:"version"`
	Code    string `json:"code"`
	Name    string `json:"name"`
	// Old are the current values of the changed fields, in their order.
	Old     []massEditCell `json:"old"`
	State   string         `json:"state"`
	Problem string         `json:"problem,omitempty"`
}

// massEditable is a catalog registration that may open fields for bulk change.
type massEditable interface{ massEditFields() []string }

// massEditor changes the items of one catalog.
type massEditor interface {
	accept(ctx context.Context, values []massEditValue) ([]importField, error)
	preview(ctx context.Context, params massEditParams) (massEditPreview, error)
	change(ctx context.Context, item massEditItem, values []massEditValue) (bool, error)
}

// massEditHandler is the built catalog that has an editor.
type massEditHandler interface{ massEditor() massEditor }

// MassEdit opens the fields, by their json names, for the bulk change of
// selected items from the catalog's list. Open only a field that has the same
// meaning for many items: a group, a tax rate, a payment term. The code, the
// name, the owner and the group mark cannot be opened.
func (r *AutoCatalog[T, PT]) MassEdit(fields ...string) *AutoCatalog[T, PT] {
	shape := autoShapeFor[T]()
	for _, name := range fields {
		if slices.Contains(massEditClosed, name) || slices.Contains(r.massEdit, name) || !shape.massEditable(name) {
			panic(fmt.Sprintf("catalog %q: field %q cannot be opened for bulk change", r.EntityDefinition().Key, name))
		}
		r.massEdit = append(r.massEdit, name)
	}
	return r
}

// MassEdit opens the extension's fields of a catalog for bulk change, as
// AutoCatalog.MassEdit does for the catalog's own.
func (x *Extension[T, E, PT]) MassEdit(fields ...string) *Extension[T, E, PT] {
	for _, name := range fields {
		i := slices.IndexFunc(x.spec.fields, func(f extensionField) bool { return f.json == name })
		if x.spec.target.Kind != entity.CatalogKind || i < 0 || x.spec.fields[i].readOnly || x.spec.fields[i].typed() || slices.Contains(x.spec.massEdit, name) {
			panic(fmt.Sprintf("extension %v: field %q cannot be opened for bulk change", x.spec.model, name))
		}
		x.spec.massEdit = append(x.spec.massEdit, name)
	}
	return x
}

func (s *autoShape) massEditable(name string) bool {
	for f := range s.update.Fields() {
		jsonName, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if jsonName != name {
			continue
		}
		original, _ := s.model.FieldByName(f.Name)
		return original.Type != reflect.TypeFor[entity.TypedRef]() && autoMetaValue(original, "writeOnly") == ""
	}
	return false
}

func (r *AutoCatalog[T, PT]) massEditFields() []string {
	names := slices.Clone(r.massEdit)
	for _, s := range r.extensionSpecs() {
		names = append(names, s.massEdit...)
	}
	return names
}

// markMassEdit tells forms and lists which fields are open for bulk change.
func markMassEdit(def *metadata.EntityDef, factory any) {
	editable, ok := factory.(massEditable)
	if !ok {
		return
	}
	names := editable.massEditFields()
	for i := range def.Fields {
		def.Fields[i].MassEdit = slices.Contains(names, def.Fields[i].Name)
	}
}

// registerMassEdit adds the bulk change to a stack with a catalog that opens
// fields for it.
func (r *FactoryRegistry) registerMassEdit() {
	if !slices.ContainsFunc(r.catalogs, func(catalog CatalogRegistration) bool {
		editable, ok := catalog.(massEditable)
		return ok && len(editable.massEditFields()) > 0
	}) {
		return
	}
	r.processings.Register(processing.Definition[massEditParams]{
		Key: _massEditKey, Label: "Групповое изменение справочников", Subsystem: "Справочники",
		Description: "Записать новые значения реквизитов в выбранные элементы справочника.",
		Validate:    r.checkMassEdit,
		Commands: []processing.Command[massEditParams]{{
			Key: "run", Label: "Изменить", Mode: operation.Batched,
			Preview: r.previewMassEdit, Background: r.runMassEdit,
			// Changes of one catalog go one after another, so that a later one
			// does not conflict with an earlier one halfway.
			QueueKey: func(_ context.Context, p massEditParams) string { return p.Catalog },
		}},
	})
}

func (r *FactoryRegistry) checkMassEdit(ctx context.Context, p massEditParams) error {
	if len(p.Items) > _massEditLimit {
		return apperror.NewValidation(fmt.Sprintf("Выберите не больше %d объектов", _massEditLimit)).WithDetail("field", "items")
	}
	seen := make(map[id.ID]bool, len(p.Items))
	for _, item := range p.Items {
		if seen[item.ID] {
			return apperror.NewValidation("Объект выбран дважды").WithDetail("field", "items")
		}
		seen[item.ID] = true
	}
	editor, err := r.massEditorFor(ctx, p.Catalog)
	if err != nil {
		return err
	}
	_, err = editor.accept(ctx, p.Fields)
	return err
}

func (r *FactoryRegistry) previewMassEdit(ctx context.Context, p massEditParams) (processing.Result, error) {
	editor, err := r.massEditorFor(ctx, p.Catalog)
	if err != nil {
		return processing.Result{}, err
	}
	preview, err := editor.preview(ctx, p)
	if err != nil {
		return processing.Result{}, err
	}
	changed := 0
	for _, row := range preview.Rows {
		if row.State == massEditChange {
			changed++
		}
	}
	return processing.Output(fmt.Sprintf("Будет изменено объектов: %d из %d", changed, len(preview.Rows)), preview)
}

func (r *FactoryRegistry) runMassEdit(ctx context.Context, run operation.Run[massEditParams]) (processing.Result, error) {
	p := run.Options
	if slices.ContainsFunc(p.Items, func(item massEditItem) bool { return item.Version < 1 }) {
		return processing.Result{}, apperror.NewValidation("Сначала проверьте изменения: версии объектов не зафиксированы")
	}
	editor, err := r.massEditorFor(ctx, p.Catalog)
	if err != nil {
		return processing.Result{}, err
	}
	for i := run.Checkpoint; i < int64(len(p.Items)); i++ {
		if err := run.CommitBatch(ctx, i+1, func(ctx context.Context) error {
			changed := false
			err := postgres.MustGetTxManager(ctx).RunInSavepoint(ctx, func(ctx context.Context) error {
				var err error
				changed, err = editor.change(ctx, p.Items[i], p.Fields)
				return err
			})
			if ctx.Err() != nil {
				return ctx.Err()
			}
			// The attempt repeats from this item: its transaction is not good any more.
			if postgres.IsTransient(err) || postgres.IsConcurrencyAbort(err) {
				return err
			}
			run.Advance(func(progress *operation.Progress) {
				progress.Rows++
				if changed {
					progress.Applied++
				}
			})
			if err != nil || !changed {
				run.Report(massEditFailure(ctx, int(i)+1, p.Items[i], err))
			}
			return nil
		}); err != nil {
			return processing.Result{}, err
		}
	}
	var applied int64
	run.Advance(func(progress *operation.Progress) { applied = progress.Applied })
	return processing.Result{Message: fmt.Sprintf("Изменено объектов: %d из %d", applied, len(p.Items))}, nil
}

// massEditFailure tells why the item in position line of the selection has
// not been changed. A nil err is an item that already has the values.
func massEditFailure(ctx context.Context, line int, item massEditItem, err error) operation.RowError {
	if err == nil {
		return operation.RowError{Line: line, Code: "UNCHANGED", Message: "Значения уже такие, изменять нечего"}
	}
	row := operation.RowError{Line: line, Code: apperror.CodeInternal, Message: massEditMessage(err)}
	if public, ok := apperror.PublicRowError(err); ok {
		row.Code = public.Code
	} else if message, ok := publicRowMessage(err); ok {
		row.Code, row.Message = apperror.CodeValidation, message
	} else {
		logger.Error(ctx, "bulk change of a catalog item failed", "item_id", item.ID, "error", err)
	}
	return row
}

func massEditMessage(err error) string {
	switch {
	case apperror.IsNotFound(err):
		return "Объект не найден или недоступен"
	case isConcurrentModification(err):
		return "Объект изменён после предпросмотра"
	}
	if message, ok := publicRowMessage(err); ok {
		return message
	}
	return "Объект не записан"
}

func isConcurrentModification(err error) bool {
	app, ok := apperror.AsAppError(err)
	return ok && app.Code == apperror.CodeConcurrentModification
}

// massEditorFor builds the catalog as its routes do, for the user of ctx:
// with the hooks, the event log and the policies of its service.
func (r *FactoryRegistry) massEditorFor(ctx context.Context, key string) (massEditor, error) {
	factory := r.catalogByKey(key)
	if editable, ok := factory.(massEditable); !ok || len(editable.massEditFields()) == 0 {
		return nil, apperror.NewValidation("Для справочника нет группового изменения").WithDetail("field", "catalog")
	}
	user := appctx.GetUser(ctx)
	permission := factory.EntityDefinition().Permission()
	for _, action := range []string{":read", ":update"} {
		if user == nil || !user.IsAdmin && !slices.Contains(user.Permissions, permission+action) {
			return nil, apperror.NewForbidden("Нет прав на изменение справочника").WithDetail("required_permission", permission+action)
		}
	}
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return nil, apperror.NewForbidden("authorized reader is unavailable")
	}
	deps := CatalogDeps{
		BaseHandler: handlers.NewBaseHandler(), Numerator: numerator.New(), PolicyEngine: reads.PolicyEngine(),
		EventWriter: postgres.NewEventLogRepo(), ownership: newCatalogOwnership(r),
	}
	handler := factory.Build(deps)
	if _, owned := deps.ownership.catalogs[key]; owned {
		for other := range deps.ownership.catalogs {
			if other != key {
				deps.ownership.bind(other, r.catalogByKey(other).Build(deps))
			}
		}
		deps.ownership.bind(key, handler)
	}
	return handler.(massEditHandler).massEditor(), nil
}

// catalogMassEditor is the massEditor of a declared catalog.
type catalogMassEditor[T entity.DefinitionProvider, PT catalogModel[T]] struct {
	*importer[T, PT]
	open    []string
	resolve func(context.Context, ...PT) (any, error)
	project func(PT, any) any
}

// accept checks that the user may change these fields of the catalog and that
// their new values are readable, before any item is touched.
func (e catalogMassEditor[T, PT]) accept(ctx context.Context, values []massEditValue) ([]importField, error) {
	fields := make([]importField, 0, len(values))
	probe := reflect.New(e.shape.update).Elem()
	read, write := security.GetFieldPolicy(ctx, e.def.Key, "read"), security.GetFieldPolicy(ctx, e.def.Key, "write")
	for _, value := range values {
		f, ok := e.fieldByName(value.Field)
		if !ok || !slices.Contains(e.open, f.name) || options.Hidden(ctx, e.def.Key, "", f.name) {
			return nil, apperror.NewValidation(fmt.Sprintf("Реквизит «%s» нельзя изменить у нескольких объектов", value.Field)).WithDetail("field", value.Field)
		}
		if read != nil && !read.IsFieldAllowed(f.column) || write != nil && !write.IsFieldAllowed(f.column) {
			return nil, apperror.NewForbidden(fmt.Sprintf("Нет прав на изменение реквизита «%s»", f.label)).WithDetail("field", f.name)
		}
		if slices.ContainsFunc(fields, func(other importField) bool { return other.name == f.name }) {
			return nil, apperror.NewValidation(fmt.Sprintf("Реквизит «%s» указан дважды", f.label)).WithDetail("field", f.name)
		}
		if err := e.set(probe, f, value.Value); err != nil {
			return nil, err
		}
		fields = append(fields, f)
	}
	return fields, nil
}

// set reads the value as the field's in an update request.
func (e catalogMassEditor[T, PT]) set(request reflect.Value, f importField, value wireValue) error {
	dest := request.FieldByName(f.field.Name)
	missing := apperror.NewValidation(fmt.Sprintf("Укажите новое значение реквизита «%s»", f.label)).WithDetail("field", f.name)
	if len(value.raw) == 0 {
		return missing
	}
	if string(value.raw) == "null" {
		// Only a reference and a nullable field of the catalog itself tell a
		// cleared value from an omitted one.
		_, own := e.shape.model.FieldByName(f.field.Name)
		if dest.Type() != reflect.TypeFor[httpvalue.OptionalID]() && (!own || dest.Kind() != reflect.Pointer) {
			return missing
		}
	}
	if err := json.UnmarshalStrict(value.raw, dest.Addr().Interface()); err != nil {
		return apperror.NewValidation(fmt.Sprintf("Неверное значение реквизита «%s»", f.label)).WithDetail("field", f.name).WithCause(err)
	}
	if f.required && dest.IsZero() {
		return missing
	}
	return nil
}

// apply puts the values into the model as an update request with them would.
func (e catalogMassEditor[T, PT]) apply(model PT, fields []importField, values []massEditValue) error {
	request := e.updateRequest(model)
	for i, f := range fields {
		if err := e.set(request, f, values[i].Value); err != nil {
			return err
		}
	}
	if err := binding.Validator.ValidateStruct(request.Addr().Interface()); err != nil {
		return err
	}
	e.shape.applyAutoRequest(request, model)
	return nil
}

// cells are the fields' values on the model as its response carries them,
// with the presentations of the references refs resolved.
func (e catalogMassEditor[T, PT]) cells(model PT, refs any, fields []importField) ([]massEditCell, error) {
	var response any
	if e.project != nil {
		response = e.project(model, refs)
	} else {
		response = e.shape.response(model, nil, nil)
	}
	raw, err := json.Marshal(response)
	if err != nil {
		return nil, fmt.Errorf("project %s: %w", e.def.Key, err)
	}
	var wire map[string]json.RawMessage
	if err := json.Unmarshal(raw, &wire); err != nil {
		return nil, fmt.Errorf("project %s: %w", e.def.Key, err)
	}
	cells := make([]massEditCell, len(fields))
	for i, f := range fields {
		cells[i].Value = json.RawMessage("null")
		if value, ok := wire[f.name]; ok {
			cells[i].Value = value
		}
		for _, ref := range e.shape.refs {
			display, ok := wire[ref.displayJSON]
			if ref.jsonName != f.name || !ok {
				continue
			}
			var shown postgres.RefDisplay
			if err := json.Unmarshal(display, &shown); err != nil {
				return nil, fmt.Errorf("project %s: %w", e.def.Key, err)
			}
			cells[i].Display = shown.Name
		}
	}
	return cells, nil
}

func sameCells(a, b []massEditCell) bool {
	return slices.EqualFunc(a, b, func(a, b massEditCell) bool { return bytes.Equal(a.Value, b.Value) })
}

func (e catalogMassEditor[T, PT]) load(ctx context.Context, items []massEditItem) (map[id.ID]PT, error) {
	found := make(map[id.ID]PT, len(items))
	for page := range slices.Chunk(items, _massEditPage) {
		ids := make([]id.ID, len(page))
		for i, item := range page {
			ids[i] = item.ID
		}
		result, err := e.service.List(ctx, domain.ListFilter{IDs: ids, IncludeDeleted: true, OrderBy: "id", Limit: len(ids), SkipCount: true})
		if err != nil {
			return nil, err
		}
		for _, model := range result.Items {
			found[model.GetID()] = model
		}
	}
	return found, nil
}

func (e catalogMassEditor[T, PT]) preview(ctx context.Context, p massEditParams) (massEditPreview, error) {
	fields, err := e.accept(ctx, p.Fields)
	if err != nil {
		return massEditPreview{}, err
	}
	found, err := e.load(ctx, p.Items)
	if err != nil {
		return massEditPreview{}, err
	}
	models := make([]PT, 0, len(found))
	for _, item := range p.Items {
		if model, ok := found[item.ID]; ok {
			models = append(models, model)
		}
	}
	refs, err := e.references(ctx, models)
	if err != nil {
		return massEditPreview{}, err
	}
	policy := security.GetFieldPolicy(ctx, e.def.Key, "read")
	shown := func(model PT, field, column string) string {
		if policy != nil && !policy.IsFieldAllowed(column) {
			return ""
		}
		return reflect.ValueOf(model).Elem().FieldByName(field).String()
	}
	out := massEditPreview{Rows: make([]massEditRow, 0, len(p.Items))}
	var sample PT
	for _, item := range p.Items {
		model, ok := found[item.ID]
		if !ok {
			out.Rows = append(out.Rows, massEditRow{ID: item.ID, Name: item.Name, Old: []massEditCell{}, State: massEditProblem, Problem: "Объект не найден или недоступен"})
			continue
		}
		row := massEditRow{ID: item.ID, Version: modelVersion(model), Code: shown(model, "Code", "code"), Name: shown(model, "Name", "name"), State: massEditChange}
		if row.Old, err = e.cells(model, refs, fields); err != nil {
			return massEditPreview{}, err
		}
		if err := e.apply(model, fields, p.Fields); err != nil {
			row.State, row.Problem = massEditProblem, massEditMessage(err)
			out.Rows = append(out.Rows, row)
			continue
		}
		sample = model
		if err := e.validate(ctx, model); err != nil {
			row.State, row.Problem = massEditProblem, massEditMessage(err)
		} else {
			after, err := e.cells(model, nil, fields)
			if err != nil {
				return massEditPreview{}, err
			}
			if sameCells(row.Old, after) {
				row.State = massEditUnchanged
			}
		}
		out.Rows = append(out.Rows, row)
	}
	out.Fields, err = e.newValues(ctx, sample, fields, p.Fields)
	return out, err
}

func (e catalogMassEditor[T, PT]) references(ctx context.Context, models []PT) (any, error) {
	if e.resolve == nil || len(models) == 0 {
		return nil, nil
	}
	return e.resolve(ctx, models...)
}

// newValues presents the new values, the same for every item, as they read on
// a changed one. A reference the user cannot read is not a value to write.
func (e catalogMassEditor[T, PT]) newValues(ctx context.Context, sample PT, fields []importField, values []massEditValue) ([]massEditField, error) {
	out := make([]massEditField, len(fields))
	for i, f := range fields {
		out[i] = massEditField{Field: f.name, Label: f.label, massEditCell: massEditCell{Value: values[i].Value.raw}}
	}
	if sample == nil {
		return out, nil
	}
	refs, err := e.references(ctx, []PT{sample})
	if err != nil {
		return nil, err
	}
	cells, err := e.cells(sample, refs, fields)
	if err != nil {
		return nil, err
	}
	for i, f := range fields {
		if f.refKey != "" && cells[i].Display == "" && string(cells[i].Value) != "null" {
			return nil, apperror.NewValidation(fmt.Sprintf("Значение реквизита «%s» не найдено или недоступно", f.label)).WithDetail("field", f.name)
		}
		out[i].massEditCell = cells[i]
	}
	return out, nil
}

// validate runs the checks that need no database, those of the add-ons
// included; the hooks of the service run with the change itself.
func (e catalogMassEditor[T, PT]) validate(ctx context.Context, model PT) error {
	if err := model.Validate(ctx); err != nil {
		return err
	}
	for _, ext := range e.shape.extensions {
		value := ext.spec.valueOf(model, false)
		if !value.IsValid() {
			continue
		}
		if validatable, ok := value.Addr().Interface().(entity.Validatable); ok {
			if err := validatable.Validate(ctx); err != nil {
				return err
			}
		}
	}
	return nil
}

// change writes the values into the item unless its version has moved on since
// the preview. It reports false for an item that already has them.
func (e catalogMassEditor[T, PT]) change(ctx context.Context, item massEditItem, values []massEditValue) (bool, error) {
	fields, err := e.accept(ctx, values)
	if err != nil {
		return false, err
	}
	model, err := e.service.GetByID(ctx, item.ID)
	if err != nil {
		return false, err
	}
	if modelVersion(model) != item.Version {
		return false, apperror.NewConcurrentModification(e.def.Key, item.ID)
	}
	before, err := e.cells(model, nil, fields)
	if err != nil {
		return false, err
	}
	if err := e.apply(model, fields, values); err != nil {
		return false, err
	}
	after, err := e.cells(model, nil, fields)
	if err != nil {
		return false, err
	}
	if sameCells(before, after) {
		return false, nil
	}
	if err := e.service.Update(ctx, model); err != nil {
		return false, err
	}
	return true, nil
}

func modelVersion(model any) int {
	return int(reflect.ValueOf(model).Elem().FieldByName("Version").Int())
}
