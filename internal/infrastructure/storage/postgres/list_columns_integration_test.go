//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"

	"github.com/Masterminds/squirrel"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/domain/filter"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/keyset"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
)

func TestTenantSortColumns(t *testing.T) {
	ctx := t.Context()
	tenants := testsupport.NewSecurityTenants(t)
	for i, typ := range []string{"text NOT NULL", "bigint"} {
		_, err := tenants[i].Pool.Exec(ctx, "CREATE TABLE list_sample (value "+typ+")")
		require.NoError(t, err)
	}
	trace := new(readTrace)
	cfg := tenants[0].Pool.Config()
	cfg.ConnConfig.Tracer = trace
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	require.NoError(t, err)
	defer pool.Close()
	m := postgres.NewTxManagerFromRawPool(pool)
	spec := keyset.SortSpec{Field: "value", Direction: "ASC", Nulls: "LAST"}
	first, err := m.ResolveSortSpec(ctx, "list_sample", spec)
	require.NoError(t, err)
	require.Equal(t, "text", first.FieldType)
	require.False(t, first.Nullable)
	spec.Direction, spec.Nulls, spec.IDField = "DESC", "FIRST", "s.id"
	second, err := m.ResolveSortSpec(ctx, "list_sample", spec)
	require.NoError(t, err)
	require.Equal(t, "DESC", second.Direction)
	require.Equal(t, "FIRST", second.Nulls)
	require.Equal(t, "s.id", second.IDField)
	require.Len(t, trace.queries, 1)
	other, err := tenants[1].Tx.ResolveSortSpec(ctx, "list_sample", spec)
	require.NoError(t, err)
	require.Equal(t, "int8", other.FieldType)
	require.True(t, other.Nullable)

	rollback := errors.New("rollback test schema")
	err = m.RunInTransaction(ctx, func(tx context.Context) error {
		_, e := m.GetQuerier(tx).Exec(tx, "ALTER TABLE list_sample ALTER COLUMN value DROP NOT NULL")
		if e != nil {
			return e
		}
		inside, e := m.ResolveSortSpec(tx, "list_sample", spec)
		if e == nil && !inside.Nullable {
			return errors.New("transaction reused stale metadata")
		}
		return rollback
	})
	require.ErrorIs(t, err, rollback)
	again, err := m.ResolveSortSpec(ctx, "list_sample", spec)
	require.NoError(t, err)
	require.False(t, again.Nullable)
}

func TestCalendarBoundsUsePhysicalColumnType(t *testing.T) {
	db := testsupport.NewSecurityTenants(t)[0]
	ctx := db.Context(appctx.UserContext{IsAdmin: true})
	_, err := db.Pool.Exec(ctx, `UPDATE sys_settings SET general='{"timezone":"Europe/Berlin"}';
 CREATE TABLE calendar_sample (n int,d date,ts timestamp,instant timestamptz)`)
	require.NoError(t, err)
	for _, day := range []string{"2024-02-29", "2025-03-30", "2025-10-26", "0001-01-01"} {
		t.Run(day, func(t *testing.T) {
			_, err := db.Pool.Exec(ctx, "TRUNCATE calendar_sample")
			require.NoError(t, err)
			_, err = db.Pool.Exec(ctx, `INSERT INTO calendar_sample
 SELECT n, at_local::date, at_local, at_local AT TIME ZONE 'Europe/Berlin'
 FROM (VALUES (1,$1::text::date-interval '1 microsecond'),(2,$1::text::date::timestamp),
 (3,$1::text::date+interval '1 day'-interval '1 microsecond'),(4,$1::text::date+interval '1 day'),(5,NULL)) AS v(n,at_local)`, day)
			require.NoError(t, err)
			builder := postgres.ListFilterBuilder(ctx)
			for _, col := range []string{"d", "ts", "instant"} {
				for _, tc := range []struct {
					op   filter.ComparisonType
					want []int
				}{
					{filter.Equal, []int{2, 3}}, {filter.NotEqual, []int{1, 4, 5}}, {filter.Less, []int{1}}, {filter.LessOrEqual, []int{1, 2, 3}},
					{filter.Greater, []int{4}}, {filter.GreaterOrEqual, []int{2, 3, 4}}, {filter.InList, []int{2, 3}}, {filter.NotInList, []int{1, 4, 5}},
					{filter.IsNull, []int{5}}, {filter.IsNotNull, []int{1, 2, 3, 4}},
				} {
					item := filter.Item{Field: col, FieldType: "string", Operator: tc.op, Value: day}
					switch tc.op {
					case filter.IsNull, filter.IsNotNull:
						item.Value = nil
					case filter.InList, filter.NotInList:
						item.Value = []string{day, "2031-02-02"}
					}
					conds, err := builder.BuildConditions([]filter.Item{item}, map[string]filter.FieldSpec{col: {Kind: filter.DateValue}}, "calendar_sample")
					require.NoError(t, err)
					sql, args, err := squirrel.Select("array_agg(n ORDER BY n)").From("calendar_sample").Where(conds[0]).PlaceholderFormat(squirrel.Dollar).ToSql()
					require.NoError(t, err)
					require.NotContains(t, sql, "DATE(")
					var got []int
					require.NoError(t, db.Pool.QueryRow(ctx, sql, args...).Scan(&got), "%s %s", col, tc.op)
					require.Equal(t, tc.want, got, "%s %s", col, tc.op)
				}
			}
		})
	}
}
