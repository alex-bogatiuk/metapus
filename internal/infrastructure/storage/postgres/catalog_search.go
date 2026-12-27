package postgres

import (
	"context"
	"strings"
	"unicode"

	"github.com/Masterminds/squirrel"

	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/readpolicy"
	pgfilter "github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/filter"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// CatalogSearchCondition keeps the usual name/code token search and adds
// alternatives resolved against the reader's metadata. Inaccessible fields
// must not affect membership, counts or paging, even behind a reference.
func CatalogSearchCondition(ctx context.Context, table, key, query string, fields []domain.ListSearchField) squirrel.Sqlizer {
	if strings.TrimSpace(query) == "" {
		return nil
	}
	var columns []string
	policy := security.GetFieldPolicy(ctx, key, "read")
	for _, col := range []string{"name", "code"} {
		if policy == nil || policy.IsFieldAllowed(col) {
			columns = append(columns, col)
		}
	}
	var matches squirrel.Or
	if base := pgfilter.BuildSearchConditions(query, columns); base != nil {
		matches = append(matches, base)
	}
	if len(fields) == 0 {
		return matches
	}
	reads, registry, def, err := listedEntity(ctx, table)
	if err != nil {
		return matches
	}
	for _, field := range fields {
		part, path, ok := registry.FieldPath(def, field.Path)
		if !ok || part != nil || len(path) > 2 {
			continue
		}
		first, last := path[0].Field, path[len(path)-1]
		if first.Extension != nil || last.Field.Extension != nil || (last.Field.Type != metadata.TypeString && last.Field.Type != metadata.TypeText) {
			continue
		}
		if reads.RequireFields(ctx, def.Key, first.PolicyKey) != nil {
			continue
		}
		if len(path) == 1 {
			if match := searchField(field, table+"."+first.DBColumn, query); match != nil {
				matches = append(matches, match)
			}
			continue
		}
		target := last.Owner
		if target.TableName == "" || target.ReadModel == nil || reads.RequireFields(ctx, target.Key, last.Field.PolicyKey) != nil {
			continue
		}
		match := searchField(field, "ref."+last.Field.DBColumn, query)
		if match == nil {
			continue
		}
		visible, err := readpolicy.SQLConstraints(ctx, reads, target.Key, "ref")
		if err != nil {
			continue
		}
		ids := squirrel.Select("ref.id").From(target.TableName + " ref").Where(visible).Where(match)
		matches = append(matches, squirrel.Expr(table+"."+first.DBColumn+" IN (?)", ids))
	}
	return matches
}

func searchField(field domain.ListSearchField, column, query string) squirrel.Sqlizer {
	if field.Normalize != nil {
		query = field.Normalize(query)
	}
	if field.DigitsOnly {
		var digits strings.Builder
		for _, r := range query {
			switch {
			case '0' <= r && r <= '9':
				digits.WriteRune(r)
			case unicode.IsSpace(r), strings.ContainsRune("+().-", r):
			default:
				// An alphanumeric identifier is not a number query.
				return nil
			}
		}
		query = digits.String()
		column = "regexp_replace(" + column + ", '[^0-9]', '', 'g')"
	}
	return pgfilter.BuildSearchConditions(query, []string{column})
}
