// Package filter provides PostgreSQL query generation for domain filter criteria using squirrel.
package filter

import (
	"fmt"
	"strconv"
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
	case filter.InHierarchy, filter.NotInHierarchy:
		return b.treeCondition(item, sqlExpr)
	default:
		return nil, fmt.Errorf("unsupported operator for BuildSingleCondition: %s", item.Operator())
	}
}

// BuildConditions translates []filter.Item into []squirrel.Sqlizer.
//
// fields is the server-declared column whitelist and storage semantics.
//
// This is the shared core of the filtering engine, used by both
// BaseCatalogRepo and BaseDocumentRepo.
func (b Builder) BuildConditions(items []filter.Item, fields map[string]filter.FieldSpec) ([]squirrel.Sqlizer, error) {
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
		condition, err := b.BuildSingleCondition(resolved, item.Field)
		if err != nil {
			return nil, err
		}
		conditions = append(conditions, condition)
	}
	return conditions, nil
}

// Tree is the hierarchy of a catalog a filter "in a group" looks through.
type Tree struct {
	Table   string
	Visible squirrel.Sqlizer // which of its objects the reader may see, written with TreeAlias
}

// TreeAlias names the table of a Tree in its condition.
const TreeAlias = "node"

// Within is b that compares a reference to an object of tree by its place in
// it: InHierarchy and NotInHierarchy need one.
func (b Builder) Within(tree Tree) Builder {
	b.tree = &tree
	return b
}

// treeCondition selects the references of column to the object of item and to
// everything nested in it. An object the reader may not see is in no group, and
// neither is what only it holds.
func (b Builder) treeCondition(item filter.ResolvedItem, column string) (squirrel.Sqlizer, error) {
	if b.tree == nil {
		return nil, apperror.NewValidation("the filtered field has no hierarchy").WithDetail("field", item.Field())
	}
	nodes := "SELECT " + TreeAlias + ".id FROM " + b.tree.Table + " " + TreeAlias
	nested := squirrel.Expr("(WITH RECURSIVE tree AS ("+nodes+" WHERE "+TreeAlias+".id = ? AND (?)"+
		" UNION "+nodes+" JOIN tree ON "+TreeAlias+".parent_id = tree.id WHERE (?)) SELECT id FROM tree)",
		item.Value(), b.tree.Visible, b.tree.Visible)
	if item.Operator() == filter.NotInHierarchy {
		return squirrel.Expr("("+column+" NOT IN ? OR "+column+" IS NULL)", nested), nil
	}
	return squirrel.Expr(column+" IN ?", nested), nil
}

// BuildTablePartCondition filters a parent by an authorized child column.
func (b Builder) BuildTablePartCondition(item filter.Item, parentTable string, tp filter.TablePartInfo, column string) (squirrel.Sqlizer, error) {
	spec, ok := tp.Fields[column]
	if !ok {
		return nil, invalidRelated(item)
	}
	from, table := tp.TableName, tp.TableName
	if ext := tp.ExtensionTables[column]; ext != "" {
		from += " LEFT JOIN " + ext + " USING(line_id)"
		table = ext
	}
	return b.buildRelatedCondition(item, spec, squirrel.Select("1").From(from).Where(tp.TableName+"."+tp.ForeignKey+" = "+parentTable+".id"),
		table+"."+column, false)
}

// BuildExtensionCondition filters a one-to-one extension whose missing row reads as null.
func (b Builder) BuildExtensionCondition(item filter.Item, parentTable, extensionTable string, fields map[string]filter.FieldSpec) (squirrel.Sqlizer, error) {
	spec, ok := fields[item.Field]
	if !ok {
		return nil, invalidRelated(item)
	}
	return b.buildRelatedCondition(item, spec, squirrel.Select("1").From(extensionTable).Where(extensionTable+".id = "+parentTable+".id"),
		extensionTable+"."+item.Field, true)
}

// ReferenceAlias names, in the condition of BuildReferenceCondition, the table
// of the i-th object of Reference.Path; its Visible is written with it.
func ReferenceAlias(i int) string { return "ref" + strconv.Itoa(i+1) }

// Reference is the way from a row of a list to a column of an object its
// references lead to or, without a Path, to a column of the row itself.
type Reference struct {
	// Column holds the first reference, the column filtered by without a Path:
	// in the row itself or, with Table, in the
	// rows of Table whose column Link holds the row's id. Lines tells the lines
	// of a table part from the one row of an add-on's extension.
	Column, Table, Link string
	Lines               bool

	Path []ReferencedObject // the objects on the way, the nearest first
	Spec filter.FieldSpec   // of the column filtered by
}

// ReferencedObject is an object a reference names.
type ReferencedObject struct {
	Table     string
	Visible   squirrel.Sqlizer // which of them the reader may see
	Column    string           // the next reference; in the last object, the column filtered by
	Extension string           // table of Column when an add-on declares it
}

// BuildReferenceCondition filters parent, a table or its alias, by a column of
// the object ref leads to. An empty reference and an object the reader may not
// see, anywhere on the way, read as empty values; lines follow the rules of
// table parts.
func (b Builder) BuildReferenceCondition(item filter.Item, parent string, ref Reference) (squirrel.Sqlizer, error) {
	if ref.Spec.IsReferencePair() {
		return nil, invalidRelated(item)
	}
	if len(ref.Path) == 0 && ref.Table == "" {
		resolved, err := filter.Resolve(item, ref.Spec)
		if err != nil {
			return nil, err
		}
		return b.BuildSingleCondition(resolved, parent+"."+ref.Column)
	}
	query, column := squirrel.Select("1"), parent+"."+ref.Column
	if ref.Table != "" {
		query, column = query.From(ref.Table+" src").Where("src."+ref.Link+" = "+parent+".id"), "src."+ref.Column
	}
	for i, object := range ref.Path {
		alias := ReferenceAlias(i)
		if i == 0 && ref.Table == "" {
			query = query.From(object.Table + " " + alias).Where(alias + ".id = " + column).Where(object.Visible)
		} else {
			query = query.JoinClause(squirrel.Expr("LEFT JOIN "+object.Table+" "+alias+" ON "+alias+".id = "+column+" AND (?)", object.Visible))
		}
		column = alias + "." + object.Column
		if object.Extension != "" {
			query = query.LeftJoin(object.Extension + " " + alias + "_ext ON " + alias + "_ext.id = " + alias + ".id")
			column = alias + "_ext." + object.Column
		}
	}
	return b.buildRelatedCondition(item, ref.Spec, query, column, !ref.Lines)
}

func invalidRelated(item filter.Item) error {
	return apperror.NewValidation("invalid related filter column: "+item.Field).WithDetail("field", item.Field)
}

// buildRelatedCondition filters by column of the rows query selects for the
// parent. Negative filters mean that no matching row exists; missingIsNull
// makes a parent without such a row read as null.
func (b Builder) buildRelatedCondition(item filter.Item, spec filter.FieldSpec, query squirrel.SelectBuilder, column string, missingIsNull bool) (squirrel.Sqlizer, error) {
	resolved, err := filter.Resolve(item, spec)
	if err != nil {
		return nil, err
	}
	negate := true
	op := resolved.Operator()
	switch op {
	case filter.NotInHierarchy:
		op = filter.InHierarchy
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
	condition, err := b.BuildSingleCondition(resolved.WithOperator(op), column)
	if err != nil {
		return nil, err
	}
	query = query.Where(condition)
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
