//go:build integration

// Package reporttest provides a shared report for HTTP and scheduled export tests.
package reporttest

import (
	"bytes"
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"

	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/compiler"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type payment struct {
	ID     id.ID           `db:"id" json:"id" meta:"type:id"`
	Target entity.TypedRef `db:"target" json:"target" meta:"refs:invoice|order"`
	Units  int64           `db:"units" json:"units"`
}
type bill struct {
	ID     id.ID     `db:"id" json:"id" meta:"type:id"`
	Number string    `db:"number" json:"number"`
	Date   time.Time `db:"date" json:"date"`
	Org    id.ID     `db:"org" json:"org" meta:"ref:organization"`
}

func (b *bill) GetID() id.ID { return b.ID }

type Journal struct {
	DB       *testsupport.SecurityTenant
	Compiler *compiler.Compiler
	User     appctx.UserContext
	Context  context.Context
	Pair     entity.TypedRef
	Router   *gin.Engine
}

func New(t *testing.T, alias string) Journal {
	t.Helper()
	db := testsupport.NewSecurityTenants(t)[0]
	user := appctx.UserContext{UserID: id.New().String(), Permissions: []string{"journal:read", "payment:read", "order:read", "invoice:read"}}
	ctx := db.Context(user)
	reg := metadata.NewRegistry()
	source := metadata.Inspect(payment{}, "Payment", metadata.TypeDocument)
	source.TableName, source.Key, source.ReadPermission = "report_payments", "payment", "payment:read"
	source.ResolveTypedRefs(map[string]string{"invoice": "Invoice", "order": "Order"})
	reg.Register(source)
	for key, name := range map[string]string{"invoice": "Invoice", "order": "Order"} {
		def := metadata.Inspect(bill{}, name, metadata.TypeDocument)
		def.Key, def.TableName, def.ReadPermission, def.RoutePrefix = key, "report_"+key, key+":read", key
		def.Presentation.Singular = "Счёт"
		def.RLSDimensions = map[string]string{"organization": "org"}
		reg.Register(def)
	}
	ds := &schema.Dataset{Key: "journal", Name: "Журнал", Permission: "journal:read", Sources: []schema.Source{{Key: "base", Entity: "payment", Alias: "base"}}, Fields: []schema.Field{
		{Name: "target", Alias: alias, Label: "Документ", Type: schema.TypeTypedRef, Kind: schema.FieldDimension, RefEntities: []string{"invoice", "order"}, Access: []schema.FieldAccess{{Entity: "payment", Fields: []string{"target"}}}},
		{Name: "units", Label: "Количество", Type: schema.TypeNumber, Kind: schema.FieldMeasure, Agg: schema.AggSum, Access: []schema.FieldAccess{{Entity: "payment", Fields: []string{"units"}}}},
	}}
	comp := compiler.NewCompiler(reg, []*schema.Dataset{ds}, postgres.NewAuthorizedReadService(reg, nil))
	exec := func(sql string, args ...any) { _, err := db.Pool.Exec(ctx, sql, args...); require.NoError(t, err) }
	exec(`CREATE TABLE report_payments(id uuid,target_type text,target_id uuid,units bigint);
 CREATE TABLE report_invoice(id uuid,number text,date timestamptz,org uuid);
 CREATE TABLE report_order(LIKE report_invoice)`)
	a, b := id.New(), id.New()
	exec("INSERT INTO report_invoice VALUES($1,'N1','2026-01-03',$3),($2,'N1','2026-01-03',$3)", a, b, id.New())
	exec("INSERT INTO report_order VALUES($1,'N2','2026-01-03',$2)", a, id.New())
	exec("INSERT INTO report_payments VALUES($1,'Invoice',$6,1),($2,'Order',$6,2),($3,'Invoice',$7,4),($4,NULL,NULL,8),($5,'Invoice',$6,16)", id.New(), id.New(), id.New(), id.New(), id.New(), a, b)
	handler := handlers.NewDatasetReportHandler(handlers.NewBaseHandler(), comp, reg)
	router := gin.New()
	router.Use(middleware.ErrorHandler())
	router.POST("/export", handler.HandleExport("journal"))
	router.POST("/grouped", handler.HandleGrouped("journal"))
	router.POST("/query", handler.HandleExecute("journal"))
	return Journal{db, comp, user, comp.WithReader(ctx), entity.NewTypedRef("Invoice", a), router}
}

func (j Journal) HTTP(t *testing.T, path string, q compiler.QueryRequest, status int) []byte {
	t.Helper()
	body, err := json.Marshal(q)
	require.NoError(t, err)
	req := httptest.NewRequest("POST", path, bytes.NewReader(body)).WithContext(j.Context)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	j.Router.ServeHTTP(w, req)
	require.Equal(t, status, w.Code, "%.300s", w.Body.String())
	return w.Body.Bytes()
}

func Cells(t *testing.T, data []byte) [][]string {
	t.Helper()
	book, err := excelize.OpenReader(bytes.NewReader(data))
	require.NoError(t, err)
	defer func() { require.NoError(t, book.Close()) }()
	rows, err := book.GetRows(book.GetSheetName(0))
	require.NoError(t, err)
	return rows[3:]
}
