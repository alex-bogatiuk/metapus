package extension_repo

import (
	"context"
	"fmt"

	"github.com/Masterminds/squirrel"

	filterPkg "github.com/alex-bogatiuk/metapus/internal/domain/filter"
	pgfilter "github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/filter"
)

// Tables are the extension tables of one entity that its repository's list
// filters and search reach.
type Tables struct {
	parent string // the entity's table
	tables []*Table
}

// Add registers table for the entity stored in parent, whose own filterable
// columns are columns; a column the entity or another extension already
// has is a declaration error.
func (s *Tables) Add(parent string, columns map[string]filterPkg.FieldSpec, table *Table) {
	for name := range table.filter {
		if _, taken := columns[name]; taken || name == "id" {
			panic(fmt.Sprintf("extension %s: column %q is already a column of %s", table.table, name, parent))
		}
		for _, other := range s.tables {
			if other.HasColumn(name) {
				panic(fmt.Sprintf("extension %s: column %q is already a column of %s", table.table, name, other.table))
			}
		}
	}
	s.parent = parent
	s.tables = append(s.tables, table)
}

// Has reports whether column is a column of one of the extensions.
func (s *Tables) Has(column string) bool { return s.of(column) != nil }

func (s *Tables) of(column string) *Table {
	for _, table := range s.tables {
		if table.HasColumn(column) {
			return table
		}
	}
	return nil
}

// FilterCondition is the condition of a list filter on an extension column
// (see Has).
func (s *Tables) FilterCondition(builder pgfilter.Builder, item filterPkg.Item) (squirrel.Sqlizer, error) {
	table := s.of(item.Field)
	if table == nil {
		return nil, fmt.Errorf("%s is not a column of an extension of %s", item.Field, s.parent)
	}
	return builder.BuildExtensionCondition(item, s.parent, table.table, table.filter)
}

// SearchCondition is the list search: base, the entity's own condition
// (nil when it has none), or the whole query in the search column of an
// extension.
func (s *Tables) SearchCondition(ctx context.Context, query string, base squirrel.Sqlizer) squirrel.Sqlizer {
	var alternatives squirrel.Or
	for _, table := range s.tables {
		if c := table.searchCondition(ctx, s.parent, query); c != nil {
			alternatives = append(alternatives, c)
		}
	}
	if len(alternatives) == 0 {
		return base
	}
	if base != nil {
		alternatives = append(squirrel.Or{base}, alternatives...)
	}
	return alternatives
}
