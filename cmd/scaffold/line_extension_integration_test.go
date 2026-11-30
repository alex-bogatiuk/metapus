//go:build integration

package main

import (
	"context"
	"fmt"
	"net/url"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/numerator"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/posting"
	"github.com/alex-bogatiuk/metapus/internal/domain/security_profile"
	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/tenantdb"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
	"github.com/alex-bogatiuk/metapus/pkg/logger"
)

var _lineOrderDefinition = entity.Definition{
	Kind: entity.DocumentKind, Key: "line_order", Name: "LineOrder", Route: "line-orders", Table: "doc_line_orders",
	Parts: []entity.Part{{Key: "stock", Field: "goods"}},
}

type lineOrder struct {
	entity.Document
	Goods []lineOrderGoods `db:"-" json:"goods" meta:"label:Товары"`
}

func (lineOrder) EntityDefinition() entity.Definition { return _lineOrderDefinition }
func (*lineOrder) GetDocumentType() string            { return _lineOrderDefinition.Name }

type lineOrderGoods struct {
	LineID id.ID `db:"line_id" json:"lineId"`
	LineNo int   `db:"line_no" json:"lineNo"`
	Qty    int   `db:"qty" json:"qty" binding:"min=1"`
}

type lineOrderShop struct {
	RequestedArticle string `db:"requested_article" json:"requestedArticle" meta:"label:Артикул" binding:"max=16"`
	Normalized       string `db:"normalized" json:"normalized" meta:"readOnly:true"`
	FitmentChecked   bool   `db:"fitment_checked" json:"fitmentChecked"`
}

func (ext *lineOrderShop) Validate(context.Context) error {
	if ext.RequestedArticle == "INVALID" {
		return fmt.Errorf("article rejected by Validate")
	}
	return nil
}

func TestDocumentLineExtension(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tenant := extensionTenant(t)
	ctx := context.Background()
	scaffoldEntity(t, tenant, "line_order", "document")
	_, err := tenant.Pool.Exec(ctx, `
		CREATE TABLE doc_line_orders__stock (
			line_id UUID PRIMARY KEY,
			document_id UUID NOT NULL REFERENCES doc_line_orders(id) ON DELETE CASCADE,
			line_no INT NOT NULL,
			qty INT NOT NULL
		);
		CREATE TABLE doc_line_orders__stock__shop (
			line_id UUID PRIMARY KEY REFERENCES doc_line_orders__stock(line_id) ON DELETE CASCADE,
			requested_article TEXT NOT NULL CHECK (requested_article <> 'BAD'),
			normalized TEXT NOT NULL,
			fitment_checked BOOLEAN NOT NULL
		);
		CREATE UNIQUE INDEX ON doc_line_orders__stock__shop (requested_article) WHERE requested_article = 'UNIQUE';
	`)
	require.NoError(t, err)

	const base = "/document/line-orders"
	const date = "2026-11-28T10:00:00Z"
	type body = map[string]any
	type caller = func(method, path, body string) (int, map[string]any)
	admin := func() appctx.UserContext {
		return appctx.UserContext{UserID: id.New().String(), IsAdmin: true, Roles: []string{"admin"}}
	}
	models := []declaredModel{{lineOrder{}, _lineOrderDefinition}}
	request := func(t *testing.T, call caller, method, path string, want int, data body) body {
		t.Helper()
		var raw string
		if data != nil {
			encoded, err := json.Marshal(data)
			require.NoError(t, err)
			raw = string(encoded)
		}
		status, got := call(method, path, raw)
		require.Equal(t, want, status, got)
		return got
	}
	write := func(t *testing.T, call caller, method, path string, want int, data body) body {
		t.Helper()
		data["date"] = date
		return request(t, call, method, path, want, data)
	}
	goods := func(doc body) []body {
		rows := doc["goods"].([]any)
		out := make([]body, len(rows))
		for i, row := range rows {
			out[i] = row.(body)
		}
		return out
	}
	path := func(doc body) string { return base + "/" + doc["id"].(string) }
	count := func(t *testing.T, doc body) int {
		t.Helper()
		var n int
		require.NoError(t, tenant.Pool.QueryRow(ctx, `
			SELECT count(*) FROM doc_line_orders__stock__shop ext
			JOIN doc_line_orders__stock line USING (line_id) WHERE line.document_id=$1`, doc["id"]).Scan(&n))
		return n
	}
	stored := func(t *testing.T, doc body, lineID any) lineOrderShop {
		t.Helper()
		var ext lineOrderShop
		require.NoError(t, tenant.Pool.QueryRow(ctx, `
			SELECT requested_article, normalized, fitment_checked FROM doc_line_orders__stock__shop ext
			JOIN doc_line_orders__stock line USING (line_id) WHERE line.document_id=$1 AND line_id=$2`,
			doc["id"], lineID).Scan(&ext.RequestedArticle, &ext.Normalized, &ext.FitmentChecked))
		return ext
	}
	assertLine := func(t *testing.T, row body, article, normalized string, fitment bool) {
		t.Helper()
		require.Equal(t, article, row["requestedArticle"])
		require.Equal(t, normalized, row["normalized"])
		require.Equal(t, fitment, row["fitmentChecked"])
	}

	reg := v1.NewFactoryRegistry()
	var service *domain.BaseHeaderDocumentService[*lineOrder]
	document := v1.Document[lineOrder](metadata.Presentation{}).Configure(func(s *domain.BaseHeaderDocumentService[*lineOrder]) { service = s })
	reg.RegisterDocument(document)
	beforeAddon := serveExtended(t, tenant, reg, models, admin(), nil)
	legacy := write(t, beforeAddon, "POST", base, 201, body{"number": "legacy", "goods": []body{{"qty": 9}}})

	writes := 0
	assignFromQty := false
	extension := v1.ExtendPart[lineOrder, lineOrderGoods, lineOrderShop]("shop", "stock").
		OnWriteLine(func(_ context.Context, _ *lineOrder, line *lineOrderGoods, ext *lineOrderShop) error {
			writes++
			if ext.RequestedArticle == "FAIL" {
				return apperror.NewValidation("article rejected by OnWriteLine")
			}
			if assignFromQty {
				if id.IsNil(line.LineID) {
					return apperror.NewInternal(fmt.Errorf("OnWriteLine received a zero line_id"))
				}
				ext.RequestedArticle = fmt.Sprintf("part-%d", line.Qty)
			}
			ext.Normalized = normalizeProbe(ext.RequestedArticle)
			return nil
		})
	reg.RegisterExtension(extension)
	capture := &captureExtensionMetadata{}
	v1.NewRouter(v1.RouterConfig{
		Registry: reg, Numerator: numerator.Noop(), Logger: logger.Default(), PostingEngine: posting.NewEngine(nil),
		TenantManager: &tenantdb.Manager{}, ProfileProvider: security_profile.NewCachedProfileProvider(nil, time.Minute, 10),
		RouteModules: []v1.RouteModule{capture},
	})
	principal := admin()
	router := extendedRouter(t, tenant, reg, capture.registry, nil, principal, nil)
	router.GET("/meta/:name/filters", handlers.NewMetadataHandler(capture.registry).GetEntityFilters)
	call := extendedJSON(t, router)
	docContext := tenant.Context(principal)

	t.Run("create", func(t *testing.T) {
		doc := write(t, call, "POST", base, 201, body{"number": "create", "goods": []body{
			{"qty": 1, "requestedArticle": "oc-90", "fitmentChecked": true}, {"qty": 2},
		}})
		read := request(t, call, "GET", path(doc), 200, nil)
		require.Len(t, goods(doc), 2)
		require.Equal(t, goods(doc), goods(read))
		assertLine(t, goods(read)[0], "oc-90", "OC90", true)
		assertLine(t, goods(read)[1], "", "", false)
		require.Equal(t, 1, count(t, doc))
		require.Equal(t, lineOrderShop{"oc-90", "OC90", true}, stored(t, doc, goods(doc)[0]["lineId"]))

		assignFromQty = true
		t.Cleanup(func() { assignFromQty = false })
		goDoc := &lineOrder{Document: entity.NewDocument(), Goods: []lineOrderGoods{{Qty: 3}, {Qty: 4}}}
		goDoc.Number = "go-create"
		require.NoError(t, service.Create(docContext, goDoc))
		assignFromQty = false
		require.NotEqual(t, goDoc.Goods[0].LineID, goDoc.Goods[1].LineID)
		for i, line := range goDoc.Goods {
			require.False(t, id.IsNil(line.LineID))
			require.Equal(t, fmt.Sprintf("part-%d", line.Qty), extension.OfLine(goDoc, line.LineID).RequestedArticle)
			read := request(t, call, "GET", base+"/"+goDoc.ID.String(), 200, nil)
			require.Equal(t, line.LineID.String(), goods(read)[i]["lineId"])
			require.Equal(t, extension.OfLine(goDoc, line.LineID).RequestedArticle, goods(read)[i]["requestedArticle"])
		}
	})

	t.Run("update", func(t *testing.T) {
		foreign := write(t, call, "POST", base, 201, body{"number": "foreign", "goods": []body{{"qty": 1, "requestedArticle": "foreign"}}})
		doc := write(t, call, "POST", base, 201, body{"number": "update", "goods": []body{
			{"qty": 1, "requestedArticle": "keep", "fitmentChecked": true},
			{"qty": 2, "requestedArticle": "old"},
			{"qty": 3, "requestedArticle": "drop"},
		}})
		rows := goods(doc)
		first, second, dropped, other := rows[0]["lineId"], rows[1]["lineId"], rows[2]["lineId"], goods(foreign)[0]["lineId"]
		updated := write(t, call, "PUT", path(doc), 200, body{"number": "update", "version": doc["version"], "goods": []body{
			{"qty": 2, "lineId": first}, {"qty": 3, "lineId": second, "requestedArticle": "new"},
			{"qty": 4, "lineId": other}, {"qty": 5},
		}})
		got := goods(updated)
		require.Len(t, got, 4)
		require.Equal(t, first, got[0]["lineId"])
		require.Equal(t, second, got[1]["lineId"])
		assertLine(t, got[0], "keep", "KEEP", true)
		assertLine(t, got[1], "new", "NEW", false)
		assertLine(t, got[2], "", "", false)
		assertLine(t, got[3], "", "", false)
		require.NotEqual(t, other, got[2]["lineId"])
		require.NotEqual(t, got[2]["lineId"], got[3]["lineId"])
		for _, row := range got {
			require.NotEqual(t, dropped, row["lineId"])
		}
		var droppedExists bool
		require.NoError(t, tenant.Pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM doc_line_orders__stock__shop WHERE line_id=$1)", dropped).Scan(&droppedExists))
		require.False(t, droppedExists)
		require.Equal(t, 2, count(t, updated))
		require.Equal(t, "foreign", stored(t, foreign, other).RequestedArticle)

		write(t, call, "PUT", path(doc), 400, body{"number": "update", "version": updated["version"], "goods": []body{
			{"qty": 2, "lineId": first, "requestedArticle": "longer-than-sixteen"},
		}})
		cleared := write(t, call, "PUT", path(doc), 200, body{"number": "update", "version": updated["version"], "goods": []body{
			{"qty": 2, "lineId": first, "requestedArticle": nil, "fitmentChecked": nil},
			{"qty": 3, "lineId": second}, {"qty": 4, "lineId": got[2]["lineId"]}, {"qty": 5, "lineId": got[3]["lineId"]},
		}})
		assertLine(t, goods(cleared)[0], "", "", false)
		assertLine(t, goods(cleared)[1], "new", "NEW", false)
		require.Equal(t, 1, count(t, doc))
		omitted := write(t, call, "PUT", path(doc), 200, body{"number": "update", "version": cleared["version"]})
		require.Equal(t, goods(cleared), goods(omitted))
		require.Equal(t, 1, count(t, doc))
	})

	t.Run("posting", func(t *testing.T) {
		doc := write(t, call, "POST", base, 201, body{"number": "post", "goods": []body{{"qty": 1, "requestedArticle": "oc-90"}}})
		lines := goods(doc)
		before := writes
		for _, tt := range []struct {
			suffix         string
			data           body
			posted, marked bool
		}{
			{"/post", nil, true, false},
			{"/unpost", nil, false, false},
			{"/deletion-mark", body{"marked": true}, false, true},
			{"/deletion-mark", body{"marked": false}, false, false},
		} {
			got := request(t, call, "POST", path(doc)+tt.suffix, 200, tt.data)
			require.Equal(t, tt.posted, got["posted"])
			require.Equal(t, tt.marked, got["deletionMark"])
			require.Equal(t, lines, goods(got))
			require.Equal(t, 1, count(t, doc))
			require.Equal(t, before, writes)
		}

		immediate := write(t, call, "POST", base, 201, body{"number": "immediate", "postImmediately": true, "goods": []body{{"qty": 2, "requestedArticle": "a-1"}}})
		require.Equal(t, true, immediate["posted"])
		assertLine(t, goods(immediate)[0], "a-1", "A1", false)
		require.Equal(t, 1, count(t, immediate))
		require.Equal(t, before+1, writes)
		lineID := goods(immediate)[0]["lineId"]
		reposted := write(t, call, "PUT", path(immediate)+"/repost", 200, body{"number": "immediate", "version": immediate["version"],
			"goods": []body{{"qty": 2, "lineId": lineID, "requestedArticle": "b-2"}}})
		require.Equal(t, true, reposted["posted"])
		require.Equal(t, lineOrderShop{"b-2", "B2", false}, stored(t, immediate, lineID))
		require.Equal(t, before+2, writes)

		draft, err := service.GetByID(docContext, id.MustParse(doc["id"].(string)))
		require.NoError(t, err)
		require.Greater(t, draft.GetVersion(), 1)
		extension.OfLine(draft, draft.Goods[0].LineID).RequestedArticle = "saved"
		require.NoError(t, service.PostAndSave(docContext, draft))
		require.True(t, draft.IsPosted())
		require.Equal(t, lineOrderShop{"saved", "SAVED", false}, stored(t, doc, lines[0]["lineId"]))
		require.Equal(t, before+3, writes)
	})

	t.Run("fieldPolicy", func(t *testing.T) {
		policies := map[string]*security.FieldPolicy{
			"line_order:read":  {AllowedFields: []string{"*"}, TableParts: map[string][]string{"goods": {"*", "-requested_article"}}},
			"line_order:write": {AllowedFields: []string{"*"}, TableParts: map[string][]string{"goods": {"*", "-requested_article"}}},
		}
		hidden := serveExtended(t, tenant, reg, models, admin(), policies)
		doc := write(t, call, "POST", base, 201, body{"number": "policy", "goods": []body{{"qty": 1, "requestedArticle": "oc-90"}}})
		masked := request(t, hidden, "GET", path(doc), 200, nil)
		assertLine(t, goods(masked)[0], "", "OC90", false)
		lineID := goods(masked)[0]["lineId"]
		saved := write(t, hidden, "PUT", path(doc), 200, body{"number": "policy", "version": doc["version"],
			"goods": []body{{"qty": 2, "lineId": lineID, "requestedArticle": ""}}})
		require.Equal(t, lineOrderShop{"oc-90", "OC90", false}, stored(t, doc, lineID))
		for _, tt := range []struct {
			name, method, path string
			give               body
		}{
			{"existing row", "PUT", path(doc), body{"qty": 2, "lineId": lineID, "requestedArticle": "changed"}},
			{"existing row repost", "PUT", path(doc) + "/repost", body{"qty": 2, "lineId": lineID, "requestedArticle": "changed"}},
			{"new row on update", "PUT", path(doc), body{"qty": 3, "requestedArticle": "new"}},
			{"new row on create", "POST", base, body{"qty": 3, "requestedArticle": "new"}},
		} {
			t.Run(tt.name, func(t *testing.T) {
				draft := body{"number": "policy", "goods": []body{tt.give}}
				if tt.method == "PUT" {
					draft["version"] = saved["version"]
				}
				write(t, hidden, tt.method, tt.path, 403, draft)
			})
		}
	})

	t.Run("rollback", func(t *testing.T) {
		doc := write(t, call, "POST", base, 201, body{"number": "rollback", "description": "original", "goods": []body{
			{"qty": 1, "requestedArticle": "oc-90"}, {"qty": 2, "requestedArticle": "two"},
		}})
		original := request(t, call, "GET", path(doc), 200, nil)
		first, second := goods(original)[0]["lineId"], goods(original)[1]["lineId"]
		write(t, call, "POST", base, 201, body{"number": "unique", "goods": []body{{"qty": 1, "requestedArticle": "UNIQUE"}}})
		for _, tt := range []struct {
			name, give string
			want       int
			field      string
		}{
			{"hook", "FAIL", 400, ""},
			{"validate", "INVALID", 400, ""},
			{"check", "BAD", 400, ""},
			{"unique", "UNIQUE", 409, "goods.requestedArticle"},
		} {
			t.Run(tt.name, func(t *testing.T) {
				result := write(t, call, "PUT", path(doc), tt.want, body{"number": "rollback", "description": "changed", "version": doc["version"],
					"goods": []body{{"qty": 99, "lineId": first, "requestedArticle": tt.give}, {"qty": 100, "requestedArticle": "new"}}})
				details, _ := result["details"].(body)
				if tt.field == "" {
					require.NotContains(t, details, "field")
				} else {
					require.Equal(t, tt.field, details["field"])
				}
				if tt.name == "validate" {
					require.Contains(t, result["message"], "Строка 1")
				}
				require.Equal(t, original, request(t, call, "GET", path(doc), 200, nil))
				require.Equal(t, 2, count(t, doc))
				require.Equal(t, "oc-90", stored(t, doc, first).RequestedArticle)
				require.Equal(t, "two", stored(t, doc, second).RequestedArticle)
			})
		}
	})

	t.Run("deleteMarked", func(t *testing.T) {
		doc := write(t, call, "POST", base, 201, body{"number": "delete", "goods": []body{{"qty": 1, "requestedArticle": "oc-90"}}})
		require.Equal(t, 1, count(t, doc))
		request(t, call, "POST", path(doc)+"/deletion-mark", 200, body{"marked": true})
		result, err := postgres.NewMarkedObjectsRepo(capture.registry, nil).DeleteMarked(docContext,
			[]domain.MarkedObjectRef{{EntityName: _lineOrderDefinition.Name, EntityID: id.MustParse(doc["id"].(string))}})
		require.NoError(t, err)
		require.Equal(t, 1, result.Deleted)
		var remains bool
		require.NoError(t, tenant.Pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM doc_line_orders__stock__shop WHERE line_id=$1)",
			goods(doc)[0]["lineId"]).Scan(&remains))
		require.False(t, remains)
	})

	t.Run("legacy", func(t *testing.T) {
		doc := request(t, call, "GET", path(legacy), 200, nil)
		require.Len(t, goods(doc), 1)
		assertLine(t, goods(doc)[0], "", "", false)
		require.Equal(t, 0, count(t, doc))
		plain := write(t, call, "POST", base, 201, body{"number": "plain", "goods": []body{{"qty": 2}}})
		require.Equal(t, 0, count(t, plain))
		rows := make([]body, postgres.MaxBindParameters/4+1)
		for i := range rows {
			rows[i] = body{"qty": i + 1, "requestedArticle": fmt.Sprintf("oc-%d", i)}
		}
		bulk := write(t, call, "POST", base, 201, body{"number": "bulk", "goods": rows})
		require.Equal(t, len(rows), count(t, bulk))
		read := goods(request(t, call, "GET", path(bulk), 200, nil))
		require.Len(t, read, len(rows))
		for i, row := range read {
			require.Equal(t, rows[i]["requestedArticle"], row["requestedArticle"])
			require.Equal(t, float64(i+1), row["qty"])
		}
	})

	t.Run("filters", func(t *testing.T) {
		doc := write(t, call, "POST", base, 201, body{"number": "filter", "goods": []body{{"qty": 999999, "requestedArticle": "oc-90"}}})
		rec := extendedRequest(router, "GET", "/meta/LineOrder/filters", "")
		require.Equal(t, 200, rec.Code)
		require.NotContains(t, rec.Body.String(), "goods.requestedArticle")
		require.Contains(t, rec.Body.String(), "goods.qty")
		filter := func(field string, value any) string {
			return base + "?filter=" + url.QueryEscape(fmt.Sprintf(`[{"field":%q,"operator":"eq","value":%v}]`, field, value))
		}
		request(t, call, "GET", filter("goods.requestedArticle", `"oc-90"`), 400, nil)
		matched := request(t, call, "GET", filter("goods.qty", 999999), 200, nil)
		items := matched["items"].([]any)
		require.Len(t, items, 1)
		require.Equal(t, doc["id"], items[0].(body)["id"])
	})
}
