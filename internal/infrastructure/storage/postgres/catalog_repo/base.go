// Package catalog_repo provides PostgreSQL implementations for catalog repositories.
// In Database-per-Tenant architecture, TxManager is obtained from context per-request.
package catalog_repo

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Masterminds/squirrel"
	"github.com/georgysavva/scany/v2/pgxscan"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/cursor"
	filterPkg "github.com/alex-bogatiuk/metapus/internal/domain/filter"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/readpolicy"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/extension_repo"
	pgfilter "github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/filter"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/keyset"
)

// NewCatalogRepoForDefinition uses the same hierarchy and logical key as the
// service and HTTP registration, without a second independent boolean.
func NewCatalogRepoForDefinition[T any](def entity.Definition, selectCols []string, newFn func() T) *BaseCatalogRepo[T] {
	if err := def.Validate(); err != nil {
		panic(err)
	}
	if def.Kind != entity.CatalogKind {
		panic("catalog repository requires a catalog definition")
	}
	repo := NewBaseCatalogRepo(def.Table, selectCols, newFn, def.Hierarchy)
	repo.SetEntityName(def.Key)
	repo.owned = def.Owner != ""
	for dim, col := range def.RLSDimensions {
		if !slices.Contains(selectCols, col) {
			panic(fmt.Sprintf("catalog %q: RLS dimension %q column %q is not a column of the catalog", def.Name, dim, col))
		}
		repo.RegisterRLSDimension(dim, col)
	}
	return repo
}

// BaseCatalogRepo provides common CRUD operations for catalog entities.
// Embed this in specific catalog repositories.
//
// In Database-per-Tenant architecture:
// - TxManager is obtained from context per-request
// - No tenant filtering in queries (isolation is physical)
type BaseCatalogRepo[T any] struct {
	filterFields    map[string]filterPkg.FieldSpec
	tableName       string
	selectCols      []string
	newFn           func() T
	validCols       map[string]struct{}
	orderCols       map[string]struct{}
	hierarchyMeta   entity.CatalogMeta
	hierarchical    bool // true = supports parent_id/is_folder hierarchy
	owned           bool
	referenceFields map[string]filterPkg.ReferenceFieldInfo // field name → reference catalog info (for deep filtering)

	// entityName is the logical entity name (e.g. "organization") used for per-entity RLS.
	entityName string

	// rlsDimensions maps security dimension names to DB column names.
	// Configured via RegisterRLSDimension. At query time, DataScope.ApplyConditions
	// uses this map to inject WHERE conditions for matching dimensions.
	rlsDimensions map[string]string // e.g. {"organization": "organization_id"}

	// extensions are the tables of add-on fields one to one with the
	// catalog's that list filters and the search reach (RegisterExtensionTable).
	extensions extension_repo.Tables
}

// NewBaseCatalogRepo creates a new base catalog repository.
// Note: TxManager is obtained from context, not stored in struct.
// The hierarchy declaration decides which of parent_id and is_folder may be
// filtered and sorted by: a flat catalog has neither, items_only has no groups.
func NewBaseCatalogRepo[T any](
	tableName string,
	selectCols []string,
	newFn func() T,
	hierarchy entity.CatalogMeta,
) *BaseCatalogRepo[T] {
	hierarchical := hierarchy.Hierarchical
	validCols := make(map[string]struct{}, len(selectCols)+4)
	orderCols := make(map[string]struct{}, len(selectCols)+6)
	for _, col := range selectCols {
		validCols[col] = struct{}{}
		orderCols[col] = struct{}{}
	}
	validCols["id"] = struct{}{}
	if hierarchical {
		validCols["parent_id"] = struct{}{}
	}

	orderCols["id"] = struct{}{}
	orderCols["code"] = struct{}{}
	orderCols["name"] = struct{}{}
	orderCols["created_at"] = struct{}{}
	orderCols["updated_at"] = struct{}{}

	filterFields := postgres.ExtractFilterFields[T](selectCols...)
	for _, col := range selectCols {
		if spec, ok := filterFields[col]; !ok || spec.IsReferencePair() {
			delete(validCols, col)
			delete(orderCols, col)
		}
	}
	unused := map[string]bool{"parent_id": !hierarchical, "is_folder": hierarchy.HierarchyType != entity.HierarchyGroupsAndItems}
	for col, drop := range unused {
		if drop {
			delete(filterFields, col)
			delete(validCols, col)
			delete(orderCols, col)
		}
	}
	return &BaseCatalogRepo[T]{
		filterFields:  filterFields,
		tableName:     tableName,
		selectCols:    selectCols,
		newFn:         newFn,
		validCols:     validCols,
		orderCols:     orderCols,
		hierarchical:  hierarchical,
		hierarchyMeta: hierarchy,
	}
}

// SetEntityName sets the logical entity name for per-entity RLS dimension resolution.
func (r *BaseCatalogRepo[T]) SetEntityName(name string) {
	r.entityName = name
}

// RegisterRLSDimension registers a security dimension for row-level filtering.
// dimensionName is a logical name (e.g., "organization", "counterparty", "cost_article").
// dbColumn is the actual DB column name in this entity's table (e.g., "organization_id").
//
// At query time, if the user's DataScope has allowed values for this dimension,
// a WHERE dbColumn IN (...) condition is added automatically.
func (r *BaseCatalogRepo[T]) RegisterRLSDimension(dimensionName, dbColumn string) {
	if r.rlsDimensions == nil {
		r.rlsDimensions = make(map[string]string)
	}
	r.rlsDimensions[dimensionName] = dbColumn
}

// GetTxManager retrieves TxManager from context.
// Panics if not found - this indicates a programming error (missing TenantDB middleware).
// GetTxManager returns the TxManager from context (exported for concrete repos).
func (r *BaseCatalogRepo[T]) GetTxManager(ctx context.Context) *postgres.TxManager {
	return postgres.MustGetTxManager(ctx)
}

// Builder returns a new squirrel builder with PostgreSQL placeholder format.
func (r *BaseCatalogRepo[T]) Builder() squirrel.StatementBuilderType {
	return squirrel.StatementBuilder.PlaceholderFormat(squirrel.Dollar)
}

// RegisterReferenceField registers a reference field (e.g., counterpart_id)
// so that dot-notation filters like "counterpart_id.inn" are translated into
// EXISTS subqueries on the reference catalog table.
func (r *BaseCatalogRepo[T]) RegisterReferenceField(fieldName, refTableName, foreignKey string, fields map[string]filterPkg.FieldSpec) {
	if r.referenceFields == nil {
		r.referenceFields = make(map[string]filterPkg.ReferenceFieldInfo)
	}
	r.referenceFields[fieldName] = filterPkg.ReferenceFieldInfo{
		TableName:  refTableName,
		ForeignKey: foreignKey,
		Fields:     fields,
	}
}

// Create inserts a new entity using its "db" tags.
func (r *BaseCatalogRepo[T]) Create(ctx context.Context, entity T) error {
	return r.withHierarchyWrite(ctx, entity, false, func(ctx context.Context) error { return r.create(ctx, entity) })
}

func (r *BaseCatalogRepo[T]) create(ctx context.Context, entity T) error {
	data := postgres.StructToMap(entity)
	if len(data) == 0 {
		return fmt.Errorf("no db tags found in entity")
	}

	// Filter to only include columns that exist in DB
	filteredData := make(map[string]any, len(r.selectCols))
	for _, col := range r.selectCols {
		if val, ok := data[col]; ok {
			filteredData[col] = val
		}
	}

	q := r.Builder().
		Insert(r.tableName).
		SetMap(filteredData)

	sql, args, err := q.ToSql()
	if err != nil {
		return fmt.Errorf("build insert: %w", err)
	}

	querier := r.GetTxManager(ctx).GetQuerier(ctx)
	_, err = querier.Exec(ctx, sql, args...)
	if err != nil {
		if postgres.IsForeignKeyViolation(err) {
			field := postgres.ExtractForeignKeyField(err, r.tableName)
			return apperror.NewBusinessRule("INVALID_REFERENCE", "Связанный элемент удален. Выберите другой.").
				WithDetail("field", field)
		}
		if postgres.UniqueViolationOn(err, "code") {
			return duplicateCode(err)
		}
		return fmt.Errorf("insert %s: %w", r.tableName, err)
	}

	return nil
}

// duplicateCode is the error of a write whose code another item holds.
func duplicateCode(err error) error {
	return apperror.NewConflict("Код уже занят другим элементом").WithDetail("field", "code").WithCause(err)
}

// Update modifies an existing entity with optimistic locking.
func (r *BaseCatalogRepo[T]) Update(ctx context.Context, entity T) error {
	return r.withHierarchyWrite(ctx, entity, true, func(ctx context.Context) error { return r.update(ctx, entity) })
}

func (r *BaseCatalogRepo[T]) update(ctx context.Context, entity T) error {
	data := postgres.StructToMap(entity)
	if len(data) == 0 {
		return fmt.Errorf("no db tags found in entity")
	}

	entityID, ok := data["id"]
	if !ok {
		return fmt.Errorf("entity has no 'id' field with db tag")
	}

	version, ok := data["version"].(int)
	if !ok {
		return fmt.Errorf("entity has no 'version' field or it is not an int")
	}

	// Exclude immutable fields from SET
	filteredData := make(map[string]any, len(r.selectCols))
	for _, col := range r.selectCols {
		if col == "id" {
			continue // never update ID
		}
		if col == "version" {
			continue // version is managed by repo (optimistic locking)
		}
		if val, ok := data[col]; ok {
			filteredData[col] = val
		}
	}

	q := r.Builder().
		Update(r.tableName).
		SetMap(filteredData).
		Set("version", squirrel.Expr("version + 1")).
		Where(squirrel.Eq{"id": entityID}).
		Where(squirrel.Eq{"version": version}).
		Suffix("RETURNING version")

	sql, args, err := q.ToSql()
	if err != nil {
		return fmt.Errorf("build update: %w", err)
	}

	querier := r.GetTxManager(ctx).GetQuerier(ctx)

	var newVersion int
	err = querier.QueryRow(ctx, sql, args...).Scan(&newVersion)
	if err != nil {
		if err == pgx.ErrNoRows {
			return apperror.NewConcurrentModification(r.tableName, entityID)
		}
		if postgres.IsForeignKeyViolation(err) {
			field := postgres.ExtractForeignKeyField(err, r.tableName)
			return apperror.NewBusinessRule("INVALID_REFERENCE", "Связанный элемент удален. Выберите другой.").
				WithDetail("field", field)
		}
		if postgres.UniqueViolationOn(err, "code") {
			return duplicateCode(err)
		}
		return fmt.Errorf("update %s: %w", r.tableName, err)
	}

	// Update entity in memory to prevent stale object issues
	if v, ok := any(entity).(interface{ SetVersion(int) }); ok {
		v.SetVersion(newVersion)
	}

	return nil
}

// BaseSelect starts a catalog query with the entity columns and data scope.
func (r *BaseCatalogRepo[T]) BaseSelect(ctx context.Context) squirrel.SelectBuilder {
	return r.Builder().
		Select(r.selectCols...).
		From(r.tableName)
}

// buildWhereConditions builds WHERE conditions for list filtering.
// Returns conditions that can be applied to any SelectBuilder via Where().
func (r *BaseCatalogRepo[T]) buildWhereConditions(ctx context.Context, filter domain.ListFilter) ([]squirrel.Sqlizer, error) {
	conditions := make([]squirrel.Sqlizer, 0, 8)

	// Apply filters
	if !filter.IncludeDeleted {
		conditions = append(conditions, squirrel.Eq{"deletion_mark": false})
	}

	if filter.Search != "" {
		// M5: 1С-style fuzzy search — split by spaces, AND between tokens, OR between searchable columns
		if cond := r.searchCondition(ctx, filter.Search); cond != nil {
			conditions = append(conditions, cond)
		}
	}

	if len(filter.IDs) > 0 {
		conditions = append(conditions, squirrel.Eq{"id": filter.IDs})
	}

	if filter.ParentID != nil && r.hierarchical {
		conditions = append(conditions, squirrel.Eq{"parent_id": *filter.ParentID})
	}

	if filter.IsFolder != nil && r.hierarchyMeta.HierarchyType == entity.HierarchyGroupsAndItems {
		conditions = append(conditions, squirrel.Eq{"is_folder": *filter.IsFolder})
	}

	// Apply RLS DataScope conditions
	if filter.DataScope != nil && len(r.rlsDimensions) > 0 {
		rlsConditions := readpolicy.ApplyConditions(filter.DataScope, r.entityName, r.rlsDimensions)
		conditions = append(conditions, rlsConditions...)
	}

	// Apply advanced filters — extract __search pseudo-field first (M5)
	advFilters := filter.AdvancedFilters
	if searchQuery, remaining := filterPkg.ExtractSearchQuery(advFilters); searchQuery != "" {
		// __search from AdvancedFilters is applied only if f.Search was empty
		// to prevent duplicate conditions when both are present
		if filter.Search == "" {
			if cond := r.searchCondition(ctx, searchQuery); cond != nil {
				conditions = append(conditions, cond)
			}
		}
		advFilters = remaining
	}

	advConditions, err := r.buildAdvancedFilterConditions(advFilters)
	if err != nil {
		return nil, err
	}
	conditions = append(conditions, advConditions...)

	return conditions, nil
}

// GetByID retrieves entity by ID.
func (r *BaseCatalogRepo[T]) GetByID(ctx context.Context, entityID id.ID) (T, error) {
	entity := r.newFn()

	q := r.BaseSelect(ctx).
		Where(squirrel.Eq{"id": entityID}).
		Limit(1)

	sql, args, err := q.ToSql()
	if err != nil {
		return entity, fmt.Errorf("build query: %w", err)
	}

	querier := r.GetTxManager(ctx).GetQuerier(ctx)
	if err := postgres.ReadModel(ctx, querier, r.tableName, entity, sql, args...); err != nil {
		if pgxscan.NotFound(err) {
			return entity, apperror.NewNotFound(r.tableName, entityID.String())
		}
		return entity, fmt.Errorf("get by id: %w", err)
	}

	return entity, nil
}

// GetByCode retrieves entity by code.
func (r *BaseCatalogRepo[T]) GetByCode(ctx context.Context, code string) (T, error) {
	return r.getByCode(ctx, id.Nil(), code)
}

func (r *BaseCatalogRepo[T]) GetByOwnerCode(ctx context.Context, owner id.ID, code string) (T, error) {
	return r.getByCode(ctx, owner, code)
}

func (r *BaseCatalogRepo[T]) getByCode(ctx context.Context, owner id.ID, code string) (T, error) {
	entity := r.newFn()
	q, err := r.byCode(r.BaseSelect(ctx), owner, code)
	if err != nil {
		return entity, err
	}

	sql, args, err := q.ToSql()
	if err != nil {
		return entity, fmt.Errorf("build query: %w", err)
	}

	querier := r.GetTxManager(ctx).GetQuerier(ctx)
	if err := postgres.ReadModel(ctx, querier, r.tableName, entity, sql, args...); err != nil {
		if pgxscan.NotFound(err) {
			return entity, apperror.NewNotFound(r.tableName, code)
		}
		return entity, fmt.Errorf("get by code: %w", err)
	}

	return entity, nil
}

// List retrieves entities with cursor-based (keyset) pagination.
func (r *BaseCatalogRepo[T]) List(ctx context.Context, f domain.ListFilter) (domain.CursorListResult[T], error) {
	var result domain.CursorListResult[T]

	// Parse sort spec
	spec, err := keyset.ParseOrderBy(f.OrderBy, "name", "ASC", r.orderCols)
	if err != nil {
		return result, err
	}

	spec, err = postgres.ResolveSortSpec(ctx, r.GetTxManager(ctx).GetQuerier(ctx), r.tableName, spec)
	if err != nil {
		return result, err
	}

	// Build WHERE conditions
	conditions, err := r.buildWhereConditions(ctx, f)
	if err != nil {
		return result, err
	}

	querier := r.GetTxManager(ctx).GetQuerier(ctx)
	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}

	// Dispatch based on cursor direction
	if f.CursorReq != nil {
		switch f.CursorReq.Direction {
		case cursor.DirAround:
			return r.listAround(ctx, f, spec, conditions, limit)
		case cursor.DirAfter:
			return r.listForward(ctx, spec, conditions, f.CursorReq.Token, limit, true)
		case cursor.DirBefore:
			return r.listBackward(ctx, spec, conditions, f.CursorReq.Token, limit)
		}
	}

	// First page (no cursor) — count total (unless skipped) + forward from start
	if !f.SkipCount {
		countQ := r.Builder().Select("COUNT(*)").From(r.tableName)
		for _, cond := range conditions {
			countQ = countQ.Where(cond)
		}
		countSQL, countArgs, err := countQ.ToSql()
		if err != nil {
			return result, fmt.Errorf("build count: %w", err)
		}
		var total int64
		if err := querier.QueryRow(ctx, countSQL, countArgs...).Scan(&total); err != nil {
			return result, fmt.Errorf("count: %w", err)
		}
		result.TotalCount = &total
	}

	// Fetch limit+1 rows to detect hasMore
	q := r.Builder().Select(r.selectCols...).From(r.tableName)
	for _, cond := range conditions {
		q = q.Where(cond)
	}
	q = q.Column(spec.Field + "::text AS __cursor_sort").OrderBy(spec.OrderByClause()).Limit(uint64(limit + 1))

	sql, args, err := q.ToSql()
	if err != nil {
		return result, fmt.Errorf("build query: %w", err)
	}
	var pageCursors map[id.ID]string
	result.Items, pageCursors, err = postgres.ScanCursorPage(ctx, querier, r.tableName, r.newFn, spec, sql, args...)
	if err != nil {
		return result, fmt.Errorf("list: %w", err)
	}

	// Trim extra row and set hasMore
	if len(result.Items) > limit {
		result.Items = result.Items[:limit]
		result.HasMore = true
	}
	result.HasPrev = false // first page

	// Build cursors
	if len(result.Items) > 0 {
		if err := postgres.ApplyPageCursors(&result, pageCursors); err != nil {
			return result, err
		}
	}

	return result, nil
}

// listForward fetches items after a cursor (scroll down).
func (r *BaseCatalogRepo[T]) listForward(ctx context.Context, spec keyset.SortSpec, conditions []squirrel.Sqlizer, token string, limit int, setPrev bool) (domain.CursorListResult[T], error) {
	var result domain.CursorListResult[T]

	values, err := keyset.DecodeCursor(token, spec)
	if err != nil {
		return result, err
	}

	q := r.Builder().Select(r.selectCols...).From(r.tableName)
	for _, cond := range conditions {
		q = q.Where(cond)
	}
	q = q.Where(keyset.TupleCondition(spec, values, true))
	q = q.Column(spec.Field + "::text AS __cursor_sort").OrderBy(spec.OrderByClause()).Limit(uint64(limit + 1))

	sql, args, err := q.ToSql()
	if err != nil {
		return result, fmt.Errorf("build forward query: %w", err)
	}

	querier := r.GetTxManager(ctx).GetQuerier(ctx)
	var pageCursors map[id.ID]string
	result.Items, pageCursors, err = postgres.ScanCursorPage(ctx, querier, r.tableName, r.newFn, spec, sql, args...)
	if err != nil {
		return result, fmt.Errorf("list forward: %w", err)
	}

	if len(result.Items) > limit {
		result.Items = result.Items[:limit]
		result.HasMore = true
	}
	result.HasPrev = setPrev

	if len(result.Items) > 0 {
		if err := postgres.ApplyPageCursors(&result, pageCursors); err != nil {
			return result, err
		}
	}
	return result, nil
}

// listBackward fetches items before a cursor (scroll up).
func (r *BaseCatalogRepo[T]) listBackward(ctx context.Context, spec keyset.SortSpec, conditions []squirrel.Sqlizer, token string, limit int) (domain.CursorListResult[T], error) {
	var result domain.CursorListResult[T]

	values, err := keyset.DecodeCursor(token, spec)
	if err != nil {
		return result, err
	}

	// Fetch in inverted order, then reverse
	q := r.Builder().Select(r.selectCols...).From(r.tableName)
	for _, cond := range conditions {
		q = q.Where(cond)
	}
	q = q.Where(keyset.TupleCondition(spec, values, false))
	q = q.Column(spec.Field + "::text AS __cursor_sort").OrderBy(spec.InvertedOrderByClause()).Limit(uint64(limit + 1))

	sql, args, err := q.ToSql()
	if err != nil {
		return result, fmt.Errorf("build backward query: %w", err)
	}

	querier := r.GetTxManager(ctx).GetQuerier(ctx)
	var pageCursors map[id.ID]string
	result.Items, pageCursors, err = postgres.ScanCursorPage(ctx, querier, r.tableName, r.newFn, spec, sql, args...)
	if err != nil {
		return result, fmt.Errorf("list backward: %w", err)
	}

	if len(result.Items) > limit {
		result.Items = result.Items[:limit]
		result.HasPrev = true
	}
	result.HasMore = true // we came from a cursor, so there are items after

	// Reverse to restore original sort order
	reverseSlice(result.Items)

	if len(result.Items) > 0 {
		if err := postgres.ApplyPageCursors(&result, pageCursors); err != nil {
			return result, err
		}
	}
	return result, nil
}

// listAround fetches items around a target ID (teleportation / "show in list").
func (r *BaseCatalogRepo[T]) listAround(ctx context.Context, f domain.ListFilter, spec keyset.SortSpec, conditions []squirrel.Sqlizer, limit int) (domain.CursorListResult[T], error) {
	var result domain.CursorListResult[T]
	half := max(limit/2, 1)

	targetID, err := id.Parse(f.CursorReq.TargetID)
	if err != nil {
		return result, apperror.NewValidation("invalid around target ID")
	}

	// 1. Get sort value of target row
	querier := r.GetTxManager(ctx).GetQuerier(ctx)
	var sortValue *string
	lookup := r.Builder().Select(spec.Field + "::text").From(r.tableName).Where(squirrel.Eq{"id": targetID})
	for _, condition := range conditions {
		lookup = lookup.Where(condition)
	}
	lookupSQL, lookupArgs, err := lookup.ToSql()
	if err != nil {
		return result, err
	}
	if err := querier.QueryRow(ctx, lookupSQL, lookupArgs...).Scan(&sortValue); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return result, apperror.NewNotFound(r.tableName, targetID.String())
		}
		return result, fmt.Errorf("read around boundary: %w", err)
	}

	targetValues := []any{sortValue, targetID}

	// 2. Fetch rows BEFORE target (including target) — inverted order
	qBefore := r.Builder().Select(r.selectCols...).From(r.tableName)
	for _, cond := range conditions {
		qBefore = qBefore.Where(cond)
	}
	// >= target in inverted direction means <= in original, so we use TupleCondition(forward=false) which gives inverted op
	// Actually for "around", we need target itself + rows before it.
	// In original order (e.g. name ASC, id ASC), "before target" means (name, id) < (targetName, targetID).
	// We fetch these in inverted order (name DESC, id DESC) with no cursor condition + (name, id) >= (targetName, targetID) inverted...
	// Simpler approach: fetch rows <= target in inverted order
	qBefore = qBefore.Where(keyset.TupleConditionInclusive(spec, targetValues, false))
	qBefore = qBefore.Column(spec.Field + "::text AS __cursor_sort").OrderBy(spec.InvertedOrderByClause()).Limit(uint64(half + 1))

	sqlBefore, argsBefore, err := qBefore.ToSql()
	if err != nil {
		return result, fmt.Errorf("build around-before query: %w", err)
	}
	beforeItems, pageCursors, err := postgres.ScanCursorPage(ctx, querier, r.tableName, r.newFn, spec, sqlBefore, argsBefore...)
	if err != nil {
		return result, fmt.Errorf("around before: %w", err)
	}

	hasPrev := false
	if len(beforeItems) > half {
		beforeItems = beforeItems[:half]
		hasPrev = true
	}
	reverseSlice(beforeItems)

	// 3. Fetch rows AFTER target (exclusive)
	qAfter := r.Builder().Select(r.selectCols...).From(r.tableName)
	for _, cond := range conditions {
		qAfter = qAfter.Where(cond)
	}
	qAfter = qAfter.Where(keyset.TupleCondition(spec, targetValues, true))
	qAfter = qAfter.Column(spec.Field + "::text AS __cursor_sort").OrderBy(spec.OrderByClause()).Limit(uint64(half + 1))

	sqlAfter, argsAfter, err := qAfter.ToSql()
	if err != nil {
		return result, fmt.Errorf("build around-after query: %w", err)
	}
	afterItems, afterCursors, err := postgres.ScanCursorPage(ctx, querier, r.tableName, r.newFn, spec, sqlAfter, argsAfter...)
	if err != nil {
		return result, fmt.Errorf("around after: %w", err)
	}

	for uid, token := range afterCursors {
		pageCursors[uid] = token
	}
	hasMore := false
	if len(afterItems) > half {
		afterItems = afterItems[:half]
		hasMore = true
	}

	// 4. Merge: before (includes target) + after
	result.Items = make([]T, 0, len(beforeItems)+len(afterItems))
	result.Items = append(result.Items, beforeItems...)

	// targetIndex = last index of beforeItems (target is the last item fetched in before-set)
	targetIdx := len(beforeItems) - 1
	if targetIdx >= 0 {
		result.TargetIndex = &targetIdx
	}

	result.Items = append(result.Items, afterItems...)
	result.HasPrev = hasPrev
	result.HasMore = hasMore

	if len(result.Items) > 0 {
		if err := postgres.ApplyPageCursors(&result, pageCursors); err != nil {
			return result, err
		}
	}

	return result, nil
}

func reverseSlice[T any](s []T) {
	for i, j := 0, len(s)-1; i < j; i, j = i+1, j-1 {
		s[i], s[j] = s[j], s[i]
	}
}

// buildAdvancedFilterConditions builds conditions from advanced filters.
// Delegates to the shared filter.BuildConditions engine and handles nested reference fields.
func (r *BaseCatalogRepo[T]) buildAdvancedFilterConditions(filters []filterPkg.Item) ([]squirrel.Sqlizer, error) {
	if len(filters) == 0 {
		return nil, nil
	}

	conditions := make([]squirrel.Sqlizer, 0, len(filters))
	baseFilters := make([]filterPkg.Item, 0, len(filters))

	for _, item := range filters {
		if r.owned && item.Field == "ownerId" {
			item.Field = "owner_id"
		}
		if strings.Contains(item.Field, ".") {
			parts := strings.SplitN(item.Field, ".", 2)
			prefix, subfield := parts[0], parts[1]

			if ref, ok := r.referenceFields[prefix]; ok {
				cond, err := pgfilter.BuildReferenceFieldCondition(item, r.tableName, ref, subfield)
				if err != nil {
					return nil, err
				}
				conditions = append(conditions, cond)
			} else {
				return nil, apperror.NewValidation("invalid related filter field").WithDetail("field", item.Field)
			}
		} else if r.extensions.Has(item.Field) {
			cond, err := r.extensions.FilterCondition(item)
			if err != nil {
				return nil, err
			}
			conditions = append(conditions, cond)
		} else {
			baseFilters = append(baseFilters, item)
		}
	}

	if len(baseFilters) > 0 {
		advConditions, err := pgfilter.BuildConditions(baseFilters, r.filterFields, r.tableName)
		if err != nil {
			return nil, err
		}
		conditions = append(conditions, advConditions...)
	}

	return conditions, nil
}

// Exists checks if entity exists.
func (r *BaseCatalogRepo[T]) Exists(ctx context.Context, entityID id.ID) (bool, error) {
	q := r.Builder().
		Select("1").
		From(r.tableName).
		Where(squirrel.Eq{"id": entityID}).
		Limit(1)

	sql, args, err := q.ToSql()
	if err != nil {
		return false, fmt.Errorf("build query: %w", err)
	}

	querier := r.GetTxManager(ctx).GetQuerier(ctx)
	var exists int
	err = querier.QueryRow(ctx, sql, args...).Scan(&exists)
	if err == pgx.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("exists: %w", err)
	}

	return true, nil
}

// ExistsByCode checks if entity with given code exists.
func (r *BaseCatalogRepo[T]) ExistsByCode(ctx context.Context, code string) (bool, error) {
	return r.existsByCode(ctx, id.Nil(), code)
}

func (r *BaseCatalogRepo[T]) ExistsByOwnerCode(ctx context.Context, owner id.ID, code string) (bool, error) {
	return r.existsByCode(ctx, owner, code)
}

func (r *BaseCatalogRepo[T]) existsByCode(ctx context.Context, owner id.ID, code string) (bool, error) {
	q, err := r.byCode(r.Builder().Select("1").From(r.tableName), owner, code)
	if err != nil {
		return false, err
	}

	sql, args, err := q.ToSql()
	if err != nil {
		return false, fmt.Errorf("build query: %w", err)
	}

	querier := r.GetTxManager(ctx).GetQuerier(ctx)
	var exists int
	err = querier.QueryRow(ctx, sql, args...).Scan(&exists)
	if err == pgx.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("exists by code: %w", err)
	}

	return true, nil
}

func (r *BaseCatalogRepo[T]) byCode(q squirrel.SelectBuilder, owner id.ID, code string) (squirrel.SelectBuilder, error) {
	if r.owned {
		if id.IsNil(owner) {
			return q, apperror.NewValidation("Код неоднозначен без владельца").WithDetail("field", "ownerId")
		}
		q = q.Where(squirrel.Eq{"owner_id": owner})
	}
	return q.Where(squirrel.Eq{"code": code, "deletion_mark": false}).Limit(1), nil
}

// Delete performs physical removal from the database.
func (r *BaseCatalogRepo[T]) Delete(ctx context.Context, entityID id.ID) error {
	q := r.Builder().
		Delete(r.tableName).
		Where(squirrel.Eq{"id": entityID})

	sql, args, err := q.ToSql()
	if err != nil {
		return fmt.Errorf("build delete: %w", err)
	}

	result, err := r.GetTxManager(ctx).GetQuerier(ctx).Exec(ctx, sql, args...)
	if err != nil {
		// Check for foreign key violation (23503)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return apperror.NewConflict("Объект используется в других документах. Удаление невозможно.").
				WithDetail("entity", r.tableName).
				WithDetail("id", entityID.String()).
				WithCause(err)
		}
		return fmt.Errorf("execute delete %s: %w", r.tableName, err)
	}

	if result.RowsAffected() == 0 {
		return apperror.NewNotFound(r.tableName, entityID.String())
	}

	return nil
}

// SetDeletionMark sets or clears the deletion mark (soft delete).
func (r *BaseCatalogRepo[T]) SetDeletionMark(ctx context.Context, entityID id.ID, marked bool) error {
	if !r.hierarchical {
		return r.setDeletionMark(ctx, entityID, marked)
	}
	// A writer assigning this row as a parent checks the mark under the same
	// lock (requireLiveParent), so marking waits for it and vice versa.
	return r.GetTxManager(ctx).RunInTransaction(ctx, func(ctx context.Context) error {
		if err := r.LockHierarchy(ctx); err != nil {
			return err
		}
		return r.setDeletionMark(ctx, entityID, marked)
	})
}

func (r *BaseCatalogRepo[T]) setDeletionMark(ctx context.Context, entityID id.ID, marked bool) error {
	q := r.Builder().
		Update(r.tableName).
		Set("deletion_mark", marked).
		Set("version", squirrel.Expr("version + 1")).
		Where(squirrel.Eq{"id": entityID})

	sql, args, err := q.ToSql()
	if err != nil {
		return fmt.Errorf("build set deletion mark: %w", err)
	}

	result, err := r.GetTxManager(ctx).GetQuerier(ctx).Exec(ctx, sql, args...)
	if err != nil {
		if !marked && postgres.UniqueViolationOn(err, "code") {
			return duplicateCode(err)
		}
		return fmt.Errorf("execute set deletion mark: %w", err)
	}

	if result.RowsAffected() == 0 {
		return apperror.NewNotFound(r.tableName, entityID.String())
	}

	return nil
}

// GetTree retrieves hierarchical structure using recursive CTE.
// Returns error if the catalog is not hierarchical.
func (r *BaseCatalogRepo[T]) GetTree(ctx context.Context, rootID *id.ID) ([]T, error) {
	return r.readTree(ctx, rootID, false)
}

func (r *BaseCatalogRepo[T]) readTree(ctx context.Context, rootID *id.ID, includeDeleted bool) ([]T, error) {
	if !r.hierarchical {
		return nil, fmt.Errorf("GetTree is not supported for non-hierarchical catalogs")
	}
	if rootID == nil {
		if err := r.validateHierarchyGraph(ctx); err != nil {
			return nil, err
		}
	}

	var items []T

	rootCond, rootArgs := r.rootCondition(rootID)
	args := rootArgs

	cteCols := strings.Join(r.treeSelectCols(), ", ")
	childCols := "c." + strings.Join(r.treeSelectCols(), ", c.")
	rootVisible, childVisible := " AND deletion_mark = false", "c.deletion_mark = false AND "
	if includeDeleted {
		rootVisible, childVisible = "", ""
	}
	cteSQL := fmt.Sprintf(`
		WITH RECURSIVE tree AS (
			SELECT %s, 0 as level, ARRAY[id] AS visited, false AS cycle
			FROM %s
			WHERE %s%s
			
			UNION ALL
			
			SELECT %s, t.level + 1, t.visited || c.id, c.id = ANY(t.visited)
			FROM %s c
			INNER JOIN tree t ON c.parent_id = t.id
			WHERE %sNOT t.cycle
		)
		SELECT %s FROM tree
		ORDER BY level, name
	`, cteCols, r.tableName, rootCond, rootVisible, childCols, r.tableName, childVisible, strings.Join(r.selectCols, ", "))

	querier := r.GetTxManager(ctx).GetQuerier(ctx)
	if err := postgres.ReadModel(ctx, querier, r.tableName, &items, cteSQL, args...); err != nil {
		return nil, fmt.Errorf("get tree: %w", err)
	}

	seen := make(map[id.ID]struct{}, len(items))
	for _, item := range items {
		identified, ok := any(item).(interface{ GetID() id.ID })
		if !ok {
			return nil, fmt.Errorf("hierarchical model has no identity")
		}
		uid := identified.GetID()
		if _, duplicate := seen[uid]; duplicate {
			return nil, apperror.NewValidation("catalog hierarchy contains a cycle")
		}
		seen[uid] = struct{}{}
	}
	return items, nil
}

// GetPath retrieves path from root to entity.
// Returns error if the catalog is not hierarchical.
func (r *BaseCatalogRepo[T]) GetPath(ctx context.Context, entityID id.ID) ([]T, error) {
	if !r.hierarchical {
		return nil, fmt.Errorf("GetPath is not supported for non-hierarchical catalogs")
	}

	var items []T

	args := []any{entityID}

	cteCols := strings.Join(r.pathSelectCols(), ", ")
	childCols := "c." + strings.Join(r.pathSelectCols(), ", c.")
	cteSQL := fmt.Sprintf(`
		WITH RECURSIVE path AS (
			SELECT %s, 0 as level, ARRAY[id] AS visited, false AS cycle
			FROM %s
			WHERE id = $1
			
			UNION ALL
			
			SELECT %s, p.level + 1, p.visited || c.id, c.id = ANY(p.visited)
			FROM %s c
			INNER JOIN path p ON c.id = p.parent_id
 WHERE NOT p.cycle
		)
		SELECT %s FROM path
		ORDER BY level DESC
	`, cteCols, r.tableName, childCols, r.tableName, strings.Join(r.selectCols, ", "))

	querier := r.GetTxManager(ctx).GetQuerier(ctx)
	if err := postgres.ReadModel(ctx, querier, r.tableName, &items, cteSQL, args...); err != nil {
		return nil, fmt.Errorf("get path: %w", err)
	}

	seen := make(map[id.ID]struct{}, len(items))
	for _, item := range items {
		identified, ok := any(item).(interface{ GetID() id.ID })
		if !ok {
			return nil, fmt.Errorf("hierarchical model has no identity")
		}
		uid := identified.GetID()
		if _, duplicate := seen[uid]; duplicate {
			return nil, apperror.NewValidation("catalog hierarchy contains a cycle")
		}
		seen[uid] = struct{}{}
	}
	return items, nil
}

// FindOne executes a SELECT query and returns a single entity.
func (r *BaseCatalogRepo[T]) FindOne(ctx context.Context, q squirrel.SelectBuilder) (T, error) {
	entity := r.newFn()

	sql, args, err := q.ToSql()
	if err != nil {
		return entity, fmt.Errorf("build query: %w", err)
	}

	querier := r.GetTxManager(ctx).GetQuerier(ctx)
	if err := postgres.ReadModel(ctx, querier, r.tableName, entity, sql, args...); err != nil {
		if pgxscan.NotFound(err) {
			return entity, apperror.NewNotFound(r.tableName, "matching query")
		}
		return entity, fmt.Errorf("find one: %w", err)
	}

	return entity, nil
}

// Helper methods

func (r *BaseCatalogRepo[T]) rootCondition(rootID *id.ID) (string, []any) {
	if rootID == nil {
		return "parent_id IS NULL", nil
	}
	return "parent_id = $1", []any{*rootID}
}

func (r *BaseCatalogRepo[T]) treeSelectCols() []string {
	cols := make([]string, 0, len(r.selectCols)+2)
	cols = append(cols, "id", "parent_id", "deletion_mark")
	cols = append(cols, r.selectCols...)
	return uniqueCols(cols)
}

func (r *BaseCatalogRepo[T]) pathSelectCols() []string {
	cols := make([]string, 0, len(r.selectCols)+2)
	cols = append(cols, "id", "parent_id")
	cols = append(cols, r.selectCols...)
	return uniqueCols(cols)
}

func uniqueCols(cols []string) []string {
	seen := make(map[string]struct{}, len(cols))
	out := make([]string, 0, len(cols))
	for _, col := range cols {
		if _, ok := seen[col]; ok {
			continue
		}
		seen[col] = struct{}{}
		out = append(out, col)
	}
	return out
}
