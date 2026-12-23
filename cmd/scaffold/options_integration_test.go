//go:build integration

package main

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/v1test"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/search"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/auth_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/catalog_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/migration"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

const _optionAction = "system.options.update"

type optionWaybillRegistration struct {
	*v1.AutoDocument[optionWaybill, *optionWaybill]
}

type optionWaybill struct {
	entity.Document
	Basis entity.TypedRef `db:"basis" json:"basis" meta:"label:Основание,refs:option_source"`

	Distance int `db:"distance" json:"distance"`
}

func (optionWaybill) EntityDefinition() entity.Definition { return declaredDocumentDefinition }
func (*optionWaybill) GetDocumentType() string            { return declaredDocumentDefinition.Name }

type optionSource struct {
	entity.Document
	Basis entity.TypedRef `db:"basis" json:"basis" meta:"label:Основание,refs:fleet_waybill"`
}

var _optionSourceDef = entity.Definition{
	Kind: entity.DocumentKind, Key: "option_source", Name: "OptionSource", Route: "option-source", Table: "doc_option_sources",
}

func (optionSource) EntityDefinition() entity.Definition { return _optionSourceDef }
func (*optionSource) GetDocumentType() string            { return _optionSourceDef.Name }

func migrateOptionModels(t *testing.T, db *testsupport.SecurityTenant) {
	t.Helper()
	conn, err := sql.Open("pgx", db.Pool.Config().ConnConfig.ConnString())
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	root := t.TempDir()
	for _, model := range []struct{ name, kind string }{{"import_unit", "catalog"}, {"fleet_waybill", "document"}, {"option_source", "document"}} {
		require.NoError(t, run([]string{"--name", model.name, "--type", model.kind}, root, io.Discard))
		provider, err := goose.NewProvider(goose.DialectPostgres, conn, os.DirFS(filepath.Join(root, "db", "extensions", model.name)),
			goose.WithTableName(migration.ExtensionsVersionTable), goose.WithAllowOutofOrder(true))
		require.NoError(t, err)
		_, err = provider.Up(t.Context())
		require.NoError(t, err)
	}
	_, err = db.Pool.Exec(t.Context(), `ALTER TABLE doc_option_sources ADD COLUMN basis_type TEXT, ADD COLUMN basis_id UUID, ADD CHECK ((basis_type IS NULL) = (basis_id IS NULL));
 ALTER TABLE doc_fleet_waybills ADD COLUMN basis_type TEXT, ADD COLUMN basis_id UUID, ADD CHECK ((basis_type IS NULL) = (basis_id IS NULL)), ADD COLUMN distance INT NOT NULL DEFAULT 0`)
	require.NoError(t, err)
}

func optionTenantContext(db *testsupport.SecurityTenant, principal appctx.UserContext) context.Context {
	return tenant.WithTenant(db.Context(principal), &tenant.Tenant{ID: db.ID.String()})
}

func insertOptionSession(t *testing.T, db *testsupport.SecurityTenant, principal appctx.UserContext, mfa *auth_repo.MFARepo, fresh bool) {
	t.Helper()
	ctx := optionTenantContext(db, principal)
	_, err := db.Pool.Exec(ctx, `
		INSERT INTO auth_sessions (id, user_id, user_auth_version, policy_version, expires_at)
		VALUES ($1, $2, 1, 1, now() + interval '1 hour')
	`, principal.SessionID, principal.UserID)
	require.NoError(t, err)
	if fresh {
		userID, err := id.Parse(principal.UserID)
		require.NoError(t, err)
		sessionID, err := id.Parse(principal.SessionID)
		require.NoError(t, err)
		require.NoError(t, mfa.CreateStepUpConfirmation(ctx, sessionID, userID, db.ID.String(), _optionAction, time.Now().Add(time.Hour)))
	}
}

func optionRequest(router *gin.Engine, ctx context.Context, method, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	return rec
}

func optionResponse[T any](t *testing.T, rec *httptest.ResponseRecorder, status int) T {
	t.Helper()
	require.Equal(t, status, rec.Code, rec.Body.String())
	var body T
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	return body
}

func optionFailure(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) map[string]any {
	t.Helper()
	body := optionResponse[map[string]any](t, rec, status)
	require.Equal(t, code, body["code"], body)
	return body
}

func TestFunctionalOptionGatesCreation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testsupport.NewSecurityTenants(t)[0]
	migrateOptionModels(t, db)

	optional := options.NewOption("fleet", "Автопарк")
	alwaysOn := options.NewOption("dispatch", "Диспетчеризация", options.EnabledByDefault())
	presentation := metadata.Presentation{Singular: "Путевой лист", Plural: "Путевые листы"}
	reg := v1.NewFactoryRegistry()
	var catalogHooks, documentHooks, basisFills int
	var waybills *domain.BaseDocumentService[*optionWaybill]
	v1.RegisterInLayer(reg, v1.RegistrationLayer{Kind: v1.LayerBase}, func(reg *v1.FactoryRegistry) {
		v1.DeclareOption(reg, optional)
		v1.DeclareOption(reg, alwaysOn)
		reg.RegisterCatalog(v1.Catalog[importUnit](metadata.Presentation{Singular: "Единица", Plural: "Единицы"}).
			Option(optional).Configure(func(s *domain.CatalogService[*importUnit]) {
			// An early hook of the configuration still runs after the option check.
			s.Hooks().OnWithPriority(domain.BeforeCreate, -100, "test_early", func(context.Context, *importUnit) error { catalogHooks++; return nil })
		}))
		reg.RegisterDocument(optionWaybillRegistration{v1.Document[optionWaybill](presentation).Option(optional).
			Configure(func(s *domain.BaseDocumentService[*optionWaybill]) {
				waybills = s
				s.GetHooks().OnWithPriority(domain.BeforeCreate, -100, "test_early", func(context.Context, *optionWaybill) error { documentHooks++; return nil })
			})})
		reg.RegisterDocument(v1.Document[optionSource](metadata.Presentation{Singular: "Заявка", Plural: "Заявки"}).Option(alwaysOn))
		reg.RegisterBasis(v1.Basis("Путевой лист", func(_ context.Context, _ *optionSource, doc *optionWaybill) error {
			basisFills++
			doc.Distance = 25
			return nil
		}))
		reg.RegisterBasis(v1.Basis("Заявка", func(_ context.Context, doc *optionWaybill, target *optionSource) error {
			target.Description = fmt.Sprintf("Расстояние %d", doc.Distance)
			return nil
		}))
	})
	v1.ResolvePoints(reg)
	reg.ResolveMetadata()

	principal := appctx.UserContext{UserID: id.New().String(), SessionID: id.New().String(), IsAdmin: true, Roles: []string{"admin"}}
	models := []declaredModel{{importUnit{}, importUnitDefinition}, {optionWaybill{}, declaredDocumentDefinition}, {optionSource{}, _optionSourceDef}}
	router := newDeclaredRouter(t, db, reg, models, principal)
	mfa := auth_repo.NewMFARepo()
	insertOptionSession(t, db, principal, mfa, true)
	ctx := optionTenantContext(db, principal)
	group := router.Group("/api/v1", func(c *gin.Context) {
		c.Request = c.Request.WithContext(tenant.WithTenant(c.Request.Context(), tenant.GetTenant(ctx)))
	})
	v1.RegisterOptionsRoutes(group, v1.RouterConfig{EventLogRepo: postgres.NewEventLogRepo(), MFARepo: mfa},
		options.NewService(reg.DeclaredOptions(), postgres.NewOptionsRepo(), postgres.NewEventLogRepo()))
	call := func(method, path, body string) *httptest.ResponseRecorder {
		return optionRequest(router, ctx, method, path, body)
	}
	object := func(method, path, body string, status int) map[string]any {
		return optionResponse[map[string]any](t, call(method, path, body), status)
	}
	requireOff := func(rec *httptest.ResponseRecorder) {
		t.Helper()
		body := optionFailure(t, rec, 422, apperror.CodeOptionDisabled)
		require.Equal(t, map[string]any{"option": optional.Key()}, body["details"])
	}

	const catalog = "/catalog/import-units"
	const document = "/document/fleet-waybill"
	const source = "/document/option-source"
	const vehicle = `{"code":"U1","name":"До импорта"}`
	const draft = `{"number":"W1","date":"2026-11-16T10:00:00Z","distance":15}`
	const immediate = `{"number":"W2","date":"2026-11-16T10:00:00Z","distance":20,"postImmediately":true}`

	requireOff(call("POST", catalog, vehicle))
	requireOff(call("POST", document, draft))
	requireOff(call("POST", document, immediate))
	require.Zero(t, catalogHooks)
	require.Zero(t, documentHooks)
	for _, table := range []string{importUnitDefinition.Table, declaredDocumentDefinition.Table} {
		var count int
		require.NoError(t, db.Pool.QueryRow(ctx, "SELECT count(*) FROM "+table).Scan(&count))
		require.Zero(t, count)
	}

	mapping := map[string]string{"Code": "code", "Name": "name"}
	file := scaffoldImportBody(t, "Code;Name\nU1;Из файла\n", mapping, false, false)
	require.NoError(t, db.Tx.RunInTransaction(ctx, func(ctx context.Context) error {
		require.NoError(t, catalog_repo.LockCatalog(ctx, importUnitDefinition))
		// The catalog is locked by this transaction on a different connection.
		// A refused import must return without waiting for that lock.
		requests := newImportRequests(t, func(method, path, body string) (int, map[string]any) {
			rec := call(method, path, body)
			var out map[string]any
			_ = json.Unmarshal(rec.Body.Bytes(), &out)
			return rec.Code, out
		})
		select {
		case result := <-requests.start("POST", catalog+"/import", file):
			require.Equal(t, 422, result.status, result.body)
			require.Equal(t, apperror.CodeOptionDisabled, result.body["code"])
			require.Equal(t, map[string]any{"option": optional.Key()}, result.body["details"])
		case <-time.After(4 * time.Second):
			t.Fatal("disabled import waited for the catalog lock")
		}
		return nil
	}))
	preview := object("POST", catalog+"/import/preview", `{"fileName":"import.csv","content":"Q29kZTtOYW1lClUxO05hbWUK"}`, 200)
	require.EqualValues(t, 1, preview["total"])

	sourceDoc := object("POST", source, `{"number":"S1","date":"2026-11-16T10:00:00Z"}`, 201)
	basisPath := document + "/based-on/option_source/"
	requireOff(call("GET", basisPath+sourceDoc["id"].(string), ""))
	requireOff(call("GET", basisPath+id.New().String(), "")) // Would be 404 if the source were read first.
	require.Zero(t, basisFills)

	setOption := func(enabled bool) {
		t.Helper()
		states := optionResponse[[]dto.OptionResponse](t, call("PUT", "/api/v1/options/fleet", fmt.Sprintf(`{"enabled":%t}`, enabled)), 200)
		require.Len(t, states, 2)
		require.Equal(t, enabled, states[0].Enabled)
		require.True(t, states[1].Enabled)
	}
	setOption(true)
	item := object("POST", catalog, vehicle, 201)
	waybill := object("POST", document, draft, 201)
	posted := object("POST", document, immediate, 201)
	require.Equal(t, false, waybill["posted"])
	require.Equal(t, true, posted["posted"])
	require.Equal(t, 1, catalogHooks)
	require.Equal(t, 2, documentHooks)
	createdBasis := object("GET", basisPath+sourceDoc["id"].(string), "", 200)
	require.EqualValues(t, 25, createdBasis["distance"])
	require.Equal(t, 1, basisFills)

	setOption(false)
	itemPath := catalog + "/" + item["id"].(string)
	docPath := document + "/" + waybill["id"].(string)
	postedPath := document + "/" + posted["id"].(string)
	require.Len(t, object("GET", catalog, "", 200)["items"], 1)
	require.Len(t, object("GET", document, "", 200)["items"], 2)
	require.Equal(t, item["id"], object("GET", itemPath, "", 200)["id"])
	require.Equal(t, false, object("GET", docPath, "", 200)["posted"])
	require.Equal(t, true, object("GET", postedPath, "", 200)["posted"])
	require.Equal(t, "После PUT", object("PUT", itemPath, `{"version":1,"name":"После PUT"}`, 200)["name"])
	changed := object("PUT", docPath, `{"version":1,"number":"W1","date":"2026-11-16T10:00:00Z","distance":30}`, 200)
	require.EqualValues(t, 30, changed["distance"])

	docID, err := id.Parse(waybill["id"].(string))
	require.NoError(t, err)
	existing, err := waybills.GetByID(ctx, docID)
	require.NoError(t, err)
	require.Greater(t, existing.GetVersion(), 1)
	existing.Distance = 35
	require.NoError(t, waybills.UpdateAndRepost(ctx, existing))
	saved := object("GET", docPath, "", 200)
	require.Equal(t, true, saved["posted"])
	require.EqualValues(t, 35, saved["distance"])
	reposted := object("PUT", docPath+"/repost", fmt.Sprintf(`{"version":%v,"number":"W1","date":"2026-11-16T10:00:00Z","distance":45}`, saved["version"]), 200)
	require.Equal(t, true, reposted["posted"])
	require.EqualValues(t, 45, reposted["distance"])
	require.Equal(t, false, object("POST", docPath+"/unpost", "", 200)["posted"])
	require.Equal(t, true, object("POST", docPath+"/post", "", 200)["posted"])
	basedOn := object("GET", source+"/based-on/fleet_waybill/"+docID.String(), "", 200)
	require.Equal(t, docID.String(), basedOn["basis"].(map[string]any)["refId"])
	require.Equal(t, "Расстояние 45", basedOn["description"])
	object("POST", docPath+"/deletion-mark", `{"marked":true}`, 200)
	require.Equal(t, true, object("GET", docPath, "", 200)["deletionMark"])

	updatedFile := scaffoldImportBody(t, "Code;Name\nU1;Из файла\n", mapping, true, false)
	imported := optionResponse[dto.ImportCatalogResponse](t, call("POST", catalog+"/import", updatedFile), 200)
	require.True(t, imported.Applied)
	require.Equal(t, 1, imported.Updated)
	require.Empty(t, imported.Errors)
	mixedFile := scaffoldImportBody(t, "Code;Name\nU1;Откатится\nU2;Новая строка\n", mapping, true, false)
	rejected := optionResponse[dto.ImportCatalogResponse](t, call("POST", catalog+"/import", mixedFile), 200)
	require.False(t, rejected.Applied)
	require.Len(t, rejected.Errors, 1)
	require.Equal(t, 3, rejected.Errors[0].Line)
	require.Equal(t, apperror.CodeOptionDisabled, rejected.Errors[0].Code)
	require.Equal(t, "Из файла", object("GET", itemPath, "", 200)["name"])
	require.Len(t, object("GET", catalog, "", 200)["items"], 1)
	object("POST", itemPath+"/deletion-mark", `{"marked":true}`, 200)
	require.Equal(t, true, object("GET", itemPath, "", 200)["deletionMark"])
	requireOff(call("POST", catalog, vehicle))
	requireOff(call("POST", document, draft))
	requireOff(call("POST", document, immediate))
}

func TestFunctionalOptionAPI(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tenants := testsupport.NewSecurityTenants(t)
	admin := appctx.UserContext{UserID: id.New().String(), SessionID: id.New().String(), Roles: []string{"admin"}, IsAdmin: true}
	unconfirmed := appctx.UserContext{UserID: admin.UserID, SessionID: id.New().String(), Roles: admin.Roles, IsAdmin: true}
	reader := appctx.UserContext{UserID: id.New().String(), SessionID: id.New().String()}
	mfa := auth_repo.NewMFARepo()
	cfg := v1.RouterConfig{EventLogRepo: postgres.NewEventLogRepo(), MFARepo: mfa}
	for _, db := range tenants {
		for _, principal := range []appctx.UserContext{admin, reader} {
			_, err := db.Pool.Exec(t.Context(), `INSERT INTO auth_users(id,email,password_hash) VALUES ($1,$2,'fixture')`,
				principal.UserID, principal.UserID+"@options.test")
			require.NoError(t, err)
			insertOptionSession(t, db, principal, mfa, principal.IsAdmin)
		}
		insertOptionSession(t, db, unconfirmed, mfa, false)
	}

	a := options.NewOption("a", "Основа")
	defaultOn := options.NewOption("default_on", "По умолчанию", options.EnabledByDefault())
	b := options.NewOption("b", "Надстройка", options.DependsOn(a))
	reg := v1.NewFactoryRegistry()
	v1.RegisterInLayer(reg, v1.RegistrationLayer{Kind: v1.LayerBase}, func(reg *v1.FactoryRegistry) {
		v1.DeclareOption(reg, a)
		v1.DeclareOption(reg, defaultOn)
	})
	v1.RegisterInLayer(reg, v1.RegistrationLayer{Kind: v1.LayerAddOn}, func(reg *v1.FactoryRegistry) { v1.DeclareOption(reg, b) })
	v1.ResolvePoints(reg)
	reg.ResolveMetadata()
	router := gin.New()
	router.Use(middleware.ErrorHandler())
	const route = "/api/v1/options"
	v1.RegisterOptionsRoutes(router.Group("/api/v1"), cfg, options.NewService(reg.DeclaredOptions(), postgres.NewOptionsRepo(), cfg.EventLogRepo))
	v1.RegisterOptionsRoutes(router.Group("/empty"), cfg, options.NewService(nil, postgres.NewOptionsRepo(), cfg.EventLogRepo))

	ctx := optionTenantContext(tenants[0], admin)
	call := func(method, path, body string) *httptest.ResponseRecorder {
		return optionRequest(router, ctx, method, path, body)
	}
	get := func(ctx context.Context, path string) []dto.OptionResponse {
		return optionResponse[[]dto.OptionResponse](t, optionRequest(router, ctx, "GET", path, ""), 200)
	}
	enabled := func(key string, value bool) []dto.OptionResponse {
		return optionResponse[[]dto.OptionResponse](t, call("PUT", route+"/"+key, fmt.Sprintf(`{"enabled":%t}`, value)), 200)
	}
	initial := []dto.OptionResponse{
		{Key: "a", Label: "Основа", Layer: options.LayerBase, DependsOn: []string{}},
		{Key: "default_on", Label: "По умолчанию", Layer: options.LayerBase, Enabled: true, EnabledByDefault: true, DependsOn: []string{}},
		{Key: "b", Label: "Надстройка", Layer: options.LayerAddOn, DependsOn: []string{"a"}},
	}
	require.Equal(t, initial, get(ctx, route))
	require.Equal(t, []dto.OptionResponse{}, get(ctx, "/empty/options"))
	other := optionTenantContext(tenants[1], admin)
	readCtx := optionTenantContext(tenants[0], reader)
	require.Equal(t, initial, get(readCtx, route))
	optionFailure(t, optionRequest(router, readCtx, "PUT", route+"/a", `{"enabled":true}`), 403, apperror.CodeForbidden)
	stepUp := optionFailure(t, optionRequest(router, optionTenantContext(tenants[0], unconfirmed), "PUT", route+"/a", `{"enabled":true}`),
		403, apperror.CodeStepUpRequired)
	require.Equal(t, _optionAction, stepUp["details"].(map[string]any)["actionCode"])

	dependency := optionFailure(t, call("PUT", route+"/b", `{"enabled":true}`), 422, apperror.CodeOptionDependencyDisabled)
	require.Equal(t, []any{"a"}, dependency["details"].(map[string]any)["dependsOn"])
	optionFailure(t, call("PUT", route+"/missing", `{"enabled":false}`), 404, apperror.CodeOptionNotFound)
	for _, body := range []string{`{}`, `{"enabled":null}`} {
		optionFailure(t, call("PUT", route+"/a", body), 400, apperror.CodeValidation)
	}
	want := append([]dto.OptionResponse(nil), initial...)
	want[0].Enabled = true
	require.Equal(t, want, enabled("a", true))
	require.Equal(t, initial, get(other, route))
	var at, after time.Time
	var updatedBy string
	require.NoError(t, tenants[0].Pool.QueryRow(ctx, "SELECT updated_at, updated_by::text FROM sys_functional_options WHERE key = 'a'").Scan(&at, &updatedBy))
	require.Equal(t, admin.UserID, updatedBy)
	// Move the stored time back so an unchanged repeat cannot match by clock granularity.
	require.NoError(t, tenants[0].Pool.QueryRow(ctx, "UPDATE sys_functional_options SET updated_at = updated_at - interval '1 hour' WHERE key = 'a' RETURNING updated_at").Scan(&at))
	require.Equal(t, want, enabled("a", true))
	require.NoError(t, tenants[0].Pool.QueryRow(ctx, "SELECT updated_at FROM sys_functional_options WHERE key = 'a'").Scan(&after))
	require.Equal(t, at, after)

	var details []byte
	var category, severity, source, message, userID string
	require.NoError(t, tenants[0].Pool.QueryRow(ctx, `
		SELECT details, category, severity, source, message, user_id::text FROM sys_event_log
		WHERE event_type = $1`, eventlog.EventSystemOptionChanged).Scan(&details, &category, &severity, &source, &message, &userID))
	require.JSONEq(t, `{"key":"a","from":false,"to":true}`, string(details))
	require.Equal(t, "system", category)
	require.Equal(t, "info", severity)
	require.Equal(t, "api", source)
	require.Equal(t, "Опция «Основа»: включена", message)
	require.Equal(t, admin.UserID, userID)
	var events int
	require.NoError(t, tenants[0].Pool.QueryRow(ctx, "SELECT count(*) FROM sys_event_log WHERE event_type = $1", eventlog.EventSystemOptionChanged).Scan(&events))
	require.Equal(t, 1, events)

	want[2].Enabled = true
	require.Equal(t, want, enabled("b", true))
	dependents := optionFailure(t, call("PUT", route+"/a", `{"enabled":false}`), 422, apperror.CodeOptionDependentsEnabled)
	require.Equal(t, []any{"b"}, dependents["details"].(map[string]any)["dependents"])
	require.Equal(t, want, get(ctx, route))

	// A storage failure in the audit must roll back the option change.
	_, err := tenants[0].Pool.Exec(ctx, `
		ALTER TABLE sys_event_log ADD CONSTRAINT test_reject_default_option_event
		CHECK (event_type <> 'system.option_changed' OR details->>'key' <> 'default_on')
	`)
	require.NoError(t, err)
	optionFailure(t, call("PUT", route+"/default_on", `{"enabled":false}`), 500, apperror.CodeInternal)
	require.Equal(t, want, get(ctx, route))
	var stored bool
	require.NoError(t, tenants[0].Pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM sys_functional_options WHERE key = 'default_on')").Scan(&stored))
	require.False(t, stored)
}

func TestFunctionalOptionHidesSearch(t *testing.T) {
	db := testsupport.NewSecurityTenants(t)[0]
	migrateOptionModels(t, db)

	fleet := options.NewOption("fleet", "Автопарк", options.EnabledByDefault())
	reg := v1.NewFactoryRegistry()
	v1.RegisterInLayer(reg, v1.RegistrationLayer{Kind: v1.LayerBase}, func(reg *v1.FactoryRegistry) {
		v1.DeclareOption(reg, fleet)
		reg.RegisterCatalog(v1.Catalog[importUnit](metadata.Presentation{Singular: "Единица", Plural: "Единицы"}).Option(fleet))
	})

	// Use the metadata assembled by the production router for the declaration.
	capture := &captureExtensionMetadata{}
	v1test.NewRouter(reg, capture)
	def, ok := capture.registry.Get(importUnitDefinition.Key)
	require.True(t, ok)
	require.Equal(t, fleet.Key(), def.Option)

	admin := appctx.UserContext{UserID: id.New().String(), SessionID: id.New().String(), IsAdmin: true, Roles: []string{"admin"}}
	ctx := optionTenantContext(db, admin)
	crud := newDeclaredRouter(t, db, reg, []declaredModel{{importUnit{}, importUnitDefinition}}, admin)
	created := optionResponse[struct {
		ID string `json:"id"`
	}](t, optionRequest(crud, ctx, "POST", "/catalog/import-units", `{"code":"FLEET-SEARCH","name":"Fleet search probe"}`), 201)
	objectID := created.ID
	require.NotEmpty(t, objectID)

	mfa := auth_repo.NewMFARepo()
	insertOptionSession(t, db, admin, mfa, true)
	events := postgres.NewEventLogRepo()
	optionService := options.NewService(reg.DeclaredOptions(), postgres.NewOptionsRepo(), events)
	policies, err := security.NewPolicyEngine()
	require.NoError(t, err)
	t.Cleanup(policies.Stop)
	searchService := search.NewService(capture.registry, postgres.NewAuthorizedReadService(capture.registry, policies), optionService)
	router := gin.New()
	router.Use(middleware.ErrorHandler())
	group := router.Group("/api/v1")
	v1.RegisterOptionsRoutes(group, v1.RouterConfig{EventLogRepo: events, MFARepo: mfa}, optionService)
	group.GET("/search", handlers.NewGlobalSearchHandler(searchService).Search)
	group.GET("/search/preview", handlers.NewEntityPreviewHandler(searchService).Preview)

	lookup := "/api/v1/search?q=FLEET-SEARCH"
	preview := "/api/v1/search/preview?entityType=catalog&entityKey=import_unit&id=" + objectID
	denied := optionTenantContext(db, appctx.UserContext{UserID: id.New().String()})
	for _, enabled := range []bool{false, true} {
		states := optionResponse[[]dto.OptionResponse](t, optionRequest(router, ctx, "PUT", "/api/v1/options/fleet", fmt.Sprintf(`{"enabled":%t}`, enabled)), 200)
		require.Len(t, states, 1)
		require.Equal(t, enabled, states[0].Enabled)
		results := optionResponse[search.SearchResponse](t, optionRequest(router, ctx, "GET", lookup, ""), 200)
		if enabled {
			require.Len(t, results.Results, 1)
			require.Equal(t, objectID, results.Results[0].EntityID)
		} else {
			require.Empty(t, results.Results)
		}
		card := optionResponse[search.PreviewResponse](t, optionRequest(router, ctx, "GET", preview, ""), 200)
		require.Equal(t, "/catalogs/import-units/"+objectID, card.URL)
		require.Equal(t, "Fleet search probe", card.Title)
		optionFailure(t, optionRequest(router, denied, "GET", preview, ""), 403, apperror.CodeForbidden)
	}
}
