//go:build integration

package v1

import (
	"context"
	"fmt"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/application/registerimport"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	"github.com/alex-bogatiuk/metapus/internal/domain/posting"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/registerreport"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/numerator"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/compiler"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/migration"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/register_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

func TestFieldOptionsHTTP(t *testing.T) {
	type extra struct {
		Link entity.TypedRef `db:"link" json:"link" meta:"refs:pair_cat,option:details"`
	}
	type detail struct {
		Lot string `db:"lot" json:"lot" meta:"option:details"`
	}
	type note struct {
		LineID  id.ID  `db:"line_id" json:"lineId" meta:"type:id"`
		LineNo  int    `db:"line_no" json:"lineNo"`
		Comment string `db:"comment" json:"comment" meta:"option:details"`
	}
	type move struct {
		entity.MovementBase
		Lot   string         `db:"lot" json:"lot" register:"dimension" meta:"option:details"`
		Units types.Quantity `db:"units" json:"units" register:"resource"`
	}
	reg := accumulation.New[move](accumulation.Definition{Key: "lots", Label: "Lots", Table: "reg_lots", Kind: accumulation.Balances})
	var factories *FactoryRegistry
	f := newPairFixture(t, func(r *FactoryRegistry) {
		factories = r
		RegisterInLayer(r, RegistrationLayer{Kind: LayerBase}, func(r *FactoryRegistry) {
			DeclareOption(r, options.NewOption("details", "Детализация"))
			r.RegisterAccumulation(reg)
			r.RegisterDataset(registerreport.Dataset("lots-report", "Lots", reg, schema.ViewBalances))
			r.RegisterDataset(registerreport.Dataset("lots-periods", "Lots Periods", reg, schema.ViewBalancesAndTurnovers))
			r.RegisterDataset(registerreport.Dataset("lots-movements", "Lots Movements", reg, schema.ViewMovements))
		})
		r.RegisterExtension(Extend[pairDoc, extra]("shop", "Shop"))
		r.RegisterExtension(ExtendPart[pairDoc, pairLine, detail]("shop", "lines"))
		r.RegisterExtension(AddPart[pairDoc, note]("shop", "notes", "Notes"))
	})
	registerMetaRoutes(f.router.Group(""), f.meta)
	recID := id.New()
	_, err := f.db.Pool.Exec(f.ctx, `
 CREATE TABLE doc_pair__shop(id uuid PRIMARY KEY REFERENCES doc_pair ON DELETE CASCADE,link_type text,link_id uuid);
 CREATE TABLE doc_pair__lines__shop(line_id uuid PRIMARY KEY REFERENCES doc_pair__lines ON DELETE CASCADE,lot text);
 CREATE TABLE doc_pair__shop__notes(document_id uuid REFERENCES doc_pair ON DELETE CASCADE,line_id uuid PRIMARY KEY,line_no integer,comment text);`+migration.AccumulationDDL(reg.Schema()))
	require.NoError(t, err)
	// A statement with parameters runs alone: the extended protocol takes one command.
	_, err = f.db.Pool.Exec(f.ctx, `
 INSERT INTO reg_lots_movements(line_id, recorder_id, recorder_type, recorder_version, period, record_type, lot, units, created_at)
 VALUES ($1,$2,'PairDoc',1,$3,'receipt','L1',10000,$3),($4,$2,'PairDoc',1,$3,'receipt','L2',20000,$3);`,
		id.New(), recID, time.Date(2026, 10, 10, 12, 0, 0, 0, time.UTC), id.New())
	require.NoError(t, err)
	call := func(method, path, body string, status int) string {
		req := httptest.NewRequestWithContext(f.ctx, method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", id.New().String())
		w := httptest.NewRecorder()
		f.router.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, w.Body.String())
		return w.Body.String()
	}
	set := func(enabled bool) {
		_, err := f.db.Pool.Exec(f.ctx, "INSERT INTO sys_functional_options(key,enabled) VALUES('details',$1) ON CONFLICT(key) DO UPDATE SET enabled=excluded.enabled", enabled)
		require.NoError(t, err)
	}
	reports := NewReportCompiler(factories, f.meta, nil)
	check := func(enabled bool) {
		for _, path := range []string{"/meta/pair_doc", "/meta/pair_doc/filters", "/meta/lots", "/meta/lots/filters"} {
			body := call("GET", path, "", 200)
			if path == "/meta/pair_doc" {
				var payload map[string]any
				require.NoError(t, json.Unmarshal([]byte(body), &payload))
				if enabled {
					require.NotContains(t, payload, "disabledFields")
				} else {
					require.ElementsMatch(t, []string{"link", "lines.lot", "notes.comment"}, payload["disabledFields"])
				}
				delete(payload, "disabledFields")
				raw, err := json.Marshal(payload)
				require.NoError(t, err)
				body = string(raw)
			}
			// Scalar fields extending a base line are not filterable.
			if path != "/meta/pair_doc/filters" {
				require.Equal(t, enabled, strings.Contains(body, `"lot"`), path+" "+body)
			}
			if strings.Contains(path, "pair_doc") {
				for _, field := range []string{"link", "comment"} {
					require.Equal(t, enabled, strings.Contains(body, field), path+" "+body)
				}
			}
		}
		meta, err := reports.ReadableMeta(f.ctx, "lots-report")
		require.NoError(t, err)
		result, err := reports.Execute(f.ctx, compiler.QueryRequest{Dataset: "lots-report"})
		require.NoError(t, err)
		if enabled {
			require.Len(t, result.Items, 2)
		} else {
			require.Len(t, result.Items, 1)
			require.NotContains(t, result.Items[0], "lot")
			require.Equal(t, "3", result.Items[0]["units"])
		}
		var columns []string
		for _, c := range meta.Columns {
			columns = append(columns, c.Key)
		}
		require.Contains(t, columns, "units")
		require.Equal(t, enabled, strings.Contains(strings.Join(columns, ","), "lot"))
		for _, q := range []compiler.QueryRequest{
			{Dataset: "lots-report", Select: []string{"lot"}},
			{Dataset: "lots-report", Select: []string{"units"}, Filters: map[string]any{"lot": "L1"}},
			{Dataset: "lots-report", Select: []string{"units"}, OrderBy: "lot"},
			{Dataset: "lots-periods", Select: []string{"lot"}},
			{Dataset: "lots-periods", Select: []string{"units_closing"}, Filters: map[string]any{"lot": "L1"}},
			{Dataset: "lots-periods", Select: []string{"units_closing"}, OrderBy: "lot"},
			{Dataset: "lots-movements", Select: []string{"lot"}},
			{Dataset: "lots-movements", Select: []string{"units"}, Filters: map[string]any{"lot": "L1"}},
			{Dataset: "lots-movements", Select: []string{"units"}, OrderBy: "lot"},
		} {
			_, err := reports.BuildQuery(f.ctx, q)
			if enabled {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
		}
		// ViewBalancesAndTurnovers and ViewMovements also hide lot and collapse/omit it when OFF.
		periodMeta, err := reports.ReadableMeta(f.ctx, "lots-periods")
		require.NoError(t, err)
		var periodCols []string
		for _, c := range periodMeta.Columns {
			periodCols = append(periodCols, c.Key)
		}
		require.Equal(t, enabled, strings.Contains(strings.Join(periodCols, ","), "lot"))
		periodRes, err := reports.Execute(f.ctx, compiler.QueryRequest{Dataset: "lots-periods"})
		require.NoError(t, err)
		if enabled {
			require.Len(t, periodRes.Items, 2)
		} else {
			require.Len(t, periodRes.Items, 1)
			require.NotContains(t, periodRes.Items[0], "lot")
			require.Equal(t, "3", periodRes.Items[0]["units_closing"])
		}

		moveMeta, err := reports.ReadableMeta(f.ctx, "lots-movements")
		require.NoError(t, err)
		var moveCols []string
		for _, c := range moveMeta.Columns {
			moveCols = append(moveCols, c.Key)
		}
		require.Equal(t, enabled, strings.Contains(strings.Join(moveCols, ","), "lot"))
		moveRes, err := reports.Execute(f.ctx, compiler.QueryRequest{Dataset: "lots-movements"})
		require.NoError(t, err)
		require.Len(t, moveRes.Items, 2)
		for _, row := range moveRes.Items {
			_, hasLot := row["lot"]
			require.Equal(t, enabled, hasLot)
		}
	}
	check(false)
	pair, err := json.Marshal(f.target)
	require.NoError(t, err)
	body := fmt.Sprintf(`{"number":"X","date":"2026-10-10T00:00:00Z","link":%s,"lines":[{"lot":"lot-a"}],"notes":[{"comment":"comment-a"}]}`, pair)
	call("POST", "/docs", body, 403)
	set(true)
	check(true)
	created := call("POST", "/docs", body, 201)
	var doc pairDoc
	require.NoError(t, json.Unmarshal([]byte(created), &doc))
	path := "/docs/" + doc.ID.String()
	set(false)
	check(false)
	hidden := call("GET", path, "", 200)
	for _, value := range []string{"lot-a", "comment-a", f.target.ID.String(), "linkDisplay"} {
		require.NotContains(t, hidden, value)
	}
	update := fmt.Sprintf(`{"version":1,"date":"2026-10-10T00:00:00Z","lines":[{"lineId":%q}]}`, doc.Lines[0].LineID)
	call("PUT", path, strings.Replace(update, `"lineId"`, `"lot":"changed","lineId"`, 1), 403)
	call("PUT", path, update, 200)
	set(true)
	read := call("GET", path, "", 200)
	for _, value := range []string{"lot-a", "comment-a", f.target.ID.String(), "linkDisplay"} {
		require.Contains(t, read, value)
	}
}

func TestFieldOptionsBaseAndInformation(t *testing.T) {
	type record struct {
		information.RecordBase
		Lot   string `db:"lot" register:"dimension" meta:"option:details"`
		Value string `db:"value" register:"resource"`
	}
	independent := information.New[record](information.Definition{Key: "prices", Label: "Prices", Table: "reg_prices", Mode: information.Independent, Periodicity: information.NonPeriodic, Import: true})
	reg := information.New[record](information.Definition{Key: "labels", Label: "Labels", Table: "reg_labels", Mode: information.Recorder, Periodicity: information.NonPeriodic})
	var factories *FactoryRegistry
	f := newPairFixture(t, func(r *FactoryRegistry) {
		factories = r
		RegisterInLayer(r, RegistrationLayer{Kind: LayerBase}, func(r *FactoryRegistry) {
			DeclareOption(r, options.NewOption("details", "Детализация"))
			r.RegisterCatalog(Catalog[optionItem](metadata.Presentation{}))
			r.RegisterDocument(Document[optionReceipt](metadata.Presentation{}))
			r.RegisterInformation(reg)
			r.RegisterInformation(independent)
		})
	})
	ctx, err := factories.fieldOptions.Bind(f.ctx)
	require.NoError(t, err)
	loadable := func(ctx context.Context) []registerimport.Register {
		action, err := factories.processings.Lookup(ctx, registerimport.Key, "registers")
		require.NoError(t, err)
		result, err := action.Preview(ctx, json.RawMessage("{}"))
		require.NoError(t, err)
		var registers []registerimport.Register
		require.NoError(t, json.Unmarshal(result.Data, &registers))
		return registers
	}
	require.Empty(t, loadable(ctx))
	catalogImport := &importer[optionItem, *optionItem]{def: autoProbeDefinition, fields: []importField{{name: "name"}, {name: "article"}}}
	require.Equal(t, []importField{{name: "name"}}, catalogImport.visible(ctx).fields)
	_, err = f.db.Pool.Exec(f.ctx, "INSERT INTO sys_functional_options(key,enabled) VALUES('details',true)")
	require.NoError(t, err)
	enabled, err := factories.fieldOptions.Bind(f.ctx)
	require.NoError(t, err)
	require.Len(t, loadable(enabled), 1)
	require.Len(t, catalogImport.visible(enabled).fields, 2)
	view := f.meta.VisibleFields(options.HiddenFields(ctx))
	catalog, ok := view.Get("auto_probe")
	require.True(t, ok)
	require.NotContains(t, fmt.Sprint(catalog.Fields), "article")
	require.Empty(t, catalog.PreviewFields)
	original, _ := f.meta.Get("auto_probe")
	require.Contains(t, fmt.Sprint(original.Fields), "article")
	require.NotEmpty(t, original.PreviewFields)
	stored := optionReceipt{Store: "A", Items: []optionLine{{LineID: id.New(), Lot: "L1"}}}
	read := security.GetFieldPolicy(ctx, "auto_receipt", "read")
	write := security.GetFieldPolicy(ctx, "auto_receipt", "write")
	edited := security.ProjectForRead(&stored, read)
	require.Empty(t, edited.Store)
	require.Empty(t, edited.Items[0].Lot)
	require.Error(t, security.ValidateCreate(&stored, write))
	require.Error(t, security.ValidateListQueryReadPolicy[*optionReceipt](read, "", "date", "", nil, []string{"items.lot_code"}))
	security.RestoreMaskedFields(&stored, edited, read, write)
	require.Equal(t, "A", edited.Store)
	require.Equal(t, "L1", edited.Items[0].Lot)
	_, err = f.db.Pool.Exec(ctx, migration.InformationDDL(reg.Schema()))
	require.NoError(t, err)
	rec := &record{RecordBase: information.RecordBase{RecorderID: id.New(), RecorderType: "PairDoc"}, Lot: "old-lot", Value: "text"}
	require.NoError(t, register_repo.NewInformationStore().InsertRecords(ctx, reg.Schema(), []information.Record{rec}))
	reader, ok := readaccess.FromContext(ctx)
	require.True(t, ok)
	rows, err := reader.ReadMovements(ctx, "pair_doc", rec.RecorderID, postgres.ReadSnapshot, func(context.Context, id.ID) error { return nil }, []entity.MovementProvider{reg}, nil)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, map[string]any{"value": "text"}, rows[0].Data)
	require.Len(t, rows[0].Columns, 1)
	raw, err := reg.RecordsOf(ctx, rec.RecorderID)
	require.NoError(t, err)
	require.Equal(t, "old-lot", raw[0].Lot)
}

type optionBaseDoc struct {
	entity.Document
	Store string       `db:"store" json:"store" meta:"option:details"`
	Items []optionLine `db:"-" json:"items"`
}

func (optionBaseDoc) EntityDefinition() entity.Definition {
	return entity.Definition{
		Kind:  entity.DocumentKind,
		Key:   "opt_base_doc",
		Name:  "OptBaseDoc",
		Table: "doc_opt_base",
		Route: "opt-base-docs",
		Parts: []entity.Part{{Key: "goods", Field: "items"}},
	}
}
func (*optionBaseDoc) GetDocumentType() string { return "OptBaseDoc" }

func TestFieldOptionsBaseEntitiesOverHTTPAndTenantIsolation(t *testing.T) {
	type lotMove struct {
		entity.MovementBase
		Lot   string         `db:"lot" json:"lot" register:"dimension" meta:"option:details"`
		Units types.Quantity `db:"units" json:"units" register:"resource"`
	}
	reg := accumulation.New[lotMove](accumulation.Definition{Key: "iso_lots", Label: "Lots", Table: "reg_iso_lots", Kind: accumulation.Balances})
	factories := NewFactoryRegistry()
	var catReg CatalogRegistration
	var docReg DocumentRegistration
	RegisterInLayer(factories, RegistrationLayer{Kind: LayerBase}, func(r *FactoryRegistry) {
		DeclareOption(r, options.NewOption("details", "Детализация"))
		catReg = Catalog[optionItem](metadata.Presentation{Singular: "Позиция", Plural: "Позиции"})
		docReg = Document[optionBaseDoc](metadata.Presentation{Singular: "Приход", Plural: "Приходы"})
		r.RegisterCatalog(catReg)
		r.RegisterDocument(docReg)
		r.RegisterAccumulation(reg)
		r.RegisterDataset(registerreport.Dataset("iso-lots", "Lots", reg, schema.ViewBalances))
	})
	ResolvePoints(factories)
	factories.ResolveMetadata()

	meta := BuildReadRegistry(factories)
	engine := posting.NewEngine(postgres.NewDocLocker())
	catHandler := catReg.Build(CatalogDeps{BaseHandler: handlers.NewBaseHandler(), Numerator: numerator.New()})
	docHandler := docReg.Build(DocumentDeps{BaseHandler: handlers.NewBaseHandler(), PostingEngine: engine, Numerator: numerator.New()})
	reports := NewReportCompiler(factories, meta, nil)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(middleware.ErrorHandler(), factories.applyFieldOptions, func(c *gin.Context) {
		perms := map[string]struct{}{
			"cat:read": {}, "cat:create": {}, "cat:update": {},
			"doc:read": {}, "doc:create": {}, "doc:update": {}, "doc:export": {},
		}
		c.Set("permissions_set", perms)
		c.Next()
	})
	registerMetaRoutes(router.Group(""), meta)
	RegisterCatalogRoutes(router.Group("/items"), catHandler, "cat")
	RegisterDocumentRoutes(router.Group("/docs"), docHandler, "doc", metadata.DocumentCapabilities{
		List: true, Create: true, Read: true, Update: true, ExportList: true,
	})

	tenants := testsupport.NewSecurityTenants(t)
	tenantCtxs := make([]context.Context, 2)
	for i, tenantDB := range tenants {
		user := appctx.UserContext{
			UserID:  id.New().String(),
			IsAdmin: true,
			Permissions: []string{
				"catalog:auto_probe:read", "document:opt_base_doc:read", "register:iso_lots:read",
				"report:iso-lots:read", "cat:read", "cat:create", "cat:update", "doc:read", "doc:create", "doc:update",
			},
		}
		tctx := readaccess.WithService(tenantDB.Context(user), postgres.NewAuthorizedReadService(meta, nil))
		_, err := tenantDB.Pool.Exec(tctx, `
			CREATE TABLE cat_auto_probes(id uuid PRIMARY KEY,parent_id uuid,is_folder boolean default false,name text,code text,article text,version int DEFAULT 1,deletion_mark bool DEFAULT false,created_by uuid,updated_by uuid,created_at timestamptz,updated_at timestamptz,attributes jsonb,_txid bigint default 0,_deleted_at timestamptz);
			CREATE TABLE doc_opt_base(id uuid PRIMARY KEY,number text UNIQUE,date timestamptz,posted bool DEFAULT false,posted_version int DEFAULT 0,description text,store text,created_by uuid,updated_by uuid,created_at timestamptz,updated_at timestamptz,deletion_mark bool DEFAULT false,version int DEFAULT 1,attributes jsonb,_txid bigint default 0,_deleted_at timestamptz);
			CREATE TABLE doc_opt_base__goods(document_id uuid REFERENCES doc_opt_base ON DELETE CASCADE,line_id uuid PRIMARY KEY,line_no integer,lot_code text);
		`+migration.AccumulationDDL(reg.Schema())+`
			INSERT INTO reg_iso_lots_balances(lot, units, updated_at) VALUES ('L1',10000,now()),('L2',20000,now());`)
		require.NoError(t, err)
		_, err = tenantDB.Pool.Exec(tctx, "INSERT INTO auth_users(id,email,password_hash) VALUES ($1,$2,'fixture')", user.UserID, fmt.Sprintf("iso-%d@test", i))
		require.NoError(t, err)
		tenantCtxs[i] = tctx
	}
	setOption := func(i int, enabled bool) {
		_, err := tenants[i].Pool.Exec(tenantCtxs[i], `INSERT INTO sys_functional_options(key,enabled) VALUES('details',$1)
			ON CONFLICT(key) DO UPDATE SET enabled=excluded.enabled`, enabled)
		require.NoError(t, err)
	}
	call := func(ctx context.Context, method, path, body string, want int) string {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", id.New().String())
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, want, w.Code, w.Body.String())
		return w.Body.String()
	}

	// Tenant 0 has details ON; Tenant 1 has details OFF on the SAME router & compiler.
	setOption(0, true)
	setOption(1, false)

	// Metadata isolation across tenants.
	meta0 := call(tenantCtxs[0], "GET", "/meta/opt_base_doc", "", 200)
	require.Contains(t, meta0, `"store"`)
	require.Contains(t, meta0, `"lotCode"`)
	require.NotContains(t, meta0, `"disabledFields"`)

	meta1 := call(tenantCtxs[1], "GET", "/meta/opt_base_doc", "", 200)
	var meta1Map map[string]any
	require.NoError(t, json.Unmarshal([]byte(meta1), &meta1Map))
	require.ElementsMatch(t, []string{"store", "items.lotCode"}, meta1Map["disabledFields"])

	// Base catalog header field through HTTP: allowed in Tenant 0, rejected in Tenant 1.
	catBody := `{"code":"C1","name":"Товар 1","article":"ART-1"}`
	catCreated := call(tenantCtxs[0], "POST", "/items", catBody, 201)
	require.Contains(t, catCreated, `"article":"ART-1"`)
	call(tenantCtxs[1], "POST", "/items", catBody, 403)
	var catResp struct {
		ID id.ID `json:"id"`
	}
	require.NoError(t, json.Unmarshal([]byte(catCreated), &catResp))

	// Base document header + table-part field through HTTP: allowed in Tenant 0, rejected in Tenant 1.
	docBody := `{"number":"D1","date":"2026-10-10T00:00:00Z","store":"Основной","items":[{"lotCode":"LOT-9"}]}`
	docCreated := call(tenantCtxs[0], "POST", "/docs", docBody, 201)
	require.Contains(t, docCreated, `"store":"Основной"`)
	require.Contains(t, docCreated, `"lotCode":"LOT-9"`)
	call(tenantCtxs[1], "POST", "/docs", docBody, 403)

	var docResp struct {
		ID    id.ID `json:"id"`
		Items []struct {
			LineID id.ID `json:"lineId"`
		} `json:"items"`
	}
	require.NoError(t, json.Unmarshal([]byte(docCreated), &docResp))

	// List filter on base table-part option field: allowed in Tenant 0, rejected in Tenant 1.
	lotFilter := url.QueryEscape(`[{"field":"items.lot_code","operator":"eq","value":"LOT-9"}]`)
	list0 := call(tenantCtxs[0], "GET", "/docs?filter="+lotFilter, "", 200)
	require.Contains(t, list0, docResp.ID.String())
	call(tenantCtxs[1], "GET", "/docs?filter="+lotFilter, "", 403)

	// Interleaved report execution on the same ReportCompiler instance proves tenant isolation.
	rep0, err := reports.Execute(tenantCtxs[0], compiler.QueryRequest{Dataset: "iso-lots"})
	require.NoError(t, err)
	require.Len(t, rep0.Items, 2)
	rep1, err := reports.Execute(tenantCtxs[1], compiler.QueryRequest{Dataset: "iso-lots"})
	require.NoError(t, err)
	require.Len(t, rep1.Items, 1)
	require.NotContains(t, rep1.Items[0], "lot")
	require.Equal(t, "3", rep1.Items[0]["units"])
	rep0Again, err := reports.Execute(tenantCtxs[0], compiler.QueryRequest{Dataset: "iso-lots"})
	require.NoError(t, err)
	require.Len(t, rep0Again.Items, 2)

	// Turn OFF details in Tenant 0: GET masks base fields, PUT preserves them, PUT sending hidden field returns 403.
	setOption(0, false)
	maskedCat := call(tenantCtxs[0], "GET", "/items/"+catResp.ID.String(), "", 200)
	require.NotContains(t, maskedCat, "ART-1")
	call(tenantCtxs[0], "PUT", "/items/"+catResp.ID.String(), `{"version":1,"code":"C1","name":"Товар 1 обновлён","article":"HACK"}`, 403)
	call(tenantCtxs[0], "PUT", "/items/"+catResp.ID.String(), `{"version":1,"code":"C1","name":"Товар 1 обновлён"}`, 200)

	maskedDoc := call(tenantCtxs[0], "GET", "/docs/"+docResp.ID.String(), "", 200)
	require.NotContains(t, maskedDoc, "Основной")
	require.NotContains(t, maskedDoc, "LOT-9")
	call(tenantCtxs[0], "PUT", "/docs/"+docResp.ID.String(), fmt.Sprintf(`{"version":1,"date":"2026-10-10T00:00:00Z","store":"X","items":[{"lineId":%q}]}`, docResp.Items[0].LineID), 403)
	call(tenantCtxs[0], "PUT", "/docs/"+docResp.ID.String(), fmt.Sprintf(`{"version":1,"date":"2026-10-10T00:00:00Z","items":[{"lineId":%q,"lotCode":"X"}]}`, docResp.Items[0].LineID), 403)
	call(tenantCtxs[0], "PUT", "/docs/"+docResp.ID.String(), fmt.Sprintf(`{"version":1,"date":"2026-10-10T00:00:00Z","description":"Updated","items":[{"lineId":%q}]}`, docResp.Items[0].LineID), 200)

	// Re-enable details in Tenant 0: stored base values were preserved.
	setOption(0, true)
	restoredCat := call(tenantCtxs[0], "GET", "/items/"+catResp.ID.String(), "", 200)
	require.Contains(t, restoredCat, `"article":"ART-1"`)
	require.Contains(t, restoredCat, `"name":"Товар 1 обновлён"`)
	restoredDoc := call(tenantCtxs[0], "GET", "/docs/"+docResp.ID.String(), "", 200)
	require.Contains(t, restoredDoc, `"store":"Основной"`)
	require.Contains(t, restoredDoc, `"lotCode":"LOT-9"`)
	require.Contains(t, restoredDoc, `"description":"Updated"`)
}
