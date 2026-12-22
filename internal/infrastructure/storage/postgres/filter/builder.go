// Package filter provides PostgreSQL query generation for domain filter criteria using squirrel.
package filter

import (
	"fmt"
	"strings"

	"github.com/Masterminds/squirrel"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/domain/filter"
)

// BuildSearchConditions generates AND-combined ILIKE conditions for fuzzy search (1С-style).
//
// Example: query="красн авто", searchCols=["name"] →
//
//	name ILIKE '%красн%' AND name ILIKE '%авто%'
//
// Each token (space-separated word) must match at least one of the searchCols (OR).
// Between tokens — AND (all tokens must be present).
// Works with pg_trgm GIN indexes for fast ILIKE on large tables.
func BuildSearchConditions(query string, searchCols []string) squirrel.Sqlizer {
	tokens := strings.Fields(query)
	if len(tokens) == 0 || len(searchCols) == 0 {
		return nil
	}

	ands := make(squirrel.And, 0, len(tokens))
	for _, token := range tokens {
		escaped := escapeLikePattern(token)
		pattern := "%" + escaped + "%"
		ors := make(squirrel.Or, 0, len(searchCols))
		for _, col := range searchCols {
			ors = append(ors, squirrel.ILike{col: pattern})
		}
		ands = append(ands, ors)
	}
	return ands
}

// escapeLikePattern escapes SQL LIKE special characters (%, _, \)
// so that user input is treated as literal text, not wildcards.
func escapeLikePattern(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}

// BuildSingleCondition compiles a standalone SDK predicate without a tenant context.
func BuildSingleCondition(item filter.ResolvedItem, sqlExpr string) (squirrel.Sqlizer, error) {
	return Builder{}.BuildSingleCondition(item, sqlExpr)
}

// BuildSingleCondition translates a single resolved filter Item into a squirrel.Sqlizer condition.
//
// sqlExpr is the fully resolved SQL expression for the field, e.g.:
//   - "base.merchant_id"            (direct column)
//   - "j1.name"                     (joined reference attribute)
func (b Builder) BuildSingleCondition(item filter.ResolvedItem, sqlExpr string) (squirrel.Sqlizer, error) {
	if item.Kind() == filter.TypedRefValue || item.Kind() == filter.RefTypeValue {
		return referenceCondition(item, sqlExpr), nil
	}
	val := item.Value()
	if item.Kind() == filter.DateValue && item.Operator() != filter.IsNull && item.Operator() != filter.IsNotNull {
		return b.calendarCondition(item, sqlExpr)
	}

	switch item.Operator() {
	case filter.Equal:
		return squirrel.Eq{sqlExpr: val}, nil
	case filter.NotEqual:
		return squirrel.Or{
			squirrel.NotEq{sqlExpr: val},
			squirrel.Eq{sqlExpr: nil},
		}, nil
	case filter.LessOrEqual:
		return squirrel.LtOrEq{sqlExpr: val}, nil
	case filter.GreaterOrEqual:
		return squirrel.GtOrEq{sqlExpr: val}, nil
	case filter.Less:
		return squirrel.Lt{sqlExpr: val}, nil
	case filter.Greater:
		return squirrel.Gt{sqlExpr: val}, nil
	case filter.InList:
		return squirrel.Eq{sqlExpr: val}, nil
	case filter.NotInList:
		return squirrel.Or{
			squirrel.NotEq{sqlExpr: val},
			squirrel.Eq{sqlExpr: nil},
		}, nil
	case filter.IsNull:
		return squirrel.Eq{sqlExpr: nil}, nil
	case filter.IsNotNull:
		return squirrel.NotEq{sqlExpr: nil}, nil
	case filter.Contains:
		escaped := escapeLikePattern(fmt.Sprint(item.Value()))
		return squirrel.ILike{sqlExpr: "%" + escaped + "%"}, nil
	case filter.NotContains:
		escaped := escapeLikePattern(fmt.Sprint(item.Value()))
		return squirrel.Or{
			squirrel.NotILike{sqlExpr: "%" + escaped + "%"},
			squirrel.Eq{sqlExpr: nil},
		}, nil
	default:
		return nil, fmt.Errorf("unsupported operator for BuildSingleCondition: %s", item.Operator())
	}
}

// BuildConditions translates []filter.Item into []squirrel.Sqlizer.
//
// fields is the server-declared column whitelist and storage semantics.
// tableName is needed for InHierarchy/NotInHierarchy operators (recursive CTE).
//
// This is the shared core of the filtering engine, used by both
// BaseCatalogRepo and BaseDocumentRepo.
func (b Builder) BuildConditions(items []filter.Item, fields map[string]filter.FieldSpec, tableName string) ([]squirrel.Sqlizer, error) {
	conditions := make([]squirrel.Sqlizer, 0, len(items))
	for _, item := range items {
		spec, ok := fields[item.Field]
		if !ok {
			return nil, apperror.NewValidation("invalid filter column: "+item.Field).WithDetail("field", item.Field)
		}
		resolved, err := filter.Resolve(item, spec)
		if err != nil {
			return nil, err
		}
		if resolved.Operator() == filter.InHierarchy || resolved.Operator() == filter.NotInHierarchy {
			conditions = append(conditions, buildHierarchyCondition(resolved, tableName))
			continue
		}
		condition, err := b.BuildSingleCondition(resolved, item.Field)
		if err != nil {
			return nil, err
		}
		conditions = append(conditions, condition)
	}
	return conditions, nil
}

// buildHierarchyCondition generates a recursive CTE condition for InHierarchy/NotInHierarchy.
func buildHierarchyCondition(item filter.ResolvedItem, tableName string) squirrel.Sqlizer {
	if item.Operator() == filter.InHierarchy {
		cteSQL := fmt.Sprintf(`
                id IN (
                    WITH RECURSIVE hierarchy AS (
                        SELECT id FROM %s WHERE id = ? 
                        UNION
                        SELECT t.id FROM %s t JOIN hierarchy h ON t.parent_id = h.id
                    ) 
                    SELECT id FROM hierarchy
                )
            `, tableName, tableName)
		return squirrel.Expr(cteSQL, item.Value())
	}
	// NotInHierarchy
	cteSQL := fmt.Sprintf(`
                (id NOT IN (
                    WITH RECURSIVE hierarchy AS (
                        SELECT id FROM %s WHERE id = ? 
                        UNION
                        SELECT t.id FROM %s t JOIN hierarchy h ON t.parent_id = h.id
                    ) 
                    SELECT id FROM hierarchy
                ) OR id IS NULL)
            `, tableName, tableName)
	return squirrel.Expr(cteSQL, item.Value())
}

// BuildTablePartCondition filters a parent by an authorized child column.
func (b Builder) BuildTablePartCondition(item filter.Item, parentTable string, tp filter.TablePartInfo, column string) (squirrel.Sqlizer, error) {
	from, table := tp.TableName, tp.TableName
	if ext := tp.ExtensionTables[column]; ext != "" {
		from += " LEFT JOIN " + ext + " USING(line_id)"
		table = ext
	}
	return b.buildRelatedCondition(item, tp.Fields, from, table, column,
		tp.TableName+"."+tp.ForeignKey+" = "+parentTable+".id", false)
}

// BuildReferenceFieldCondition filters a parent by a registered reference column.
func (b Builder) BuildReferenceFieldCondition(item filter.Item, parentTable string, ref filter.ReferenceFieldInfo, column string) (squirrel.Sqlizer, error) {
	if ref.Fields[column].IsReferencePair() {
		return nil, apperror.NewValidation("invalid related filter column").WithDetail("field", item.Field)
	}
	return b.buildRelatedCondition(item, ref.Fields, ref.TableName, ref.TableName, column,
		ref.TableName+".id = "+parentTable+"."+ref.ForeignKey, false)
}

// BuildExtensionCondition filters a one-to-one extension whose missing row reads as null.
func (b Builder) BuildExtensionCondition(item filter.Item, parentTable, extensionTable string, fields map[string]filter.FieldSpec) (squirrel.Sqlizer, error) {
	return b.buildRelatedCondition(item, fields, extensionTable, extensionTable, item.Field, extensionTable+".id = "+parentTable+".id", true)
}

// Negative related filters mean that no matching child exists. This preserves
// the same NOT EXISTS semantics for table parts and nullable references.
func (b Builder) buildRelatedCondition(item filter.Item, fields map[string]filter.FieldSpec, from, table, column, link string, missingIsNull bool) (squirrel.Sqlizer, error) {
	spec, ok := fields[column]
	if !ok {
		return nil, apperror.NewValidation("invalid related filter column: "+item.Field).WithDetail("field", item.Field)
	}
	resolved, err := filter.Resolve(item, spec)
	if err != nil {
		return nil, err
	}
	negate := true
	op := resolved.Operator()
	switch op {
	case filter.NotEqual:
		op = filter.Equal
	case filter.NotInList:
		op = filter.InList
	case filter.NotContains:
		op = filter.Contains
	case filter.IsNotNull:
		negate = !missingIsNull
		if negate {
			op = filter.IsNull
		}
	case filter.IsNull:
		negate = missingIsNull
		if negate {
			op = filter.IsNotNull
		}
	default:
		negate = false
	}
	resolved = resolved.WithOperator(op)

	condition, err := b.BuildSingleCondition(resolved, table+"."+column)
	if err != nil {
		return nil, err
	}
	query := squirrel.Select("1").From(from).Where(squirrel.Expr(link)).Where(condition)
	if negate {
		return squirrel.Expr("NOT EXISTS (?)", query), nil
	}
	return squirrel.Expr("EXISTS (?)", query), nil
}

func referenceCondition(item filter.ResolvedItem, col string) squirrel.Sqlizer {
	op := item.Operator()
	list := op == filter.InList || op == filter.NotInList
	nullable := col
	var positive squirrel.Sqlizer
	if item.Kind() == filter.RefTypeValue {
		if list {
			values := item.Value().([]any)
			names := make([]string, len(values))
			for j, v := range values {
				names[j] = v.(string)
			}
			positive = squirrel.Expr(col+" = ANY(?)", names)
		} else {
			positive = squirrel.Expr(col+" = ?", item.Value())
		}
	} else {
		nullable = col + "_id"
		pair := "(" + col + "_type, " + nullable + ")"
		switch op {
		case filter.IsNull:
			return squirrel.Eq{nullable: nil}
		case filter.IsNotNull:
			return squirrel.NotEq{nullable: nil}
		case filter.InList, filter.NotInList:
			values := item.Value().([]any)
			args := make([]any, 0, len(values)*2)
			for _, v := range values {
				ref := v.(entity.TypedRef)
				args = append(args, ref.Type, ref.ID)
			}
			positive = squirrel.Expr(pair+" IN ((?, ?)"+strings.Repeat(", (?, ?)", len(values)-1)+")", args...)
		default:
			ref := item.Value().(entity.TypedRef)
			positive = squirrel.Expr(pair+" = (?, ?)", ref.Type, ref.ID)
		}
	}
	if op == filter.NotEqual || op == filter.NotInList {
		return squirrel.Expr("(NOT (?) OR "+nullable+" IS NULL)", positive)
	}
	return positive
}
