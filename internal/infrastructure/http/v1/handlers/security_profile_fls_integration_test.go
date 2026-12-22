//go:build integration

package handlers_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/catalogs/currency"
	"github.com/alex-bogatiuk/metapus/internal/domain/security_profile"
	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/catalog_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/security_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// flsProbe is a document with a table part whose columns are multi-word, so
// that their JSON names and DB columns differ.
type flsProbe struct {
	entity.Document
	Lines []flsProbeLine `db:"-" json:"lines"`
}

type flsProbeLine struct {
	LineNo    int   `db:"line_no" json:"lineNo"`
	UnitPrice int64 `db:"unit_price" json:"unitPrice"`
}

// The security profile editor lists the fields of GET /meta/:name and writes
// the identifier it finds there into the profile. Whatever it writes must be
// what the server checks: an exclusion that names a field the checks never
// see leaves the field readable.
func TestFieldPolicyFromEditorHidesMultiWordFields(t *testing.T) {
	tenant := testsupport.NewSecurityTenants(t)[0]
	reg := metadata.NewRegistry()
	def := metadata.Inspect(currency.Currency{}, "Currency", metadata.TypeCatalog)
	def.Key, def.TableName, def.ReadPermission = "currency", "cat_currencies", "currency:read"
	reg.Register(def)
	probe := metadata.Inspect(flsProbe{}, "FlsProbe", metadata.TypeDocument)
	probe.Key = "fls_probe"
	reg.Register(probe)
	reg.Register(probeRegister())

	engine, err := security.NewPolicyEngine()
	require.NoError(t, err)
	defer engine.Stop()
	reads := postgres.NewAuthorizedReadService(reg, engine)
	catalog := v1.Catalog[currency.Currency](metadata.Presentation{Plural: "Валюты"}).
		Service(func(v1.CatalogDeps) *domain.CatalogService[*currency.Currency] {
			return currency.NewService(catalog_repo.NewCurrencyRepo(), nil).CatalogService
		}).
		Build(v1.CatalogDeps{BaseHandler: handlers.NewBaseHandler(), PolicyEngine: engine})
	profiles := security_repo.NewProfileRepo()
	router := gin.New()
	router.Use(middleware.ErrorHandler())
	router.Use(func(c *gin.Context) {
		permissions := make(map[string]struct{})
		for _, permission := range appctx.GetUser(c.Request.Context()).Permissions {
			permissions[permission] = struct{}{}
		}
		c.Set("permissions_set", permissions)
		c.Next()
	})
	v1.RegisterCatalogRoutes(router.Group("/currencies"), catalog, "currency")
	meta := handlers.NewMetadataHandler(reg)
	router.GET("/meta/:name", meta.GetEntity)
	profileHandler := handlers.NewSecurityProfileHandler(profiles, security_profile.NewService(security_profile.ServiceDeps{
		Profiles: profiles, Tx: tenant.Tx, Journal: postgres.NewEventLogRepo(), Fields: reg,
	}))
	router.POST("/security/profiles", profileHandler.Create)

	principal := appctx.UserContext{UserID: id.New().String(), Permissions: []string{"currency:read"}, IsAdmin: false}
	base := readaccess.WithService(tenant.Context(principal), reads)
	request := func(ctx context.Context, method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		return response
	}

	usd := id.New()
	_, err = tenant.Pool.Exec(context.Background(), `INSERT INTO cat_currencies(id,code,name,iso_code,symbol,decimal_places)
		VALUES($1,'FLSQ','FLS probe currency','QZX','¤',2)`, usd)
	require.NoError(t, err)

	// The editor's choice of identifier: the policy key /meta names, else the
	// name (fls-dsl.ts policyKey).
	type metaField struct {
		Name      string `json:"name"`
		PolicyKey string `json:"policyKey"`
	}
	var metaEntity struct {
		Fields     []metaField `json:"fields"`
		TableParts []struct {
			Name    string      `json:"name"`
			Columns []metaField `json:"columns"`
		} `json:"tableParts"`
	}
	editorKey := func(fields []metaField, name string) string {
		t.Helper()
		for _, f := range fields {
			if f.Name == name {
				if f.PolicyKey != "" {
					return f.PolicyKey
				}
				return f.Name
			}
		}
		t.Fatalf("field %s is not in /meta", name)
		return ""
	}
	loaded := request(base, http.MethodGet, "/meta/currency", "")
	require.Equal(t, http.StatusOK, loaded.Code, loaded.Body.String())
	require.NoError(t, json.Unmarshal(loaded.Body.Bytes(), &metaEntity))
	isoKey := editorKey(metaEntity.Fields, "isoCode")
	loaded = request(base, http.MethodGet, "/meta/fls_probe", "")
	require.Equal(t, http.StatusOK, loaded.Code, loaded.Body.String())
	require.NoError(t, json.Unmarshal(loaded.Body.Bytes(), &metaEntity))
	require.Len(t, metaEntity.TableParts, 1)
	part := metaEntity.TableParts[0].Name
	priceKey := editorKey(metaEntity.TableParts[0].Columns, "unitPrice")
	loaded = request(base, http.MethodGet, "/meta/probe_debts", "")
	require.Equal(t, http.StatusOK, loaded.Code)
	require.NoError(t, json.Unmarshal(loaded.Body.Bytes(), &metaEntity))
	orgKey := editorKey(metaEntity.Fields, "organizationId")
	require.Equal(t, "organization_id", orgKey)

	save := func(code, body string) *httptest.ResponseRecorder {
		t.Helper()
		return request(base, http.MethodPost, "/security/profiles",
			`{"code":"`+code+`","name":"`+code+`","fieldPolicies":`+body+`}`)
	}

	t.Run("editor policy hides the fields", func(t *testing.T) {
		created := save("FLS_EDITOR", `[
			{"entityName":"probe_debts","action":"read","allowedFields":["*","-`+orgKey+`"]},
			{"entityName":"currency","action":"read","allowedFields":["*","-`+isoKey+`"]},
			{"entityName":"fls_probe","action":"read","allowedFields":["*"],"tableParts":{"`+part+`":["*","-`+priceKey+`"]}}]`)
		require.Equal(t, http.StatusCreated, created.Code, created.Body.String())
		var saved struct {
			ID string `json:"id"`
		}
		require.NoError(t, json.Unmarshal(created.Body.Bytes(), &saved))
		profileID, err := id.Parse(saved.ID)
		require.NoError(t, err)
		profile, err := profiles.GetByID(base, profileID)
		require.NoError(t, err)
		ctx := security.WithFieldPolicies(base, profile.FieldPolicies)

		item := request(ctx, http.MethodGet, "/currencies/"+usd.String(), "")
		require.Equal(t, http.StatusOK, item.Code, item.Body.String())
		require.Contains(t, item.Body.String(), "FLS probe currency")
		require.NotContains(t, item.Body.String(), "QZX", "catalog read shows a field the profile hides")
		list := request(ctx, http.MethodGet, "/currencies", "")
		require.Equal(t, http.StatusOK, list.Code, list.Body.String())
		require.NotContains(t, list.Body.String(), "QZX", "catalog list shows a field the profile hides")
		projections, err := reads.ReadIDs(ctx, "currency", []id.ID{usd})
		require.NoError(t, err)
		require.Len(t, projections, 1)
		require.NotContains(t, projections[0].Fields, "isoCode", "authorized read shows a field the profile hides")
		err = reads.RequireFields(ctx, "currency", "iso_code")
		require.Equal(t, http.StatusForbidden, apperror.GetHTTPStatus(err), "a report needing iso_code runs for a profile hiding it")

		registerPolicy := security.GetFieldPolicy(ctx, "probe_debts", "read")
		require.NotNil(t, registerPolicy)
		require.False(t, registerPolicy.IsFieldAllowed("organization_id"))
		require.True(t, registerPolicy.IsFieldAllowed("units"))

		policy := security.GetFieldPolicy(ctx, "fls_probe", "read")
		require.False(t, policy.IsTablePartFieldAllowed(part, "unit_price"), "table-part column stays readable")
		doc := flsProbe{Lines: []flsProbeLine{{LineNo: 1, UnitPrice: 4200}}}
		security.MaskForRead(&doc, policy)
		require.Zero(t, doc.Lines[0].UnitPrice, "document read shows a table-part column the profile hides")
		require.Equal(t, 1, doc.Lines[0].LineNo)
	})

	t.Run("fields the server does not check are refused", func(t *testing.T) {
		for name, body := range map[string]string{
			"register JSON name":   `[{"entityName":"probe_debts","action":"read","allowedFields":["*","-organizationId"]}]`,
			"JSON name":            `[{"entityName":"currency","action":"read","allowedFields":["*","-isoCode"]}]`,
			"JSON name whitelist":  `[{"entityName":"currency","action":"read","allowedFields":["code","isoCode"]}]`,
			"table-part JSON name": `[{"entityName":"fls_probe","action":"read","allowedFields":["*"],"tableParts":{"lines":["*","-unitPrice"]}}]`,
			"unknown table part":   `[{"entityName":"fls_probe","action":"read","allowedFields":["*"],"tableParts":{"goods":["*"]}}]`,
			"entity name":          `[{"entityName":"Currency","action":"read","allowedFields":["*","-iso_code"]}]`,
			"unknown action":       `[{"entityName":"currency","action":"post","allowedFields":["*"]}]`,
		} {
			response := save("FLS_BAD_"+strings.ToUpper(strings.ReplaceAll(name, " ", "_")), body)
			require.Equal(t, http.StatusBadRequest, response.Code, name+": "+response.Body.String())
		}
	})
}
