//go:build integration

package catalog_repo_test

import (
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/cursor"
	"github.com/alex-bogatiuk/metapus/internal/domain/filter"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/catalog_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type refRow struct {
	ID           id.ID           `db:"id"`
	A            entity.TypedRef `db:"a"`
	Name         string          `db:"name"`
	B            entity.TypedRef `db:"b"`
	Code         string          `db:"code"`
	DeletionMark bool            `db:"deletion_mark"`
}

func (r *refRow) GetID() id.ID { return r.ID }
func TestTypedRefRoundTrip(t *testing.T) {
	tenant := testsupport.NewSecurityTenants(t)[0]
	ctx := tenant.Context(appctx.UserContext{})
	_, err := tenant.Pool.Exec(ctx, `CREATE TABLE cat_pairs(id uuid PRIMARY KEY,a_type text,a_id uuid,name text,b_type text,b_id uuid,code text,deletion_mark boolean, CHECK ((a_type IS NULL)=(a_id IS NULL)),CHECK ((b_type IS NULL)=(b_id IS NULL)))`)
	require.NoError(t, err)
	repo := catalog_repo.NewBaseCatalogRepo("cat_pairs", postgres.ExtractDBColumns[refRow](), func() *refRow { return &refRow{} }, entity.CatalogMeta{})
	row := &refRow{ID: id.New(), A: entity.NewTypedRef("Doc", id.New()), Name: "Alpha", B: entity.NewTypedRef("Cat", id.New()), Code: "1"}
	require.NoError(t, repo.Create(ctx, row))
	got, err := repo.GetByID(ctx, row.ID)
	require.NoError(t, err)
	require.Equal(t, row, got)
	got, err = repo.GetByCode(ctx, row.Code)
	require.NoError(t, err)
	require.Equal(t, row, got)
	empty := &refRow{ID: id.New(), Name: "Beta", Code: "2"}
	require.NoError(t, repo.Create(ctx, empty))
	page, err := repo.List(ctx, domain.ListFilter{Limit: 1})
	require.NoError(t, err)
	require.Equal(t, row, page.Items[0])
	next, err := repo.List(ctx, domain.ListFilter{Limit: 1, CursorReq: &cursor.Request{Direction: cursor.DirAfter, Token: page.NextCursor}})
	require.NoError(t, err)
	require.Equal(t, empty, next.Items[0])
	prev, err := repo.List(ctx, domain.ListFilter{Limit: 1, CursorReq: &cursor.Request{Direction: cursor.DirBefore, Token: next.PrevCursor}})
	require.NoError(t, err)
	require.Equal(t, row, prev.Items[0])
	for _, column := range []string{"a", "a_type", "a_id"} {
		_, err = repo.List(ctx, domain.ListFilter{OrderBy: column})
		require.Equal(t, 400, apperror.GetHTTPStatus(err))
	}
	_, err = repo.List(ctx, domain.ListFilter{AdvancedFilters: []filter.Item{{Field: "a_id", Operator: "eq", Value: "x"}}})
	require.Equal(t, 400, apperror.GetHTTPStatus(err))
	_, err = tenant.Pool.Exec(ctx, `UPDATE cat_pairs SET a_type='Bad' WHERE id=$1`, empty.ID)
	var violation *pgconn.PgError
	require.ErrorAs(t, err, &violation)
	require.Equal(t, "23514", violation.Code)
	_, err = tenant.Pool.Exec(ctx, "ALTER TABLE cat_pairs DROP CONSTRAINT "+violation.ConstraintName)
	require.NoError(t, err)
	_, err = tenant.Pool.Exec(ctx, "UPDATE cat_pairs SET a_type='Broken' WHERE id=$1", empty.ID)
	require.NoError(t, err)
	_, err = repo.GetByID(ctx, empty.ID)
	require.ErrorContains(t, err, "cat_pairs.a")
}

func TestTypedRefWriteValidation(t *testing.T) {
	tenant := testsupport.NewSecurityTenants(t)[0]
	ctx := tenant.Context(appctx.UserContext{})
	_, err := tenant.Pool.Exec(ctx, `CREATE TABLE cat_pairs(id uuid PRIMARY KEY,a_type text,a_id uuid,b_type text,b_id uuid,deletion_mark boolean)`)
	require.NoError(t, err)
	reg := metadata.NewRegistry()
	reg.Register(metadata.EntityDef{Name: "Cat", Key: "cat", Type: metadata.TypeCatalog, TableName: "cat_pairs", Fields: []metadata.FieldDef{
		{Name: "a", DBColumn: "a", Type: metadata.TypeTypedRef, AllowedRefTypes: []string{"Cat"}},
		{Name: "b", DBColumn: "b", Type: metadata.TypeTypedRef, AllowedRefTypes: []string{"Doc"}},
	}})
	guard := postgres.NewTypedGuard(reg, "Cat", nil)
	target := id.New()
	row := &refRow{ID: id.New(), A: entity.NewTypedRef("Cat", target)}
	require.ErrorContains(t, guard.CheckWrite(ctx, row, false), "Объект не найден")
	_, err = tenant.Pool.Exec(ctx, `INSERT INTO cat_pairs(id,deletion_mark) VALUES($1,true)`, target)
	require.NoError(t, err)
	require.NoError(t, guard.CheckWrite(ctx, row, false))
	row.B = row.A
	require.Error(t, guard.CheckWrite(ctx, row, false))
	row.B = entity.TypedRef{}
	row.A.ID = row.ID
	require.NoError(t, guard.CheckWrite(ctx, row, false))
	row.B = row.A
	require.Error(t, guard.CheckWrite(ctx, row, false))
	row.B = entity.TypedRef{}
	_, err = tenant.Pool.Exec(ctx, `INSERT INTO cat_pairs(id,a_type,a_id) VALUES($1,'Cat',$2)`, row.ID, target)
	require.NoError(t, err)
	require.Error(t, guard.CheckDelete(ctx, target))
}
