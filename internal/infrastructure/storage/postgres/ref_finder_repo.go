package postgres

import (
	"context"
	"fmt"
	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
	"github.com/alex-bogatiuk/metapus/internal/domain/settings"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// RefFinderRepo scans all registered entity tables for references to a given object.
// Uses metadata.Registry to discover TypedRef and FK reference fields,
// then queries each relevant table dynamically.
//
// Analogous to 1C's "Найти ссылки на объект" processing.
type RefFinderRepo struct {
	registry    *metadata.Registry
	information []*information.Schema
	settings    []settings.DeclaredGroup
}

// NewRefFinderRepo creates a new RefFinderRepo. The information registers,
// if given, are counted by RegisterReferences.
func NewRefFinderRepo(registry *metadata.Registry, registers ...information.Declared) *RefFinderRepo {
	schemas := make([]*information.Schema, 0, len(registers))
	for _, register := range registers {
		schemas = append(schemas, register.Schema())
	}
	return &RefFinderRepo{registry: registry, information: schemas}
}

// WithSettings makes RegisterReferences count the settings of the given groups too.
func (r *RefFinderRepo) WithSettings(groups ...settings.DeclaredGroup) *RefFinderRepo {
	r.settings = groups
	return r
}

// RegisterReferences counts, per field, the records of information registers
// and the settings that refer to the target. Fields referring to another entity with
// the target's table count too, as in the deletion plan.
func (r *RefFinderRepo) RegisterReferences(ctx context.Context, req domain.FindReferencesRequest) ([]domain.RegisterReference, error) {
	var target metadata.EntityDef
	for _, def := range r.registry.List() {
		if def.Name == req.EntityName {
			target = def
			break
		}
	}
	table := deriveTableName(target)
	if table == "" {
		return nil, nil
	}
	var found []domain.RegisterReference
	querier := MustGetTxManager(ctx).GetQuerier(ctx)
	for _, register := range r.information {
		for _, field := range slices.Concat(register.Dimensions, register.Resources) {
			column, typed := registerReferenceColumn(r.registry, field, target)
			if column == "" {
				continue
			}
			var count int64
			query := fmt.Sprintf("SELECT count(*) FROM %s WHERE %s = $1", pgx.Identifier{register.Table}.Sanitize(), pgx.Identifier{column}.Sanitize())
			args := []any{req.EntityID}
			if typed {
				query += " AND " + pgx.Identifier{field.Column + "_type"}.Sanitize() + " = $2"
				args = append(args, target.Name)
			}
			if err := querier.QueryRow(ctx, query, args...).Scan(&count); err != nil {
				return nil, fmt.Errorf("count references in %s: %w", register.Table, err)
			}
			if count > 0 {
				found = append(found, domain.RegisterReference{RegisterKey: register.Key, RegisterLabel: register.Label,
					Field: field.Column, FieldLabel: field.Label, Count: count})
			}
		}
	}
	for _, ref := range settingReferences(r.registry, r.settings, target) {
		used, err := ref.used(ctx, req.EntityID)
		if err != nil {
			return nil, err
		}
		if used {
			found = append(found, domain.RegisterReference{RegisterKey: "settings:" + ref.group.Key, RegisterLabel: ref.source(),
				Field: ref.Field, FieldLabel: ref.Label, Count: 1})
		}
	}
	return found, nil
}

// refFieldSpec describes a field in a table that can reference other entities.
type refFieldSpec struct {
	tableName   string // SQL table name
	fieldName   string // JSON field name for display
	isTypedRef  bool   // true = TypedRef (<field>_type + <field>_id), false = FK (xxx_id)
	dbColumn    string // DB column name for FK references (e.g. "counterparty_id")
	isTablePart bool   // true when field lives in a lines table (PK = line_id, parent = document_id)
	lineTable   string
	isExtension bool // true when the table belongs to the owner and shares its id
	entityDef   metadata.EntityDef
}

// FindReferences searches all registered entity tables for references to the target.
func (r *RefFinderRepo) FindReferences(ctx context.Context, req domain.FindReferencesRequest) ([]domain.FoundReference, error) {
	specs := r.buildRefSpecs(req.EntityName)
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return nil, apperror.NewForbidden("authorized reference reader is unavailable")
	}
	visibleSpecs := make([]refFieldSpec, 0, len(specs))
	for _, spec := range specs {
		if _, err := reads.Require(ctx, spec.entityDef.Key); err != nil {
			if apperror.GetHTTPStatus(err) == http.StatusForbidden {
				continue
			}
			return nil, err
		}
		if policy := security.GetFieldPolicy(ctx, spec.entityDef.Key, "read"); policy != nil {
			fields := []string{spec.dbColumn}

			allowed := true
			for _, field := range fields {
				if part, _, found := strings.Cut(spec.fieldName, "."); found {
					allowed = allowed && policy.IsFieldAllowed(part) && policy.IsTablePartFieldAllowed(part, field)
				} else {
					allowed = allowed && policy.IsFieldAllowed(field)
				}
			}
			if !allowed {
				continue
			}
		}
		visibleSpecs = append(visibleSpecs, spec)
	}
	specs = visibleSpecs
	if len(specs) == 0 {
		return nil, nil
	}

	querier := MustGetTxManager(ctx).GetQuerier(ctx)
	resolver := NewRefResolverRepo(r.registry)
	results := make([]domain.FoundReference, 0, len(specs))
	resolveReqs := make([]domain.RefResolveRequest, 0, len(specs))

	b := &pgx.Batch{}
	for _, spec := range specs {
		sql, args := r.buildFindQuery(spec, req)
		b.Queue(sql, args...)
	}

	br := querier.SendBatch(ctx, b)
	defer func() {
		_ = br.Close()
	}()

	for i := range specs {
		spec := specs[i]
		rows, err := br.Query()
		if err != nil {
			return nil, fmt.Errorf("find references in %s: %w", spec.tableName, err)
		}

		for rows.Next() {
			var sourceID id.ID
			if err := rows.Scan(&sourceID); err != nil {
				rows.Close()
				return nil, fmt.Errorf("find references in %s: %w", spec.tableName, err)
			}
			ref := domain.FoundReference{
				SourceEntityName: spec.entityDef.Name,
				SourceEntityType: string(spec.entityDef.Type),
				SourceField:      spec.fieldName,
				SourceID:         sourceID,
			}
			results = append(results, ref)
			resolveReqs = append(resolveReqs, domain.RefResolveRequest{RefType: spec.entityDef.Name, RefID: sourceID})
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("find references in %s: %w", spec.tableName, err)
		}
	}

	if err := br.Close(); err != nil {
		return nil, err
	}
	if len(resolveReqs) == 0 {
		return results, nil
	}
	// Marked objects still reference the target and block its deletion, so
	// they are listed too, flagged by their deletion mark.
	resolved, err := resolver.ResolveRefsWithDeletionMarked(ctx, resolveReqs)
	if err != nil {
		return nil, err
	}
	presentations := make(map[domain.RefResolveRequest]domain.RefResolveResult, len(resolved))
	for _, row := range resolved {
		presentations[domain.RefResolveRequest{RefType: row.RefType, RefID: row.RefID}] = row
	}
	allowed := make([]domain.FoundReference, 0, len(results))
	for _, row := range results {
		if source, ok := presentations[domain.RefResolveRequest{RefType: row.SourceEntityName, RefID: row.SourceID}]; ok {
			row.Presentation = source.Presentation
			row.DeletionMark = source.DeletionMark
			row.Posted = source.Posted
			allowed = append(allowed, row)
		}
	}
	results = allowed

	return results, nil
}

// CountReferences returns total count of references (fast path for delete check).
func (r *RefFinderRepo) CountReferences(ctx context.Context, req domain.FindReferencesRequest) (_ int, retErr error) {
	specs := r.buildRefSpecs(req.EntityName)
	if len(specs) == 0 {
		return 0, nil
	}

	querier := MustGetTxManager(ctx).GetQuerier(ctx)
	var total int

	// Batch counts
	b := &pgx.Batch{}
	for _, spec := range specs {
		sql, args := r.buildCountQuery(spec, req)
		b.Queue(sql, args...)
	}

	br := querier.SendBatch(ctx, b)
	defer func() {
		if cErr := br.Close(); cErr != nil && retErr == nil {
			retErr = cErr
		}
	}()

	// A failed count must not let a referenced object be deleted.
	for _, spec := range specs {
		var count int
		if err := br.QueryRow().Scan(&count); err != nil {
			return 0, fmt.Errorf("count references in %s: %w", spec.tableName, err)
		}
		total += count
	}

	return total, nil
}

// CountReferencesBatch returns counts of references for multiple objects of the same entity type.
func (r *RefFinderRepo) CountReferencesBatch(ctx context.Context, targetEntityName string, targetIDs []id.ID) (_ map[id.ID]int, retErr error) {
	result := make(map[id.ID]int)
	if len(targetIDs) == 0 {
		return result, nil
	}
	specs := r.buildRefSpecs(targetEntityName)
	if len(specs) == 0 {
		return result, nil
	}

	querier := MustGetTxManager(ctx).GetQuerier(ctx)
	b := &pgx.Batch{}

	for _, spec := range specs {
		var sql, countExpr, groupCol string
		if spec.isTypedRef {
			groupCol = spec.dbColumn + "_id"
			if spec.isTablePart {
				countExpr = "COUNT(DISTINCT document_id)"
			} else {
				countExpr = "COUNT(*)"
			}
			sql = fmt.Sprintf(`SELECT %s, %s FROM %s WHERE %s_type = $1 AND %s = ANY($2) GROUP BY %s`, groupCol, countExpr, spec.from(), spec.dbColumn, groupCol, groupCol)
			b.Queue(sql, targetEntityName, targetIDs)
		} else {
			groupCol = spec.dbColumn
			if spec.isTablePart {
				countExpr = "COUNT(DISTINCT document_id)"
			} else {
				countExpr = "COUNT(*)"
			}
			sql = fmt.Sprintf(`SELECT %s, %s FROM %s WHERE %s = ANY($1) GROUP BY %s`, groupCol, countExpr, spec.tableName, groupCol, groupCol)
			b.Queue(sql, targetIDs)
		}
	}

	br := querier.SendBatch(ctx, b)
	defer func() {
		if cErr := br.Close(); cErr != nil && retErr == nil {
			retErr = cErr
		}
	}()

	for _, spec := range specs {
		rows, err := br.Query()
		if err != nil {
			return nil, fmt.Errorf("count references in %s: %w", spec.tableName, err)
		}
		for rows.Next() {
			var targetID id.ID
			var count int
			if err := rows.Scan(&targetID, &count); err != nil {
				rows.Close()
				return nil, fmt.Errorf("count references in %s: %w", spec.tableName, err)
			}
			result[targetID] += count
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("count references in %s: %w", spec.tableName, err)
		}
	}

	return result, nil
}

// buildRefSpecs scans the metadata registry and builds specs for all fields
// that could reference the target entity type.
func (r *RefFinderRepo) buildRefSpecs(targetEntityName string) []refFieldSpec {
	specs := make([]refFieldSpec, 0, 16)

	for _, def := range r.registry.List() {
		tableName := deriveTableName(def)
		if tableName == "" {
			continue
		}

		for _, field := range def.Fields {
			// Within the target's main table only the hierarchy is scanned for self-references.
			if def.Name == targetEntityName && field.Extension == nil && field.Type != metadata.TypeTypedRef {
				if field.Type == metadata.TypeReference && field.ReferenceType == "parent" {
					specs = append(specs, refFieldSpec{
						tableName: tableName,
						fieldName: field.Name,
						dbColumn:  referenceColumn(field),
						entityDef: def,
					})
				}
				continue
			}
			if spec := r.fieldToSpec(field, tableName, "", def, targetEntityName); spec != nil {
				specs = append(specs, *spec)
			}
		}

		// Only declared SQL parts are scanned; derived collections have no table.
		for _, tp := range def.TableParts {
			if tp.SQLTable == "" {
				continue
			}
			for _, col := range tp.Columns {
				if def.Name == targetEntityName && col.Type != metadata.TypeTypedRef {
					continue
				}
				if spec := r.fieldToSpec(col, tp.SQLTable, tp.Name+".", def, targetEntityName); spec != nil {
					spec.isTablePart = true
					specs = append(specs, *spec)
				}
			}
		}
	}

	return specs
}

// fieldToSpec checks if a field can reference the target entity and returns a spec.
func (r *RefFinderRepo) fieldToSpec(
	field metadata.FieldDef,
	tableName, fieldPrefix string,
	entityDef metadata.EntityDef,
	targetEntityName string,
) *refFieldSpec {
	switch field.Type {
	case metadata.TypeTypedRef:
		if !slices.Contains(field.AllowedRefTypes, targetEntityName) {
			return nil
		}
		spec := &refFieldSpec{
			tableName:  tableName,
			fieldName:  fieldPrefix + field.Name,
			isTypedRef: true, dbColumn: field.DBColumn,
			entityDef: entityDef,
		}
		if ext := field.Extension; ext != nil {
			spec.tableName, spec.dbColumn = ext.Table, ext.Column
			if fieldPrefix == "" {
				spec.isExtension = true
			} else {
				spec.lineTable = tableName
			}
		}
		return spec
	case metadata.TypeReference:
		// FK reference — check if the reference type matches target
		if field.ReferenceType != "" && r.refTypeMatchesEntity(field.ReferenceType, targetEntityName) {
			spec := &refFieldSpec{tableName: tableName, fieldName: fieldPrefix + field.Name, entityDef: entityDef}
			if ext := field.Extension; ext != nil {
				spec.tableName, spec.dbColumn, spec.isExtension = ext.Table, ext.Column, true
			} else {
				spec.dbColumn = referenceColumn(field)
			}
			return spec
		}
	}

	return nil
}

// refTypeMatchesEntity checks if a reference type maps to the target entity name.
// Handles both single-word ("merchant" ↔ "Merchant" via EqualFold) and
// multi-word ("crypto_invoice" ↔ "CryptoInvoice" via registry Key→Name lookup).
func (r *RefFinderRepo) refTypeMatchesEntity(refType, targetEntityName string) bool {
	if def, ok := r.registry.Get(refType); ok && def.Key == refType {
		return def.Name == targetEntityName
	}
	if name, ok := r.registry.GetEntityByRefType(refType); ok {
		return name == targetEntityName
	}
	return strings.EqualFold(refType, targetEntityName)
}

// from projects the document owner for fields stored by line ID.
func (spec refFieldSpec) from() string {
	if spec.lineTable == "" {
		return spec.tableName
	}
	return fmt.Sprintf("(SELECT ext.*, part.document_id FROM %s ext JOIN %s part USING(line_id)) refs", spec.tableName, spec.lineTable)
}

// buildFindQuery builds the SQL query for finding references to the target.
func (r *RefFinderRepo) buildFindQuery(spec refFieldSpec, req domain.FindReferencesRequest) (string, []any) {
	var sql string
	var args []any

	// For table parts (lines), the PK is line_id; we need the parent document_id.
	selectCol := "id"
	if spec.isTablePart {
		selectCol = "document_id"
	}

	if spec.isTypedRef {
		sql = fmt.Sprintf(
			`SELECT DISTINCT %s FROM %s WHERE %s_type = $1 AND %s_id = $2 LIMIT 100`,
			selectCol, spec.from(), spec.dbColumn, spec.dbColumn,
		)
		args = []any{req.EntityName, req.EntityID}
	} else {
		sql = fmt.Sprintf(
			`SELECT DISTINCT %s FROM %s WHERE %s = $1 LIMIT 100`,
			selectCol, spec.from(), spec.dbColumn,
		)
		args = []any{req.EntityID}
	}

	return sql, args
}

// buildCountQuery builds the SQL query for counting references to the target (fast path).
func (r *RefFinderRepo) buildCountQuery(spec refFieldSpec, req domain.FindReferencesRequest) (string, []any) {
	var sql string
	var args []any

	// For table parts, count distinct parent documents (not individual lines).
	countExpr := "COUNT(*)"
	if spec.isTablePart {
		countExpr = "COUNT(DISTINCT document_id)"
	}

	if spec.isTypedRef {
		sql = fmt.Sprintf(
			`SELECT %s FROM %s WHERE %s_type = $1 AND %s_id = $2`,
			countExpr, spec.from(), spec.dbColumn, spec.dbColumn,
		)
		args = []any{req.EntityName, req.EntityID}
	} else {
		sql = fmt.Sprintf(
			`SELECT %s FROM %s WHERE %s = $1`,
			countExpr, spec.from(), spec.dbColumn,
		)
		args = []any{req.EntityID}
	}

	return sql, args
}

// referenceColumn is the column of a reference field: the declared one, or
// the snake_case field name with an "_id" suffix.
func referenceColumn(field metadata.FieldDef) string {
	if field.DBColumn != "" {
		return field.DBColumn
	}
	column := toSnakeCase(field.Name)
	if !strings.HasSuffix(column, "_id") {
		column += "_id"
	}
	return column
}

// toSnakeCase converts camelCase field name to snake_case column name.
func toSnakeCase(s string) string {
	var result strings.Builder
	for i, r := range s {
		if i > 0 && r >= 'A' && r <= 'Z' {
			result.WriteByte('_')
		}
		result.WriteRune(r | 0x20) // lowercase
	}
	return result.String()
}

func registerReferenceColumn(reg *metadata.Registry, f information.Field, target metadata.EntityDef) (string, bool) {
	switch f.Type {
	case registers.FieldTypedRef:
		if slices.Contains(f.AllowedRefTypes, target.Name) {
			return f.Column + "_id", true
		}
	case registers.FieldRef:
		if ref, ok := referenceMetadata(reg, f.Ref); ok && deriveTableName(ref) == deriveTableName(target) {
			return f.Column, false
		}
	}
	return "", false
}
