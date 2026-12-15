package v1

import (
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type fixtureRateRoutes struct{}

func (fixtureRateRoutes) RoutePrefix() string                         { return "fixture-rates" }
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
