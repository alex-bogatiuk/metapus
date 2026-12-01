//go:build integration

package main

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/numerator"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	coretenant "github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/filter"
	"github.com/alex-bogatiuk/metapus/internal/domain/posting"
	"github.com/alex-bogatiuk/metapus/internal/domain/security_profile"
	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/tenantdb"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
	"github.com/alex-bogatiuk/metapus/pkg/logger"
)

const (
	_visitPath    = "/document/visit-orders"
	_visitMeta    = "/meta/VisitOrder"
	_onlyPartPath = "/document/visit-notes"
)

type visitOrder struct {
	entity.Document
	Goods []visitGoods `db:"-" json:"goods" meta:"label:Товары"`
}

func (visitOrder) EntityDefinition() entity.Definition {
	return entity.Definition{Kind: entity.DocumentKind, Key: "visit_order", Name: "VisitOrder", Route: "visit-orders", Table: "doc_visit_orders",
		Parts: []entity.Part{{Key: "stock", Field: "goods"}}}
}
func (*visitOrder) GetDocumentType() string { return "VisitOrder" }

type visitGoods struct {
	LineID id.ID  `db:"line_id" json:"lineId"`
	LineNo int    `db:"line_no" json:"lineNo"`
	ItemID *id.ID `db:"item_id" json:"itemId,omitempty" meta:"ref:ext_brand"`
	Qty    int    `db:"qty" json:"qty" binding:"min=1"`
}

type visitOrderShopHeader struct {
	Memo string `db:"memo" json:"memo"`
}

type visitReason struct {
	LineID          id.ID  `db:"line_id" json:"lineId"`
	LineNo          int    `db:"line_no" json:"lineNo"`
	ItemID          *id.ID `db:"item_id" json:"itemId,omitempty" meta:"ref:ext_brand"`
	SuggestedItemID *id.ID `db:"suggested_item_id" json:"suggestedItemId,omitempty" meta:"ref:ext_brand"`
	Note            string `db:"visit_note" json:"visitNote" binding:"max=32"`
	Qty             int    `db:"qty" json:"qty"`
	Total           int    `db:"total" json:"total" meta:"calc:qty*2"`
	Computed        string `db:"computed" json:"computed" meta:"readOnly:true"`
}

func (r *visitReason) Validate(context.Context) error {
	if r.Note == "invalid" {
		return fmt.Errorf("reason rejected")
	}
	return nil
}

type visitAdvice struct {
	LineID id.ID  `db:"line_id" json:"lineId"`
	LineNo int    `db:"line_no" json:"lineNo"`
	ID     string `db:"id" json:"id"`
}

type visitPartReads struct{ count int }

func (c *visitPartReads) TraceQueryStart(ctx context.Context, _ *pgx.Conn, query pgx.TraceQueryStartData) context.Context {
	if strings.HasPrefix(query.SQL, "SELECT ") &&
		(strings.Contains(query.SQL, "FROM doc_visit_orders__shop__visit_reasons ") ||
			strings.Contains(query.SQL, "FROM doc_visit_orders__shop__visit_advice ")) {
		c.count++
	}
	return ctx
}

func (*visitPartReads) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

type visitNote struct{ entity.Document }

func (visitNote) EntityDefinition() entity.Definition {
	return entity.Definition{Kind: entity.DocumentKind, Key: "visit_note", Name: "VisitNote", Route: "visit-notes", Table: "doc_visit_notes"}
}
func (*visitNote) GetDocumentType() string { return "VisitNote" }

type visitNoteLine visitReason

type undeclaredVisit struct {
	entity.Document
	Unexpected []visitGoods `db:"-" json:"unexpected"`
}

func (undeclaredVisit) EntityDefinition() entity.Definition {
	return entity.Definition{Kind: entity.DocumentKind, Key: "undeclared_visit", Name: "UndeclaredVisit", Route: "undeclared-visits", Table: "doc_undeclared_visits"}
}
func (*undeclaredVisit) GetDocumentType() string { return "UndeclaredVisit" }

// visitMovements records the fixture's base goods quantities as transactional movements.
type visitMovements struct{}
type visitMovement struct {
	Doc id.ID
	Qty int
}

func (visitMovements) Name() string { return "visit_goods" }
func (r visitMovements) CollectMovements(_ context.Context, doc posting.Postable, set *posting.MovementSet) error {
	if order, ok := doc.(*visitOrder); ok {
		rows := make([]visitMovement, len(order.Goods))
		for i, line := range order.Goods {
			rows[i] = visitMovement{order.ID, line.Qty}
		}
		set.SetExtension(r.Name(), rows)
	}
	return nil
}
func (r visitMovements) RecordFromSet(ctx context.Context, set *posting.MovementSet) error {
	rows, ok := set.GetExtension(r.Name())
	if !ok {
		return nil
	}
	for _, row := range rows.([]visitMovement) {
		if _, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Exec(ctx,
			"INSERT INTO reg_visit_goods (document_id, qty) VALUES ($1,$2)", row.Doc, row.Qty); err != nil {
			return err
		}
	}
	return nil
}
func (visitMovements) ReverseMovements(ctx context.Context, docID id.ID, _ int) error {
	_, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Exec(ctx, "DELETE FROM reg_visit_goods WHERE document_id=$1", docID)
	return err
}

func TestAddOnPartExtension(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tenant := extensionTenant(t)
	ctx := context.Background()
	scaffoldCatalog(t, tenant, "ext_brand")
	scaffoldEntity(t, tenant, "visit_order", "document", "--migration-version=10002")
	scaffoldEntity(t, tenant, "visit_note", "document", "--migration-version=10003")
	_, err := tenant.Pool.Exec(ctx, `
  CREATE TABLE doc_visit_orders__shop (
   id UUID PRIMARY KEY REFERENCES doc_visit_orders(id) ON DELETE CASCADE,
   memo TEXT NOT NULL
  );
  CREATE TABLE doc_visit_orders__stock (
   line_id UUID PRIMARY KEY,
   line_no INT NOT NULL,
   document_id UUID NOT NULL REFERENCES doc_visit_orders(id) ON DELETE CASCADE,
   item_id UUID REFERENCES cat_ext_brands(id),
   qty INT NOT NULL CHECK (qty <> 99)
  );
  CREATE TABLE doc_visit_orders__stock__shop (
   line_id UUID PRIMARY KEY REFERENCES doc_visit_orders__stock(line_id) ON DELETE CASCADE,
   requested_article TEXT NOT NULL,
   normalized TEXT NOT NULL,
   fitment_checked BOOLEAN NOT NULL
  );
  CREATE TABLE doc_visit_orders__shop__visit_reasons (
   line_id UUID PRIMARY KEY,
   line_no INT NOT NULL,
   document_id UUID NOT NULL REFERENCES doc_visit_orders(id) ON DELETE CASCADE,
   item_id UUID CONSTRAINT reason_item REFERENCES cat_ext_brands(id),
   suggested_item_id UUID CONSTRAINT reason_suggestion REFERENCES cat_ext_brands(id),
   visit_note TEXT NOT NULL CHECK (visit_note <> 'check'),
   qty INT NOT NULL,
   total INT NOT NULL,
   computed TEXT NOT NULL
  );
  CREATE TABLE doc_visit_orders__shop__visit_advice (
   line_id UUID PRIMARY KEY,
   line_no INT NOT NULL,
   document_id UUID NOT NULL REFERENCES doc_visit_orders(id) ON DELETE CASCADE,
   id TEXT NOT NULL
  );
  CREATE TABLE doc_visit_notes__shop__visit_reasons (LIKE doc_visit_orders__shop__visit_reasons INCLUDING ALL);
  ALTER TABLE doc_visit_notes__shop__visit_reasons ADD FOREIGN KEY (document_id) REFERENCES doc_visit_notes(id) ON DELETE CASCADE;
  CREATE TABLE reg_visit_goods (document_id UUID NOT NULL, qty INT NOT NULL);
 `)
	require.NoError(t, err)

	type body = map[string]any
	type caller = func(method, path, body string) (int, map[string]any)
	admin := func() appctx.UserContext { return appctx.UserContext{UserID: id.New().String(), IsAdmin: true} }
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
		data["date"] = "2026-11-28T10:00:00Z"
		return request(t, call, method, path, want, data)
	}
	path := func(doc body) string { return _visitPath + "/" + doc["id"].(string) }
	reasons := func(doc body) []any { return doc["visitReasons"].([]any) }
	reason := func(doc body, i int) body { return reasons(doc)[i].(body) }
	stored := func(t *testing.T, doc body) []visitReason {
		t.Helper()
		rows, err := tenant.Pool.Query(ctx, "SELECT line_id,line_no,item_id,suggested_item_id,visit_note,qty,total,computed FROM doc_visit_orders__shop__visit_reasons WHERE document_id=$1 ORDER BY line_no", doc["id"])
		require.NoError(t, err)
		defer rows.Close()
		var result []visitReason
		for rows.Next() {
			var line visitReason
			require.NoError(t, rows.Scan(&line.LineID, &line.LineNo, &line.ItemID, &line.SuggestedItemID, &line.Note, &line.Qty, &line.Total, &line.Computed))
			result = append(result, line)
		}
		require.NoError(t, rows.Err())
		return result
	}

	var service *domain.BaseHeaderDocumentService[*visitOrder]
	var readPartInBaseHook func(*visitOrder)
	reg := v1.NewFactoryRegistry()
	reg.RegisterCatalog(v1.Catalog[extBrand](metadata.Presentation{}))
	engine := posting.NewEngine(nil, visitMovements{})
	engine.AddVisitor(visitMovements{})
	reg.RegisterDocument(v1.Document[visitOrder](metadata.Presentation{}).Configure(func(s *domain.BaseHeaderDocumentService[*visitOrder]) {
		service = s
		s.PostingEngine = engine
		readPart := func(_ context.Context, doc *visitOrder) error {
			if readPartInBaseHook != nil {
				readPartInBaseHook(doc)
			}
			return nil
		}
		s.GetHooks().OnBeforeCreate(readPart)
		s.GetHooks().OnBeforeUpdate(readPart)
	}))
	before := serveExtended(t, tenant, reg, []declaredModel{{visitOrder{}, (visitOrder{}).EntityDefinition()}}, admin(), nil)
	legacy := write(t, before, "POST", _visitPath, 201, body{"number": "legacy"})

	writes := 0
	previousComputed := ""
	addon := v1.AddPart[visitOrder, visitReason]("shop", "visit_reasons", "Причины обращения").
		OnWrite(func(_ context.Context, _ *visitOrder, lines []visitReason) error {
			writes++
			for i := range lines {
				line := &lines[i]
				if id.IsNil(line.LineID) {
					return apperror.NewInternal(fmt.Errorf("hook received an empty line_id"))
				}
				if line.Note == "hook" {
					return apperror.NewValidation("reason rejected by hook")
				}
				if line.Note == "changed" {
					previousComputed = line.Computed
				}
				line.Computed = strings.ToUpper(line.Note)
			}
			return nil
		})
	var headerPartCount int
	reg.RegisterExtension(v1.Extend[visitOrder, visitOrderShopHeader]("shop", "Shop").
		OnWrite(func(_ context.Context, order *visitOrder, _ *visitOrderShopHeader) error {
			headerPartCount = len(*addon.Of(order))
			return nil
		}))
	reg.RegisterExtension(v1.ExtendPart[visitOrder, visitGoods, lineOrderShop]("shop", "stock").
		OnWriteLine(func(_ context.Context, _ *visitOrder, _ *visitGoods, ext *lineOrderShop) error {
			ext.Normalized = normalizeProbe(ext.RequestedArticle)
			return nil
		}))
	// The absent part is registered first to exercise the inner restorer
	// even when the outer part already has an explicit value.
	advice := v1.AddPart[visitOrder, visitAdvice]("shop", "visit_advice", "Советы")
	reg.RegisterExtension(advice)
	reg.RegisterExtension(addon)
	reg.RegisterDocument(v1.Document[visitNote](metadata.Presentation{}))
	reg.RegisterExtension(v1.AddPart[visitNote, visitNoteLine]("shop", "visit_reasons", "Причины обращения"))
	var basisNote string
	reg.RegisterBasis(v1.Basis[visitOrder, visitNote]("Записка", func(_ context.Context, source *visitOrder, target *visitNote) error {
		basisNote = (*addon.Of(source))[0].Note
		target.Description = basisNote
		return nil
	}))
	capture := &captureExtensionMetadata{}
	routerConfig := v1.RouterConfig{
		Registry: reg, Numerator: numerator.Noop(), Logger: logger.Default(), PostingEngine: posting.NewEngine(nil),
		TenantManager: &tenantdb.Manager{}, ProfileProvider: security_profile.NewCachedProfileProvider(nil, time.Minute, 10),
		RouteModules: []v1.RouteModule{capture},
	}
	v1.NewRouter(routerConfig)
	principal := admin()
	router := extendedRouter(t, tenant, reg, capture.registry, nil, principal, nil)
	metaHandler := handlers.NewMetadataHandler(capture.registry)
	router.GET("/meta/:name", metaHandler.GetEntity)
	router.GET("/meta/:name/filters", metaHandler.GetEntityFilters)
	call := extendedJSON(t, router)
	docContext := tenant.Context(principal)
	brand := func(t *testing.T, name string) string {
		t.Helper()
		return request(t, call, "POST", "/catalog/"+extBrandDefinition.Route, 201, body{"name": name, "code": name})["id"].(string)
	}
	create := func(t *testing.T, name string, lines ...body) body {
		t.Helper()
		return write(t, call, "POST", _visitPath, 201, body{"number": name, "visitReasons": lines})
	}

	t.Run("create", func(t *testing.T) {
		item := brand(t, "create-item")
		doc := create(t, "create", body{"itemId": item, "visitNote": "first", "qty": 3}, body{"visitNote": "second", "qty": 2})
		require.Len(t, reasons(doc), 2)
		require.Equal(t, reasons(doc), reasons(request(t, call, "GET", path(doc), 200, nil)))
		rows := stored(t, doc)
		require.Len(t, rows, 2)
		require.Equal(t, item, rows[0].ItemID.String())
		require.Equal(t, body{"id": item, "name": "create-item", "code": "create-item"}, reason(doc, 0)["item"])
		for i, want := range []struct {
			computed string
			total    int
		}{{"FIRST", 6}, {"SECOND", 4}} {
			require.Equal(t, rows[i].LineID.String(), reason(doc, i)["lineId"])
			require.EqualValues(t, i+1, reason(doc, i)["lineNo"])
			require.Equal(t, i+1, rows[i].LineNo)
			require.Equal(t, want.computed, rows[i].Computed)
			require.Equal(t, want.computed, reason(doc, i)["computed"])
			require.EqualValues(t, want.total, reason(doc, i)["total"])
			require.Equal(t, want.total, rows[i].Total)
		}
		goDoc := &visitOrder{Document: entity.NewDocument()}
		goDoc.Number = "from-go"
		*addon.Of(goDoc) = []visitReason{{Note: "go"}, {Note: "go too"}}
		require.NoError(t, service.Create(docContext, goDoc))
		goRows := stored(t, body{"id": goDoc.ID})
		require.Len(t, goRows, 2)
		for i, line := range goRows {
			require.False(t, id.IsNil(line.LineID))
			require.Equal(t, (*addon.Of(goDoc))[i].LineID, line.LineID)
			require.Equal(t, strings.ToUpper(line.Note), line.Computed)
		}
	})

	t.Run("update", func(t *testing.T) {
		doc := create(t, "update", body{"visitNote": "keep", "qty": 1}, body{"visitNote": "drop"})
		foreign := create(t, "foreign", body{"visitNote": "foreign"})
		first, dropped, other := reason(doc, 0)["lineId"], reason(doc, 1)["lineId"], reason(foreign, 0)["lineId"]
		original := stored(t, doc)
		put := func(status int, data body) body {
			data["number"], data["version"] = "update", doc["version"]
			return write(t, call, "PUT", path(doc), status, data)
		}
		doc = put(200, body{})
		require.Equal(t, original, stored(t, doc))
		doc = put(200, body{"visitReasons": nil})
		require.Equal(t, original, stored(t, doc))
		doc = put(200, body{"visitReasons": []body{{"lineId": first, "visitNote": "changed", "qty": 4}, {"lineId": other, "visitNote": "replacement"}, {"visitNote": "new"}}})
		require.Len(t, reasons(doc), 3)
		require.Equal(t, first, reason(doc, 0)["lineId"])
		require.Equal(t, "KEEP", previousComputed)
		require.Equal(t, "CHANGED", reason(doc, 0)["computed"])
		require.EqualValues(t, 8, reason(doc, 0)["total"])
		require.Equal(t, reasons(doc), reasons(request(t, call, "GET", path(doc), 200, nil)))
		require.NotEqual(t, other, reason(doc, 1)["lineId"])
		require.NotEqual(t, reason(doc, 1)["lineId"], reason(doc, 2)["lineId"])
		for _, line := range stored(t, doc) {
			require.NotEqual(t, dropped, line.LineID.String())
		}
		put(400, body{"visitReasons": []body{{"visitNote": strings.Repeat("x", 33)}}})
		doc = put(200, body{"visitReasons": []body{}})
		require.Empty(t, reasons(doc))
		require.Empty(t, stored(t, doc))

		for _, tt := range []struct {
			name    string
			prepare func(id.ID, *visitOrder) error
			save    func(context.Context, *visitOrder) error
		}{
			{"Update", nil, service.Update},
			{"PostAndSave", func(_ id.ID, draft *visitOrder) error { return service.Update(docContext, draft) }, service.PostAndSave},
			{"UpdateAndRepost", func(docID id.ID, _ *visitOrder) error { return service.Post(docContext, docID) }, service.UpdateAndRepost},
		} {
			t.Run(tt.name, func(t *testing.T) {
				existing := create(t, "go-"+tt.name, body{"visitNote": "keep one", "qty": 5}, body{"visitNote": "keep two"})
				docID := id.MustParse(existing["id"].(string))
				dbDoc, err := service.GetByID(docContext, docID)
				require.NoError(t, err)
				if tt.prepare != nil {
					require.NoError(t, tt.prepare(docID, dbDoc))
					dbDoc, err = service.GetByID(docContext, docID)
					require.NoError(t, err)
				}
				old := stored(t, existing)
				require.Len(t, old, 2)
				reconstructed := &visitOrder{Document: dbDoc.Document, Goods: dbDoc.Goods}
				reconstructed.Extensions = nil

				basePartCount := -1
				headerPartCount = -1
				readPartInBaseHook = func(doc *visitOrder) { basePartCount = len(*addon.Of(doc)) }
				t.Cleanup(func() { readPartInBaseHook = nil })
				require.NoError(t, tt.save(docContext, reconstructed))
				require.Equal(t, len(old), basePartCount, "base hook sees restored rows")
				require.Equal(t, len(old), headerPartCount, "header hook sees restored rows")
				require.Equal(t, old, stored(t, existing))

				if reconstructed.IsPosted() {
					require.NoError(t, service.Unpost(docContext, docID))
					reconstructed, err = service.GetByID(docContext, docID)
					require.NoError(t, err)
				}
				*addon.Of(reconstructed) = []visitReason{}
				require.NoError(t, service.Update(docContext, reconstructed))
				require.Zero(t, basePartCount)
				require.Zero(t, headerPartCount)
				require.Empty(t, stored(t, existing))
			})
		}

		t.Run("restore inner part alongside explicit clear", func(t *testing.T) {
			existing := write(t, call, "POST", _visitPath, 201, body{
				"number":       "mixed-part-update",
				"visitReasons": []body{{"visitNote": "clear this"}},
				"visitAdvice":  []body{{"id": "A-1"}, {"id": "A-2"}},
			})
			docID := id.MustParse(existing["id"].(string))
			dbDoc, err := service.GetByID(docContext, docID)
			require.NoError(t, err)
			original := append([]visitAdvice(nil), (*advice.Of(dbDoc))...)
			require.Len(t, original, 2)
			reconstructed := &visitOrder{Document: dbDoc.Document, Goods: dbDoc.Goods}
			reconstructed.Extensions = nil
			*addon.Of(reconstructed) = []visitReason{}

			var adviceAtFirstHook []visitAdvice
			reasonsAtFirstHook := -1
			readPartInBaseHook = func(doc *visitOrder) {
				reasonsAtFirstHook = len(*addon.Of(doc))
				adviceAtFirstHook = append([]visitAdvice(nil), (*advice.Of(doc))...)
			}
			t.Cleanup(func() { readPartInBaseHook = nil })
			require.NoError(t, service.Update(docContext, reconstructed))
			require.Zero(t, reasonsAtFirstHook)
			require.Equal(t, original, adviceAtFirstHook)
			reloaded, err := service.GetByID(docContext, docID)
			require.NoError(t, err)
			require.Empty(t, *addon.Of(reloaded))
			require.Equal(t, original, *advice.Of(reloaded))
		})
	})

	t.Run("posting", func(t *testing.T) {
		doc := create(t, "posting", body{"visitNote": "original"})
		original, before := stored(t, doc), writes
		for _, tt := range []struct {
			give           string
			data           body
			posted, marked bool
		}{
			{"/post", nil, true, false}, {"/unpost", nil, false, false},
			{"/deletion-mark", body{"marked": true}, false, true}, {"/deletion-mark", body{"marked": false}, false, false},
		} {
			got := request(t, call, "POST", path(doc)+tt.give, 200, tt.data)
			require.Equal(t, tt.posted, got["posted"])
			require.Equal(t, tt.marked, got["deletionMark"])
			require.Equal(t, reasons(doc), reasons(got))
			require.Equal(t, original, stored(t, doc))
			require.Equal(t, before, writes)
		}
		immediate := write(t, call, "POST", _visitPath, 201, body{"number": "immediate", "postImmediately": true, "visitReasons": []body{{"visitNote": "immediate"}}})
		require.Equal(t, true, immediate["posted"])
		require.Equal(t, "IMMEDIATE", stored(t, immediate)[0].Computed)
		reposted := write(t, call, "PUT", path(immediate)+"/repost", 200, body{"number": "immediate", "version": immediate["version"],
			"visitReasons": []body{{"lineId": reason(immediate, 0)["lineId"], "visitNote": "reposted"}}})
		require.Equal(t, true, reposted["posted"])
		require.Equal(t, "REPOSTED", stored(t, immediate)[0].Computed)
		draft, err := service.GetByID(docContext, id.MustParse(doc["id"].(string)))
		require.NoError(t, err)
		require.Greater(t, draft.GetVersion(), 1)
		(*addon.Of(draft))[0].Note = "saved"
		require.NoError(t, service.PostAndSave(docContext, draft))
		require.True(t, draft.IsPosted())
		require.Equal(t, "SAVED", stored(t, doc)[0].Computed)
		require.Equal(t, before+3, writes)

		t.Run("new documents do not restore parts", func(t *testing.T) {
			reads := &visitPartReads{}
			cfg := tenant.Pool.Config()
			cfg.ConnConfig.Tracer = reads
			tracedPool, err := pgxpool.NewWithConfig(t.Context(), cfg)
			require.NoError(t, err)
			t.Cleanup(tracedPool.Close)
			tracedCtx := coretenant.WithTxManager(docContext, postgres.NewTxManagerFromRawPool(tracedPool))

			for _, tt := range []struct {
				name   string
				save   func(context.Context, *visitOrder) error
				posted bool
			}{
				{"Create", service.Create, false},
				{"PostAndSave", service.PostAndSave, true},
			} {
				t.Run(tt.name, func(t *testing.T) {
					fresh := &visitOrder{Document: entity.NewDocument()}
					fresh.Number = "new-no-restore-" + tt.name
					reads.count = 0
					require.NoError(t, tt.save(tracedCtx, fresh))
					require.Equal(t, tt.posted, fresh.IsPosted())
					require.Zero(t, reads.count, "new documents must not read stored parts")
					_, err := service.GetByID(tracedCtx, fresh.ID)
					require.NoError(t, err)
					require.Equal(t, 2, reads.count, "the tracer counts each registered own-part SELECT")
				})
			}
		})
	})

	t.Run("noBaseParts", func(t *testing.T) {
		doc := write(t, call, "POST", _onlyPartPath, 201, body{"number": "note", "visitReasons": []body{{"visitNote": "only"}}})
		url := _onlyPartPath + "/" + doc["id"].(string)
		require.Equal(t, reasons(doc), reasons(request(t, call, "GET", url, 200, nil)))
		updated := write(t, call, "PUT", url, 200, body{"number": "note", "version": doc["version"], "visitReasons": []body{{"lineId": reason(doc, 0)["lineId"], "visitNote": "updated"}}})
		require.Equal(t, "updated", reason(updated, 0)["visitNote"])
		require.Equal(t, reasons(updated), reasons(request(t, call, "GET", url, 200, nil)))
		require.Equal(t, reason(doc, 0)["lineId"], reason(updated, 0)["lineId"])
		meta := request(t, call, "GET", "/meta/VisitNote", 200, nil)
		require.Len(t, meta["tableParts"], 1)
		require.Equal(t, "visitReasons", meta["tableParts"].([]any)[0].(body)["name"])
	})

	t.Run("fieldPolicy", func(t *testing.T) {
		doc := create(t, "policy", body{"visitNote": "secret", "qty": 81237})
		policies := map[string]*security.FieldPolicy{
			"visit_order:read":  {AllowedFields: []string{"*"}, TableParts: map[string][]string{"visitReasons": {"*", "-visit_note"}}},
			"visit_order:write": {AllowedFields: []string{"*"}, TableParts: map[string][]string{"visitReasons": {"*", "-visit_note"}}},
		}
		reader := admin()
		hidden := extendedJSON(t, extendedRouter(t, tenant, reg, capture.registry, nil, reader, policies))
		read := request(t, hidden, "GET", path(doc), 200, nil)
		require.Equal(t, "", reason(read, 0)["visitNote"])
		rowID := reason(read, 0)["lineId"]
		saved := write(t, hidden, "PUT", path(doc), 200, body{"version": doc["version"], "number": "policy", "visitReasons": []body{{"lineId": rowID, "visitNote": "", "qty": 81237}}})
		require.Equal(t, "secret", stored(t, doc)[0].Note)
		require.Equal(t, "", reason(saved, 0)["visitNote"])
		for _, tt := range []struct {
			method, path string
			line         body
		}{
			{"PUT", path(doc), body{"lineId": rowID, "visitNote": "changed"}},
			{"PUT", path(doc), body{"visitNote": "new"}},
			{"POST", _visitPath, body{"visitNote": "new"}},
		} {
			give := body{"number": "policy", "visitReasons": []body{tt.line}}
			if tt.method == "PUT" {
				give["version"] = saved["version"]
			}
			result := write(t, hidden, tt.method, tt.path, 403, give)
			require.Equal(t, "visitReasons.visit_note", result["details"].(body)["field"])
		}
		basis := request(t, hidden, "GET", _onlyPartPath+"/based-on/visit_order/"+doc["id"].(string), 200, nil)
		require.Empty(t, basis["description"])
		require.Empty(t, basisNote)
		allowed := request(t, call, "GET", _onlyPartPath+"/based-on/visit_order/"+doc["id"].(string), 200, nil)
		require.Equal(t, "secret", allowed["description"])
		require.Equal(t, "secret", basisNote)
		hiddenCtx := security.WithFieldPolicies(tenant.Context(reader), policies)
		for _, prefix := range []string{"visit_reasons", "visitReasons"} {
			item := filter.Item{Field: prefix + ".visit_note", Operator: filter.Equal, Value: "secret"}
			encoded, err := json.Marshal([]filter.Item{item})
			require.NoError(t, err)
			request(t, hidden, "GET", _visitPath+"?filter="+url.QueryEscape(string(encoded)), 403, nil)
			_, err = service.ListIDs(hiddenCtx, domain.ListFilter{AdvancedFilters: []filter.Item{item}}, 100)
			require.ErrorContains(t, err, "restricted field")
		}
		item := filter.Item{Field: "visit_reasons.qty", Operator: filter.Equal, Value: 81237}
		encoded, err := json.Marshal([]filter.Item{item})
		require.NoError(t, err)
		result := request(t, hidden, "GET", _visitPath+"?filter="+url.QueryEscape(string(encoded)), 200, nil)
		require.Len(t, result["items"], 1)
		got, err := service.ListIDs(hiddenCtx, domain.ListFilter{AdvancedFilters: []filter.Item{item}}, 100)
		require.NoError(t, err)
		require.Equal(t, []id.ID{id.MustParse(doc["id"].(string))}, got)

		t.Run("stored line numbers and readable write-protected values", func(t *testing.T) {
			restricted := extendedJSON(t, extendedRouter(t, tenant, reg, capture.registry, nil, admin(), map[string]*security.FieldPolicy{
				"visit_order:read": {AllowedFields: []string{"*"}},
				"visit_order:write": {AllowedFields: []string{"*"}, TableParts: map[string][]string{
					"goods": {"*", "-line_no"}, "visitReasons": {"*", "-line_no", "-visit_note"},
				}},
			}))
			order := write(t, call, "POST", _visitPath, 201, body{"number": "line-policy",
				"goods":        []body{{"qty": 1}, {"qty": 2}},
				"visitReasons": []body{{"visitNote": "readable", "qty": 1}, {"qty": 2}},
			})
			read := request(t, restricted, "GET", path(order), 200, nil)
			require.Equal(t, "readable", reason(read, 0)["visitNote"])
			first, second := reason(read, 0)["lineId"], reason(read, 1)["lineId"]
			saved := write(t, restricted, "PUT", path(order), 200, body{"number": "line-policy", "version": order["version"],
				"visitReasons": []body{{"lineId": first, "visitNote": "readable", "qty": 3}, {"lineId": second, "qty": 2}},
			})
			require.Equal(t, "readable", reason(saved, 0)["visitNote"])
			require.EqualValues(t, 3, reason(saved, 0)["qty"])
			originalRows := stored(t, order)
			goods := saved["goods"].([]any)
			for _, tt := range []struct {
				name string
				give body
				want string
			}{
				{"reorder base", body{"goods": []body{
					{"lineId": goods[1].(body)["lineId"], "qty": 2}, {"lineId": goods[0].(body)["lineId"], "qty": 1},
				}}, "goods.line_no"},
				{"change readable", body{"visitReasons": []body{
					{"lineId": first, "visitNote": "changed", "qty": 3}, {"lineId": second, "qty": 2},
				}}, "visitReasons.visit_note"},
				{"clear readable", body{"visitReasons": []body{
					{"lineId": first, "visitNote": "", "qty": 3}, {"lineId": second, "qty": 2},
				}}, "visitReasons.visit_note"},
				{"reorder add-on", body{"visitReasons": []body{
					{"lineId": second, "qty": 2}, {"lineId": first, "visitNote": "readable", "qty": 3},
				}}, "visitReasons.line_no"},
			} {
				t.Run(tt.name, func(t *testing.T) {
					tt.give["number"], tt.give["version"] = "line-policy", saved["version"]
					refused := write(t, restricted, "PUT", path(order), 403, tt.give)
					require.Equal(t, tt.want, refused["details"].(body)["field"])
					require.Equal(t, goods, request(t, call, "GET", path(order), 200, nil)["goods"])
					require.Equal(t, originalRows, stored(t, order))
				})
			}
			fresh := write(t, restricted, "POST", _visitPath, 201, body{"number": "new-line-policy",
				"goods": []body{{"qty": 1}, {"qty": 2}}, "visitReasons": []body{{"qty": 1}, {"qty": 2}},
			})
			require.EqualValues(t, 2, fresh["goods"].([]any)[1].(body)["lineNo"])
			require.EqualValues(t, 2, reason(fresh, 1)["lineNo"])
		})

		t.Run("application id on new rows", func(t *testing.T) {
			restricted := extendedJSON(t, extendedRouter(t, tenant, reg, capture.registry, nil, admin(), map[string]*security.FieldPolicy{
				"visit_order:write": {AllowedFields: []string{"*"}, TableParts: map[string][]string{"visitAdvice": {"*", "-id"}}},
			}))
			existing := write(t, call, "POST", _visitPath, 201, body{
				"number": "advice-id-control", "visitAdvice": []body{{"id": "client-code"}},
			})
			require.Equal(t, "client-code", existing["visitAdvice"].([]any)[0].(body)["id"])
			for _, tt := range []struct {
				method string
				path   string
				give   body
			}{
				{"POST", _visitPath, body{"number": "advice-id-create"}},
				{"PUT", path(existing), body{"number": "advice-id-update", "version": existing["version"]}},
			} {
				t.Run(tt.method, func(t *testing.T) {
					tt.give["visitAdvice"] = []body{{"id": "forbidden-code"}}
					result := write(t, restricted, tt.method, tt.path, 403, tt.give)
					require.Equal(t, "visitAdvice.id", result["details"].(body)["field"])
				})
			}
		})
	})

	t.Run("rollback", func(t *testing.T) {
		doc := write(t, call, "POST", _visitPath, 201, body{"number": "rollback", "description": "original",
			"goods": []body{{"qty": 2, "requestedArticle": "oc-90"}}, "visitReasons": []body{{"visitNote": "original", "qty": 1}}})
		original := request(t, call, "GET", path(doc), 200, nil)
		originalReasons := stored(t, doc)
		for _, tt := range []struct {
			name, note string
			qty        int
			suggested  string
			field      string
		}{
			{"hook", "hook", 3, "", ""}, {"validate", "invalid", 3, "", ""}, {"part check", "check", 3, "", ""},
			{"base check", "changed", 99, "", ""},
			{"named foreign key", "fk", 3, id.New().String(), "visitReasons.suggestedItemId"},
		} {
			t.Run(tt.name, func(t *testing.T) {
				line := body{"lineId": reason(doc, 0)["lineId"], "visitNote": tt.note, "qty": 5}
				if tt.suggested != "" {
					line["suggestedItemId"] = tt.suggested
				}
				status := 400
				if tt.field != "" {
					status = 422
				}
				result := write(t, call, "PUT", path(doc), status, body{"number": "rollback", "description": "changed", "version": doc["version"],
					"goods": []body{{"qty": tt.qty}}, "visitReasons": []body{line}})
				if tt.field != "" {
					require.Equal(t, "INVALID_REFERENCE", result["code"])
					require.Equal(t, tt.field, result["details"].(body)["field"])
				}
				require.Equal(t, original, request(t, call, "GET", path(doc), 200, nil))
				require.Equal(t, originalReasons, stored(t, doc))
			})
		}
		posted := request(t, call, "POST", path(doc)+"/post", 200, nil)
		mov := func() []int {
			rows, err := tenant.Pool.Query(ctx, "SELECT qty FROM reg_visit_goods WHERE document_id=$1 ORDER BY qty", doc["id"])
			require.NoError(t, err)
			defer rows.Close()
			var quantities []int
			for rows.Next() {
				var qty int
				require.NoError(t, rows.Scan(&qty))
				quantities = append(quantities, qty)
			}
			require.NoError(t, rows.Err())
			return quantities
		}
		require.Equal(t, []int{2}, mov())
		write(t, call, "PUT", path(doc)+"/repost", 400, body{"number": "rollback", "description": "changed", "version": posted["version"],
			"goods":        []body{{"lineId": posted["goods"].([]any)[0].(body)["lineId"], "qty": 3, "requestedArticle": "new"}},
			"visitReasons": []body{{"lineId": reason(doc, 0)["lineId"], "visitNote": "check"}}})
		require.Equal(t, posted, request(t, call, "GET", path(doc), 200, nil))
		require.Equal(t, originalReasons, stored(t, doc))
		require.Equal(t, []int{2}, mov())
	})

	t.Run("references", func(t *testing.T) {
		item := brand(t, "delete-item")
		doc := create(t, "ref-only", body{"itemId": item}, body{"itemId": item})
		readCtx := readaccess.WithService(docContext, postgres.NewAuthorizedReadService(capture.registry, nil))
		target := domain.MarkedObjectRef{EntityName: extBrandDefinition.Name, EntityID: id.MustParse(item)}
		order := domain.MarkedObjectRef{EntityName: "VisitOrder", EntityID: id.MustParse(doc["id"].(string))}
		refs, err := postgres.NewRefFinderRepo(capture.registry).FindReferences(readCtx, domain.FindReferencesRequest{EntityName: target.EntityName, EntityID: target.EntityID})
		require.NoError(t, err)
		require.Len(t, refs, 1)
		require.Equal(t, order.EntityID, refs[0].SourceID)
		require.Equal(t, order.EntityName, refs[0].SourceEntityName)
		require.Equal(t, "visitReasons.itemId", refs[0].SourceField)
		request(t, call, "POST", "/catalog/"+extBrandDefinition.Route+"/"+item+"/deletion-mark", 200, body{"marked": true})
		deleter := postgres.NewMarkedObjectsRepo(capture.registry, nil)
		plan, err := deleter.PlanDeletion(readCtx, []domain.MarkedObjectRef{target})
		require.NoError(t, err)
		require.Len(t, plan.Items, 1)
		marked := plan.Items[0]
		require.Equal(t, domain.BlockLiveReference, marked.Reason)
		require.Equal(t, 1, marked.LiveRefCount)
		require.Len(t, marked.References, 1)
		require.Equal(t, order.EntityID, marked.BlockedBy.SourceID)
		require.Equal(t, order.EntityName, marked.BlockedBy.SourceEntityName)
		require.Equal(t, "visitReasons.itemId", marked.BlockedBy.SourceField)
		skipped, err := deleter.DeleteMarked(readCtx, []domain.MarkedObjectRef{target})
		require.NoError(t, err)
		require.Equal(t, 1, skipped.Skipped)
		require.Equal(t, 0, skipped.Deleted)
		request(t, call, "GET", "/catalog/"+extBrandDefinition.Route+"/"+item, 200, nil)
		request(t, call, "POST", path(doc)+"/deletion-mark", 200, body{"marked": true})
		deleted, err := deleter.DeleteMarked(readCtx, []domain.MarkedObjectRef{target, order})
		require.NoError(t, err)
		require.Equal(t, 2, deleted.Deleted)
		require.Empty(t, stored(t, doc))
		request(t, call, "GET", "/catalog/"+extBrandDefinition.Route+"/"+item, 404, nil)
		request(t, call, "GET", path(doc), 404, nil)
	})

	t.Run("filters", func(t *testing.T) {
		rec := extendedRequest(router, "GET", _visitMeta+"/filters", "")
		require.Equal(t, 200, rec.Code)
		var meta []metadata.FilterFieldMeta
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &meta))
		require.Condition(t, func() bool {
			for _, field := range meta {
				if field.Key == "visitReasons.itemId" && field.Group == "Причины обращения" && field.FieldType == "reference" {
					return true
				}
			}
			return false
		})

		item := brand(t, "filter-item")
		other := brand(t, "filter-other")
		empty := create(t, "filter-empty")
		linked := write(t, call, "POST", _visitPath, 201, body{"number": "filter-linked", "goods": []body{{"itemId": item, "qty": 1}},
			"visitReasons": []body{{"itemId": item, "suggestedItemId": other}}})
		mixed := write(t, call, "POST", _visitPath, 201, body{"number": "filter-mixed", "goods": []body{{"itemId": item, "qty": 1}, {"qty": 1}},
			"visitReasons": []body{{"itemId": item}, {"visitNote": "text"}}})
		different := write(t, call, "POST", _visitPath, 201, body{"number": "filter-other", "goods": []body{{"itemId": other, "qty": 1}},
			"visitReasons": []body{{"itemId": other}}})
		query := func(field string, op filter.ComparisonType, value any) []any {
			t.Helper()
			encoded, err := json.Marshal([]filter.Item{
				{Field: "number", Operator: filter.InList, Value: []string{"filter-empty", "filter-linked", "filter-mixed", "filter-other"}},
				{Field: field, Operator: op, Value: value},
			})
			require.NoError(t, err)
			got := request(t, call, "GET", _visitPath+"?filter="+url.QueryEscape(string(encoded)), 200, nil)
			rows := got["items"].([]any)
			ids := make([]any, 0, len(rows))
			for _, row := range rows {
				require.NotContains(t, row, "visitReasons")
				ids = append(ids, row.(body)["id"])
			}
			return ids
		}
		for _, tt := range []struct {
			op   filter.ComparisonType
			give any
			want []any
		}{
			{filter.Equal, item, []any{linked["id"], mixed["id"]}},
			{filter.NotEqual, item, []any{empty["id"], different["id"]}},
			{filter.IsNull, nil, []any{mixed["id"]}},
			{filter.IsNotNull, nil, []any{empty["id"], linked["id"], different["id"]}},
		} {
			for _, field := range []string{"visit_reasons.item_id", "visitReasons.item_id", "goods.item_id"} {
				require.ElementsMatch(t, tt.want, query(field, tt.op, tt.give), "%s %s", field, tt.op)
			}
		}
		require.Equal(t, []any{linked["id"]}, query("visit_reasons.suggested_item_id", filter.Equal, other))
	})

	t.Run("legacy", func(t *testing.T) {
		require.Equal(t, []any{}, reasons(request(t, call, "GET", path(legacy), 200, nil)))
		rows := make([]body, postgres.MaxBindParameters/9+1)
		for i := range rows {
			rows[i] = body{"visitNote": fmt.Sprintf("row %d", i)}
		}
		bulk := create(t, "bulk", rows...)
		require.Len(t, stored(t, bulk), len(rows))
		read := request(t, call, "GET", path(bulk), 200, nil)
		require.Len(t, reasons(read), len(rows))
		for i, want := range rows {
			require.Equal(t, want["visitNote"], reason(read, i)["visitNote"])
			require.EqualValues(t, i+1, reason(read, i)["lineNo"])
		}
	})

	t.Run("metadata", func(t *testing.T) {
		got := request(t, call, "GET", _visitMeta, 200, nil)
		parts := got["tableParts"].([]any)
		require.Len(t, parts, 3)
		require.Equal(t, "goods", parts[0].(body)["name"])
		require.Equal(t, "visitAdvice", parts[1].(body)["name"])
		addon := parts[2].(body)
		require.Equal(t, "visitReasons", addon["name"])
		require.Equal(t, "Причины обращения", addon["label"])
		require.NotContains(t, addon, "sqlTable")
		fields := make(map[string]body)
		for _, column := range addon["columns"].([]any) {
			fields[column.(body)["name"].(string)] = column.(body)
		}
		require.Len(t, fields, 8)
		require.Equal(t, "ext_brand", fields["itemId"]["referenceType"])
		require.Equal(t, "qty*2", fields["total"]["calc"])
		require.Equal(t, true, fields["computed"]["readOnly"])
		def, ok := capture.registry.Get("VisitOrder")
		require.True(t, ok)
		require.Equal(t, "doc_visit_orders__shop__visit_advice", def.TableParts[1].SQLTable)
		require.Equal(t, "doc_visit_orders__shop__visit_reasons", def.TableParts[2].SQLTable)

		invalid := v1.NewFactoryRegistry()
		invalid.RegisterDocument(v1.Document[undeclaredVisit](metadata.Presentation{}))
		cfg := routerConfig
		cfg.Registry, cfg.PostingEngine = invalid, posting.NewEngine(nil)
		require.PanicsWithError(t, `entity "UndeclaredVisit": collection "unexpected" must be declared in Definition.Parts or DerivedParts`, func() { v1.NewRouter(cfg) })
	})

	t.Run("copy", func(t *testing.T) {
		source := create(t, "copy-source", body{"visitNote": "one", "qty": 2}, body{"visitNote": "two", "qty": 3})
		old := stored(t, source)
		copied := create(t, "copy-dest", body{"lineId": reason(source, 0)["lineId"], "visitNote": "one", "qty": 2},
			body{"lineId": reason(source, 1)["lineId"], "visitNote": "two", "qty": 3})
		rows := stored(t, copied)
		require.Len(t, rows, 2)
		for i, row := range rows {
			require.NotEqual(t, old[i].LineID, row.LineID)
			require.Equal(t, old[i].Note, row.Note)
			require.Equal(t, old[i].Total, row.Total)
		}
		require.Equal(t, old, stored(t, source))
	})
}
