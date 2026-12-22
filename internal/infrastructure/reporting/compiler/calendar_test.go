package compiler

import (
	"testing"

	"github.com/Masterminds/squirrel"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/domain/filter"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
	pgfilter "github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/filter"
)

func TestReportCalendarConditions(t *testing.T) {
	ds := &schema.Dataset{Fields: []schema.Field{{Name: "issued", Type: schema.TypeDatetime, Kind: schema.FieldDimension}}}
	c := new(Compiler)
	builder := pgfilter.Builder{Zone: func() (string, error) { return "Europe/Berlin", nil }}
	qb, err := c.applySimpleFilters(builder, squirrel.Select("*").From("sample base"), ds, map[string]any{"issued": "2025-03-30"})
	require.NoError(t, err)
	qb, err = c.applyAdvancedFilters(builder, qb, newResolver(nil, ds, MaxJoinDepth), []filter.Item{
		{Field: "issued", FieldType: "string", Operator: filter.LessOrEqual, Value: "2025-03-30"},
	})
	require.NoError(t, err)
	sql, args, err := qb.ToSql()
	require.NoError(t, err)
	require.Equal(t, "SELECT * FROM sample base WHERE (base.issued >= ? AND base.issued < ?) AND base.issued < ?", sql)
	require.Equal(t, []any{"2025-03-30 00:00:00 Europe/Berlin", "2025-03-31 00:00:00 Europe/Berlin", "2025-03-31 00:00:00 Europe/Berlin"}, args)
}
