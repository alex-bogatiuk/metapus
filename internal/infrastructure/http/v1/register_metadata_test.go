package v1

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/tx"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/internal/domain/security_profile"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/registermeta"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type fixtureRateRoutes struct{}

func (fixtureRateRoutes) RoutePrefix() string                           { return "fixture-rates" }
func (fixtureRateRoutes) RegisterRoutes(*gin.RouterGroup, RouterConfig) {}

type fixtureKeyedRoutes struct{ fixtureRateRoutes }

func (fixtureKeyedRoutes) RegisterKey() string { return "fixture_rate" }

func TestPermissionsIncludeRegisterRead(t *testing.T) {
	reg := NewFactoryRegistry()
	reg.RegisterAccumulation(newRegistrationAccumulation("fixture_stock"))
	for _, p := range reg.Permissions() {
		if p.Code == "register:fixture_stock:read" {
			require.Equal(t, "fixture_stock", p.Resource)
			require.Equal(t, "read", p.Action)
			require.Contains(t, p.Name, "Fixture")
			return
		}
	}
	t.Fatal("the register's read permission is not derived")
}

func TestRegisterKeyCollision(t *testing.T) {
	t.Run("catalog", func(t *testing.T) {
		reg := NewFactoryRegistry()
		reg.RegisterCatalog(Catalog[autoProbe](metadata.Presentation{}))
		reg.RegisterAccumulation(newRegistrationAccumulation("auto_probe"))
		require.PanicsWithValue(t, `accumulation register "auto_probe" conflicts with catalog "AutoProbe"`, func() { BuildReadRegistry(reg) })
	})
	t.Run("register route", func(t *testing.T) {
		reg := NewFactoryRegistry()
		reg.RegisterRegister(fixtureRateRoutes{})
		reg.RegisterAccumulation(newRegistrationAccumulation("fixture_rates"))
		require.Panics(t, func() { BuildReadRegistry(reg) })
	})
	t.Run("register route key", func(t *testing.T) {
		// exchange-rates checks register:exchange_rate:read.
		reg := NewFactoryRegistry()
		reg.RegisterRegister(fixtureKeyedRoutes{})
		reg.RegisterAccumulation(newRegistrationAccumulation("fixture_rate"))
		require.PanicsWithValue(t, `accumulation register "fixture_rate" conflicts with register route "fixture-rates"`, func() { BuildReadRegistry(reg) })
	})
}

func TestServerRegistryHasAccumulationRegisters(t *testing.T) {
	reg := NewFactoryRegistry()
	reg.RegisterAccumulation(newRegistrationAccumulation("fixture_stock"))
	check := func(registry *metadata.Registry) {
		def, ok := registry.Get("fixture_stock")
		require.True(t, ok)
		require.Equal(t, metadata.TypeRegister, def.Type)
		require.Equal(t, "register:fixture_stock:read", def.ReadPermission)
		require.Equal(t, "reg_fixture_stock_movements", def.TableName)
		require.NotNil(t, def.Register)
		require.Equal(t, "reg_fixture_stock_balances", def.Register.BalancesTable)
		require.Empty(t, def.RoutePrefix, "a register has no list of its own")
	}
	check(BuildReadRegistry(reg))

	gin.SetMode(gin.TestMode)
	server := metadata.NewRegistry()
	registerRegisterRoutes(gin.New().Group("/api"), RouterConfig{}, reg, server)
	check(server)
}

type registerProfiles struct {
	security_profile.Repository
	saved *security_profile.SecurityProfile
}

func (r *registerProfiles) Create(_ context.Context, p *security_profile.SecurityProfile) error {
	r.saved = p
	return nil
}

func (r *registerProfiles) GetByID(context.Context, id.ID) (*security_profile.SecurityProfile, error) {
	return r.saved, nil
}

// scopeTx runs a command without a database.
type scopeTx struct{}

func (scopeTx) RunInTransaction(ctx context.Context, fn func(context.Context) error) error {
	ctx, scope := tx.WithCommitScope(ctx)
	if err := fn(ctx); err != nil {
		return err
	}
	scope.Commit(ctx)
	return nil
}

type discardJournal struct{ security_profile.Journal }

func (discardJournal) Write(context.Context, eventlog.Event) error { return nil }

func TestRegisterMetadataContract(t *testing.T) {
	type movement struct {
		entity.MovementBase
		OrganizationID id.ID          `db:"organization_id" json:"organizationId" register:"dimension" meta:"ref:organization"`
		Units          types.Quantity `db:"units" json:"units" register:"resource"`
	}
	register := accumulation.New[movement](accumulation.Definition{Key: "probe", Table: "reg_probe", Kind: accumulation.Balances, Label: "Probe"})
	reg := metadata.NewRegistry()
	reg.Register(registermeta.Describe(register.Schema(), nil))
	router := gin.New()
	router.Use(middleware.ErrorHandler())
	registerMetaRoutes(router.Group(""), reg)
	profiles := &registerProfiles{}
	router.POST("/security/profiles", handlers.NewSecurityProfileHandler(profiles, security_profile.NewService(security_profile.ServiceDeps{
		Profiles: profiles, Tx: scopeTx{}, Journal: discardJournal{}, Fields: reg,
	})).Create)
	request := func(method, path, body string, want int) []byte {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(rec, req)
		require.Equal(t, want, rec.Code, rec.Body.String())
		return rec.Body.Bytes()
	}
	var wire struct {
		Fields []map[string]any `json:"fields"`
	}
	require.NoError(t, json.Unmarshal(request("GET", "/meta/probe", "", 200), &wire))
	keys := map[string]any{}
	for _, field := range wire.Fields {
		require.NotContains(t, field, "column")
		require.NotContains(t, field, "DBColumn")
		require.NotContains(t, field, "dbColumn")
		keys[field["name"].(string)] = field["policyKey"]
	}
	require.Equal(t, "organization_id", keys["organizationId"])
	require.NotContains(t, keys, "organization_id")
	var filters []metadata.FilterFieldMeta
	require.NoError(t, json.Unmarshal(request("GET", "/meta/probe/filters", "", 200), &filters))
	names := make([]string, 0, len(filters))
	for _, f := range filters {
		names = append(names, f.Key)
	}
	require.Contains(t, names, "organizationId")
	require.NotContains(t, names, "organization_id")
	save := func(key string, want int) {
		request("POST", "/security/profiles", `{"code":"PROBE","name":"Probe","fieldPolicies":[{"entityName":"probe","action":"read","allowedFields":["*","-`+key+`"]}]}`, want)
	}
	save("organization_id", 201)
	require.NotNil(t, profiles.saved)
	profiles.saved = nil
	save("organizationId", 400)
	require.Nil(t, profiles.saved)
}
