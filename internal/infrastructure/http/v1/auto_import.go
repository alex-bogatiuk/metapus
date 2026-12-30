package v1

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Masterminds/squirrel"
	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
	"github.com/go-playground/validator/v10"
	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/httpvalue"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/importing"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/readpolicy"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/catalog_repo"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
	"github.com/alex-bogatiuk/metapus/pkg/logger"
)

// CatalogImportHandler is a catalog handler that loads items from a file
// (загрузка данных): POST /import/preview shows the file's columns and the
// fields they may fill, POST /import loads it.
type CatalogImportHandler interface {
	ImportPreview(c *gin.Context)
	Import(c *gin.Context)
}

// importCatalogHandler adds the import routes to a declared catalog's
// handler; the embedded handler keeps its optional interfaces.
type importCatalogHandler[PT entity.CatalogEntity, C, U any] struct {
	*handlers.CatalogHandler[PT, C, U]
	objectHistory
	objectFiles
	preview, run gin.HandlerFunc
	editor       massEditor
	scan         gin.HandlerFunc // nil without AutoCatalog.Scan
}

func (h importCatalogHandler[PT, C, U]) ImportPreview(c *gin.Context) { h.preview(c) }
func (h importCatalogHandler[PT, C, U]) Import(c *gin.Context)        { h.run(c) }

func (h importCatalogHandler[PT, C, U]) massEditor() massEditor { return h.editor }

func (h importCatalogHandler[PT, C, U]) BindCatalogOwnership(port domain.OwnedCatalogs, hasChildren, _ bool) {
	// The derived request shapes already check the required owner field.
	h.CatalogHandler.BindCatalogOwnership(port, hasChildren, false)
}

// importField is a field of the create request a column may fill.
type importField struct {
	name, label string
	column      string // the column field policies check
	field       reflect.StructField
	enumValues  []metadata.EnumValue // registered enum labels/codes for string enum fields
	required    bool
	refKey      string // entity key of the referenced catalog, "" for none
	refTable    string // the table a reference is looked up in, "" for none
	parent      bool   // the hierarchy's parent
	folder      *bool  // is_folder of the looked up item; nil for any item
}

// importer loads rows of a file into a declared catalog through its service,
// as its create and update routes would.
type importer[T entity.DefinitionProvider, PT catalogModel[T]] struct {
	gate      optionGate
	def       entity.Definition
	shape     *autoShape
	service   *domain.CatalogService[PT]
	fields    []importField
	ownership *catalogOwnership
}

func newImporter[T entity.DefinitionProvider, PT catalogModel[T]](def entity.Definition, shape *autoShape, service *domain.CatalogService[PT], known map[string]entity.Definition, gate optionGate) *importer[T, PT] {
	model := reflect.TypeFor[T]()
	extensionFields := map[string]extensionField{}
	for _, ext := range shape.extensions {
		for _, f := range ext.spec.fields {
			extensionFields[ext.wire(f.name)] = f
		}
	}
	im := &importer[T, PT]{gate: gate, def: def, shape: shape, service: service}
	for i := range shape.create.NumField() {
		f := shape.create.Field(i)
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if elem, optional := httpvalue.OptionalElement(f.Type); optional && elem == reflect.TypeFor[entity.TypedRef]() {
			continue
		}
		if f.Type == reflect.TypeFor[entity.TypedRef]() || name == "" || name == "-" || name == "attributes" {
			continue
		}
		field := importField{name: name, label: name, field: f, required: strings.Contains(f.Tag.Get("binding"), "required")}
		if original, ok := model.FieldByName(f.Name); ok {
			field.column, _, _ = strings.Cut(original.Tag.Get("db"), ",")
			field.enumValues = enumValuesForField(original.Type)
			if label := autoMetaValue(original, "label"); label != "" {
				field.label = label
			}
			if key := autoRefKey(original); key != "" {
				field.refKey, field.refTable = key, known[key].Table
			}
		} else if ext, ok := extensionFields[f.Name]; ok {
			field.column = ext.column
			field.enumValues = enumValuesForField(ext.field.Type)
			if label := autoMetaValue(ext.field, "label"); label != "" {
				field.label = label
			}
			if ext.refKey != "" {
				target := known[ext.refKey]
				field.refKey, field.refTable = target.Key, target.Table
			}
		}
		switch f.Name {
		case "Code":
			field.label = "Код"
		case "Name":
			field.label = "Наименование"
		case "ParentID":
			field.label, field.refKey, field.refTable, field.parent = "Родитель", def.Key, def.Table, true
			if def.Hierarchy.HierarchyType == entity.HierarchyGroupsAndItems && def.Hierarchy.FolderAsParentOnly {
				folder := true
				field.label, field.folder = "Группа", &folder
			}
		case "IsFolder":
			field.label = "Это группа"
		}
		im.fields = append(im.fields, field)
	}
	return im
}

func autoMetaValue(f reflect.StructField, key string) string {
	for part := range strings.SplitSeq(f.Tag.Get("meta"), ",") {
		if value, ok := strings.CutPrefix(strings.TrimSpace(part), key+":"); ok {
			return value
		}
	}
	return ""
}

func (im *importer[T, PT]) fieldByName(name string) (importField, bool) {
	for _, f := range im.fields {
		if f.name == name {
			return f, true
		}
	}
	return importField{}, false
}

// readFile decodes and reads the uploaded file.
func readFile(fileName, content string) (*importing.Table, error) {
	data, err := base64.StdEncoding.DecodeString(content)
	if err != nil {
		return nil, apperror.NewValidation("Содержимое файла должно быть в base64").WithCause(err)
	}
	return importing.Read(fileName, data)
}

func (im *importer[T, PT]) visible(ctx context.Context) *importer[T, PT] {
	if !options.HasHidden(ctx, im.def.Key) {
		return im
	}
	visible := *im
	visible.fields = slices.DeleteFunc(slices.Clone(im.fields), func(f importField) bool { return options.Hidden(ctx, im.def.Key, "", f.name) })
	return &visible
}

// preview answers the file's columns with the fields they look like, the
// catalog's fields and the first rows.
func (im *importer[T, PT]) preview(c *gin.Context) {
	im = im.visible(c.Request.Context())
	var req dto.ImportPreviewRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		_ = c.Error(apperror.NewInvalidRequest(err))
		return
	}
	table, err := readFile(req.FileName, req.Content)
	if err != nil {
		_ = c.Error(err)
		return
	}
	resp := dto.ImportPreviewResponse{Total: len(table.Rows), Rows: [][]string{}}
	for _, f := range im.fields {
		resp.Fields = append(resp.Fields, dto.ImportField{Name: f.name, Label: f.label, Required: f.required, Reference: f.refTable != ""})
	}
	taken := map[string]bool{}
	for _, header := range table.Header {
		column := dto.ImportColumn{Header: header}
		wanted := strings.ToLower(strings.TrimSpace(header))
		for _, f := range im.fields {
			if !taken[f.name] && (strings.ToLower(f.label) == wanted || strings.ToLower(f.name) == wanted) {
				column.Field, taken[f.name] = f.name, true
				break
			}
		}
		resp.Columns = append(resp.Columns, column)
	}
	for i := 0; i < len(table.Rows) && i < 10; i++ {
		resp.Rows = append(resp.Rows, table.Rows[i].Cells)
	}
	c.JSON(http.StatusOK, resp)
}

// errRollback ends an import that is not to be stored.
var errRollback = errors.New("import rolled back")

// _importLockTimeout bounds the wait for another import of the catalog; a
// stricter lock_timeout of the transaction wins.
const _importLockTimeout = 10 * time.Second

// run loads the file. Every row runs in a savepoint of one transaction, so
// a failed row leaves the others to be checked; the transaction commits only
// when no row failed and the run is not a dry run.
func (im *importer[T, PT]) run(c *gin.Context) {
	im = im.visible(c.Request.Context())
	ctx := c.Request.Context()
	var req dto.ImportCatalogRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		_ = c.Error(apperror.NewInvalidRequest(err))
		return
	}
	if !req.MatchByCode {
		if err := im.gate.check(ctx); err != nil {
			_ = c.Error(err)
			return
		}
	}
	table, err := readFile(req.FileName, req.Content)
	if err != nil {
		_ = c.Error(err)
		return
	}
	columns, err := im.columns(table.Header, req.Mapping, !req.MatchByCode)
	if err != nil {
		_ = c.Error(err)
		return
	}
	if req.MatchByCode && !slicesContainsField(columns, "code") {
		_ = c.Error(apperror.NewValidation("Чтобы обновлять элементы по коду, сопоставьте колонку с полем «Код»"))
		return
	}
	txm, err := tenant.GetTxManager(ctx)
	if err != nil {
		_ = c.Error(apperror.NewInternal(err))
		return
	}
	resp := dto.ImportCatalogResponse{DryRun: req.DryRun, Errors: []dto.ImportRowError{}}
	refs := map[string]id.ID{}
	err = txm.RunInTransaction(ctx, func(ctx context.Context) error {
		// The catalog lock belongs to the whole import, outside the row savepoints.
		started := time.Now()
		if err := catalog_repo.LockCatalogWithTimeout(ctx, im.def, _importLockTimeout); err != nil {
			if errors.Is(err, catalog_repo.ErrCatalogBusy) {
				logger.Warn(ctx, "catalog import lock timed out", "catalog", im.def.Key,
					"waited", time.Since(started), "max_wait", _importLockTimeout)
				return apperror.NewImportInProgress()
			}
			return err
		}
		for _, row := range table.Rows {
			if err := ctx.Err(); err != nil {
				return err
			}
			created, err := im.importRow(ctx, row, columns, req.MatchByCode, refs)
			if err := ctx.Err(); err != nil {
				return err
			}
			if err != nil {
				// The row savepoint is rolled back, but the file is not consistent
				// any more: a concurrent writer won, so the whole import stops.
				if postgres.IsConcurrencyAbort(err) {
					logger.Warn(ctx, "catalog import interrupted", "catalog", im.def.Key,
						"line", row.Line, "sqlstate", postgres.SQLState(err))
					return apperror.NewImportInterrupted().WithCause(err)
				}
				failure := importRowFailure(row.Line, columns, err)
				if _, public := publicRowMessage(err); !public {
					var cell *importCellError
					if !errors.As(err, &cell) || !errors.As(cell.err, new(importValueError)) {
						logger.Warn(ctx, "catalog import row failed", "catalog", im.def.Key, "line", row.Line, "error", err)
					}
				}
				resp.Errors = append(resp.Errors, failure)
				continue
			}
			if created {
				resp.Created++
			} else {
				resp.Updated++
			}
		}
		if len(resp.Errors) > 0 || req.DryRun {
			return errRollback
		}
		return nil
	})
	if err != nil && !errors.Is(err, errRollback) {
		_ = c.Error(err)
		return
	}
	resp.Applied = err == nil
	c.JSON(http.StatusOK, resp)
}

func slicesContainsField(columns []importColumn, name string) bool {
	for _, c := range columns {
		if c.field.name == name {
			return true
		}
	}
	return false
}

// importColumn is a file column and the field it fills.
type importColumn struct {
	index  int
	header string
	field  importField
}

// columns checks the mapping: known headers and fields, each field once,
// and, when every row creates an item, every required field filled; rows
// that update items keep the fields the file does not have.
func (im *importer[T, PT]) columns(header []string, mapping map[string]string, requireAll bool) ([]importColumn, error) {
	index := map[string]int{}
	for i, h := range header {
		index[h] = i
	}
	var columns []importColumn
	used := map[string]string{}
	for h, name := range mapping {
		if name == "" {
			continue
		}
		i, ok := index[h]
		if !ok {
			return nil, apperror.NewValidation(fmt.Sprintf("В файле нет колонки «%s»", h))
		}
		f, ok := im.fieldByName(name)
		if !ok {
			return nil, apperror.NewValidation(fmt.Sprintf("У справочника нет поля %s", name))
		}
		if other, dup := used[name]; dup {
			return nil, apperror.NewValidation(fmt.Sprintf("Поле «%s» заполняют две колонки: «%s» и «%s»", f.label, other, h))
		}
		used[name] = h
		columns = append(columns, importColumn{index: i, header: h, field: f})
	}
	for _, f := range im.fields {
		if f.required && (requireAll || f.name == "ownerId" && im.def.Owner != "") && used[f.name] == "" {
			return nil, apperror.NewValidation(fmt.Sprintf("Сопоставьте колонку с обязательным полем «%s»", f.label))
		}
	}
	return columns, nil
}

// importRow creates the row's item or, with matchByCode, updates the item
// with its code. It reports whether it created one, or what is wrong.
func (im *importer[T, PT]) importRow(ctx context.Context, row importing.Row, columns []importColumn, matchByCode bool, refs map[string]id.ID) (bool, error) {
	values := map[string]reflect.Value{}
	for _, col := range columns {
		value, err := im.convert(ctx, col.field, row.Cells[col.index], refs)
		if err != nil {
			return false, &importCellError{column: col.header, err: err}
		}
		values[col.field.field.Name] = value
	}

	var existingID *id.ID
	var matchedCode string
	var owner id.ID
	if im.def.Owner != "" {
		if value, ok := values["OwnerID"]; ok {
			owner = value.Interface().(id.ID)
		}
		if id.IsNil(owner) {
			return false, apperror.NewValidation("Укажите владельца").WithDetail("field", "ownerId")
		}
	}
	if code, ok := values["Code"]; ok && matchByCode && code.String() != "" {
		matchedCode = strings.TrimSpace(code.String())
		found, err := lookupByCode(ctx, im.def, owner, matchedCode)
		if err != nil {
			return false, err
		}
		existingID = found
	}
	if existingID == nil {
		req := reflect.New(im.shape.create).Elem()
		for name, value := range values {
			req.FieldByName(name).Set(value)
		}
		if err := binding.Validator.ValidateStruct(req.Addr().Interface()); err != nil {
			return false, err
		}
		model := PT(newAutoModel[T](req, entity.CatalogKind))
		im.shape.applyAutoRequest(req, model)
		if err := im.service.Create(ctx, model); err != nil {
			return false, err
		}
		return true, nil
	}

	existing, err := im.service.GetByID(ctx, *existingID)
	if err != nil {
		return false, err
	}
	if im.def.Owner != "" {
		current := any(existing).(interface {
			GetOwnerID() id.ID
			GetCode() string
			IsDeletionMarked() bool
		})
		if current.GetOwnerID() != owner || current.GetCode() != matchedCode || current.IsDeletionMarked() {
			return false, apperror.NewConcurrentModification(im.def.Key, *existingID).WithDetail("field", "code")
		}
	}
	req := im.updateRequest(existing)
	for name, value := range values {
		req.FieldByName(name).Set(value)
	}
	if err := binding.Validator.ValidateStruct(req.Addr().Interface()); err != nil {
		return false, err
	}
	im.shape.applyAutoRequest(req, existing)
	if err := im.service.Update(ctx, existing); err != nil {
		return false, err
	}
	return false, nil
}

// updateRequest is an update request that keeps every field of the item.
func (im *importer[T, PT]) updateRequest(existing PT) reflect.Value {
	stored := reflect.ValueOf(existing).Elem()
	req := reflect.New(im.shape.update).Elem()
	for i := range req.NumField() {
		f := req.Type().Field(i)
		if from := stored.FieldByName(f.Name); from.IsValid() && from.Type().AssignableTo(f.Type) {
			req.Field(i).Set(from)
		}
	}
	return req
}

// importValueError carries a message produced locally while interpreting a
// cell. Adapter and service errors use the shared public-error policy.
type importValueError string

func (e importValueError) Error() string { return string(e) }

type importCellError struct {
	column string
	err    error
}

func (e *importCellError) Error() string {
	if value, ok := errors.AsType[importValueError](e.err); ok {
		return value.Error()
	}
	return rowMessage(e.err)
}
func (e *importCellError) Unwrap() error { return e.err }

func importRowFailure(line int, columns []importColumn, err error) dto.ImportRowError {
	failure := dto.ImportRowError{Line: line, Column: columnOf(err, columns), Message: rowMessage(err)}
	var cell *importCellError
	if errors.As(err, &cell) {
		failure.Column = cell.column
		failure.Message = cell.Error()
	}
	if appErr, ok := apperror.PublicRowError(err); ok {
		failure.Code = appErr.Code
	}
	return failure
}

// convert reads a cell as the field's type; a reference is the code or name
// of an item of the referenced catalog.
func (im *importer[T, PT]) convert(ctx context.Context, f importField, text string, refs map[string]id.ID) (reflect.Value, error) {
	if f.name == "ownerId" && im.def.Owner != "" {
		if text == "" {
			return reflect.Value{}, apperror.NewValidation("Укажите владельца").WithDetail("field", "ownerId")
		}
		found, err := im.ownership.resolveImportOwner(ctx, im.def.Owner, text, refs)
		if err != nil {
			return reflect.Value{}, err
		}
		return reflect.ValueOf(found), nil
	}
	t := f.field.Type
	if t == reflect.TypeFor[httpvalue.OptionalID]() {
		change := httpvalue.OptionalID{Set: true}
		if text != "" {
			found, err := f.reference(ctx, text, refs)
			if err != nil {
				return reflect.Value{}, err
			}
			change.Value = &found
		}
		return reflect.ValueOf(change), nil
	}
	pointer := t.Kind() == reflect.Pointer
	base := t
	if pointer {
		base = t.Elem()
	}
	if text == "" {
		return reflect.Zero(t), nil
	}
	var value reflect.Value
	switch {
	case base == reflect.TypeFor[id.ID]():
		found, err := f.reference(ctx, text, refs)
		if err != nil {
			return reflect.Value{}, err
		}
		value = reflect.ValueOf(found)
	case base == reflect.TypeFor[types.Quantity]():
		q, err := types.ParseQuantity(strings.ReplaceAll(strings.ReplaceAll(text, " ", ""), ",", "."))
		if err != nil {
			return reflect.Value{}, importValueError(fmt.Sprintf("не число: «%s»", text))
		}
		value = reflect.ValueOf(q)
	case base == reflect.TypeFor[types.MinorUnits]():
		n, err := strconv.ParseInt(strings.ReplaceAll(text, " ", ""), 10, 64)
		if err != nil {
			return reflect.Value{}, importValueError(fmt.Sprintf("не целое число минимальных единиц: «%s»", text))
		}
		value = reflect.ValueOf(types.MinorUnits(n))
	case base == reflect.TypeFor[time.Time]():
		loc, err := postgres.TenantLocation(ctx)
		if err != nil {
			return reflect.Value{}, err
		}
		parsed, err := parseImportDate(text, loc)
		if err != nil {
			return reflect.Value{}, err
		}
		value = reflect.ValueOf(parsed)
	case base == reflect.TypeFor[types.Date]():
		parsed, err := parseImportDate(text, time.UTC)
		if err != nil {
			return reflect.Value{}, err
		}
		value = reflect.ValueOf(types.DateOf(parsed, parsed.Location()))
	case base.Kind() == reflect.Bool:
		switch strings.ToLower(text) {
		case "да", "1", "true", "истина", "yes", "+":
			value = reflect.ValueOf(true)
		case "нет", "0", "false", "ложь", "no", "-":
			value = reflect.ValueOf(false)
		default:
			return reflect.Value{}, importValueError(fmt.Sprintf("ожидается «да» или «нет»: «%s»", text))
		}
	case base.Kind() >= reflect.Int && base.Kind() <= reflect.Int64:
		n, err := strconv.ParseInt(strings.ReplaceAll(text, " ", ""), 10, 64)
		if err != nil {
			return reflect.Value{}, importValueError(fmt.Sprintf("не целое число: «%s»", text))
		}
		value = reflect.New(base).Elem()
		value.SetInt(n)
	case base.Kind() == reflect.String:
		value = reflect.New(base).Elem()
		value.SetString(resolveImportEnum(text, f.enumValues))
	default:
		return reflect.Value{}, importValueError("поле этого вида из файла не загружается")
	}
	value = value.Convert(base)
	if pointer {
		ptr := reflect.New(base)
		ptr.Elem().Set(value)
		return ptr, nil
	}
	return value, nil
}

// enumValuesForField returns registered enum values for a field type (unwrapping pointer types).
func enumValuesForField(t reflect.Type) []metadata.EnumValue {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return metadata.EnumValuesOf(t)
}

// resolveImportEnum maps either a registered enum's wire code or its display
// label (case-insensitively) to the canonical wire code. Unknown values stay
// untouched so domain validation reports its own field error.
func resolveImportEnum(text string, values []metadata.EnumValue) string {
	if len(values) == 0 {
		return text
	}
	trimmed := strings.TrimSpace(text)
	for _, ev := range values {
		if strings.EqualFold(ev.Value, trimmed) || strings.EqualFold(ev.Label, trimmed) {
			return ev.Value
		}
	}
	return text
}

// parseImportDate reads a cell's date; one without a time zone is in loc.
func parseImportDate(text string, loc *time.Location) (time.Time, error) {
	for _, layout := range []string{"02.01.2006", "2006-01-02", "02.01.2006 15:04", "2006-01-02T15:04:05Z07:00"} {
		if t, err := time.ParseInLocation(layout, text, loc); err == nil {
			return t, nil
		}
	}
	return time.Time{}, importValueError(fmt.Sprintf("не дата: «%s» (ожидается ДД.ММ.ГГГГ)", text))
}

// reference reads a cell as a reference: the code or name of an item, or a
// bare identifier when the field has no table to look it up in.
func (f importField) reference(ctx context.Context, text string, refs map[string]id.ID) (id.ID, error) {
	if f.refTable == "" {
		parsed, err := id.Parse(text)
		if err != nil {
			return id.ID{}, importValueError(fmt.Sprintf("не идентификатор: «%s»", text))
		}
		return parsed, nil
	}
	return lookupReference(ctx, f.refKey, f.refTable, text, f.lookupFolder(), refs)
}

// lookupFolder is the is_folder of the item a column names: a parent is
// looked up as its hierarchy mode allows, any other reference is an element.
func (f importField) lookupFolder() *bool {
	if f.parent {
		return f.folder
	}
	element := false
	return &element
}

// lookupReference finds the item of table whose code or name is text, with
// is_folder equal to folder unless it is nil, enforcing RBAC, RLS, FLS and CEL.
func lookupReference(ctx context.Context, refKey, table, text string, folder *bool, cache map[string]id.ID) (id.ID, error) {
	kind := "any"
	if folder != nil {
		kind = strconv.FormatBool(*folder)
	}
	key := refKey + "\x00" + table + "\x00" + kind + "\x00" + strings.ToLower(text)
	if found, ok := cache[key]; ok {
		return found, nil
	}
	if !strings.HasPrefix(table, "cat_") {
		return id.ID{}, importValueError("ссылка на документ из файла не загружается")
	}

	// The HTTP chain installs the authorized reader; without it the lookup
	// would skip RLS and CEL, so it refuses instead.
	reads, hasReads := readaccess.FromContext(ctx)
	if !hasReads || refKey == "" {
		return id.ID{}, apperror.NewForbidden("authorized reader is unavailable")
	}
	refDef, err := reads.Require(ctx, refKey)
	if err != nil {
		return id.ID{}, importValueError(fmt.Sprintf("нет прав на чтение справочника для «%s»", text))
	}
	codeAllowed, nameAllowed, folderAllowed := false, false, true
	for _, fld := range refDef.Fields {
		switch fld.Column {
		case "code":
			codeAllowed = readaccess.FieldAllowed(ctx, refDef, fld)
		case "name":
			nameAllowed = readaccess.FieldAllowed(ctx, refDef, fld)
		case "is_folder":
			folderAllowed = readaccess.FieldAllowed(ctx, refDef, fld)
		}
	}
	if !codeAllowed && !nameAllowed {
		return id.ID{}, importValueError("нет прав на чтение полей поиска справочника")
	}
	// Telling groups from items reads is_folder: a profile that hides it
	// cannot look references up by it either.
	if folder != nil && !folderAllowed {
		return id.ID{}, importValueError("нет прав на чтение признака группы справочника")
	}

	var matchParts squirrel.Or
	if codeAllowed {
		matchParts = append(matchParts, squirrel.Expr("lower(code) = lower(?)", text))
	}
	if nameAllowed {
		matchParts = append(matchParts, squirrel.Expr("lower(name) = lower(?)", text))
	}

	// Candidates come in id order, batch by batch, until two of them are
	// readable: a row CEL hides must not crowd out a visible one.
	const batchSize = 128
	qb := squirrel.StatementBuilder.PlaceholderFormat(squirrel.Dollar).
		Select("id").
		From(table).
		Where("NOT deletion_mark").
		Where(matchParts).
		OrderBy("id").
		Limit(batchSize)
	if folder != nil {
		qb = qb.Where(squirrel.Eq{"is_folder": *folder})
	}
	for _, cond := range readpolicy.ApplyConditions(security.GetDataScope(ctx), refKey, refDef.Dimensions) {
		qb = qb.Where(cond)
	}
	querier := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	var found []id.ID
	var after id.ID
	for len(found) < 2 {
		sqlStr, args, err := qb.Where(squirrel.Gt{"id": after}).ToSql()
		if err != nil {
			return id.ID{}, fmt.Errorf("build reference lookup %s: %w", table, err)
		}
		rows, err := querier.Query(ctx, sqlStr, args...)
		if err != nil {
			return id.ID{}, fmt.Errorf("look up %s: %w", table, err)
		}
		candidates, err := pgx.CollectRows(rows, pgx.RowTo[id.ID])
		if err != nil {
			return id.ID{}, fmt.Errorf("look up %s: %w", table, err)
		}
		if len(candidates) == 0 {
			break
		}
		projected, err := reads.ReadIDs(ctx, refKey, candidates)
		if err != nil {
			return id.ID{}, fmt.Errorf("authorize reference %s: %w", table, err)
		}
		for _, p := range projected {
			found = append(found, p.ID)
		}
		if len(candidates) < batchSize {
			break
		}
		after = candidates[len(candidates)-1]
	}

	switch len(found) {
	case 0:
		if folder != nil && *folder {
			return id.ID{}, importValueError(fmt.Sprintf("нет группы «%s»", text))
		}
		return id.ID{}, importValueError(fmt.Sprintf("не найдено «%s»", text))
	case 1:
		cache[key] = found[0]
		return found[0], nil
	default:
		return id.ID{}, importValueError(fmt.Sprintf("«%s» неоднозначно: укажите код", text))
	}
}

// lookupByCode finds the item of def.Table with code within caller's RLS/FLS scope; nil when none.
func lookupByCode(ctx context.Context, def entity.Definition, owner id.ID, code string) (*id.ID, error) {
	if fp := security.GetFieldPolicy(ctx, def.Key, "read"); fp != nil {
		if !fp.IsFieldAllowed("code") {
			return nil, apperror.NewForbidden("чтение поля «Код» запрещено профилем безопасности")
		}
		if def.Owner != "" && !fp.IsFieldAllowed("owner_id") {
			return nil, apperror.NewForbidden("чтение поля владельца запрещено профилем безопасности").WithDetail("field", "ownerId")
		}
	}
	qb := squirrel.StatementBuilder.PlaceholderFormat(squirrel.Dollar).
		Select("id").
		From(def.Table).
		Where("NOT deletion_mark").
		Where(squirrel.Eq{"code": code}).
		Limit(1)
	if def.Owner != "" {
		qb = qb.Where(squirrel.Eq{"owner_id": owner})
	}
	for _, cond := range readpolicy.ApplyConditions(security.GetDataScope(ctx), def.Key, def.RLSDimensions) {
		qb = qb.Where(cond)
	}
	sqlStr, args, err := qb.ToSql()
	if err != nil {
		return nil, fmt.Errorf("build code lookup: %w", err)
	}
	var found id.ID
	err = postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, sqlStr, args...).Scan(&found)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("look up code: %w", err)
	}
	return &found, nil
}

// rowMessage is what the user reads of a row's failure: the business
// message, or a field rule broken.
func rowMessage(err error) string {
	if message, ok := publicRowMessage(err); ok {
		return message
	}
	return "строка не записана"
}

// publicRowMessage is the part of a failure the user may read, if any.
func publicRowMessage(err error) (string, bool) {
	var invalid validator.ValidationErrors
	if errors.As(err, &invalid) && len(invalid) > 0 {
		if invalid[0].Tag() == "required" {
			return "обязательное поле не заполнено", true
		}
		return fmt.Sprintf("значение не проходит правило «%s»", invalid[0].Tag()), true
	}
	if appErr, ok := apperror.PublicRowError(err); ok {
		return appErr.Message, true
	}
	return "", false
}

// columnOf is the column of the field a validation failure names.
func columnOf(err error, columns []importColumn) string {
	if appErr, ok := apperror.AsAppError(err); ok {
		field, _ := appErr.Details["field"].(string)
		for _, c := range columns {
			if c.field.name == field {
				return c.header
			}
		}
	}
	var invalid validator.ValidationErrors
	if errors.As(err, &invalid) && len(invalid) > 0 {
		for _, c := range columns {
			if c.field.field.Name == invalid[0].StructField() {
				return c.header
			}
		}
	}
	return ""
}
