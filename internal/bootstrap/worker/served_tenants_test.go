package worker

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"github.com/alex-bogatiuk/metapus/internal/configuration"
	"github.com/alex-bogatiuk/metapus/internal/configuration/none"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/pkg/logger"
)

func tenantAt(id string, schema tenant.Schema) *tenant.Tenant {
	return &tenant.Tenant{
		ID: id, Slug: id, Status: tenant.StatusActive,
		Configuration: schema.Configuration, SchemaVersion: schema.Version, ConfigurationSchemaVersion: schema.ConfigurationVersion,
		AddOn: schema.AddOn, AddOnSchemaVersion: schema.AddOnVersion,
	}
}

func TestTheWorkerServesTenantsOfItsStackAtItsSchema(t *testing.T) {
	expected := tenant.Schema{Configuration: "store", Version: 11, ConfigurationVersion: 3, AddOn: "shop", AddOnVersion: 2}
	with := func(change func(*tenant.Schema)) tenant.Schema {
		schema := expected
		change(&schema)
		return schema
	}
	const foreign, outdated = "tenant belongs to another configuration", "tenant is not served: its database schema does not match"
	for name, test := range map[string]struct {
		schema  tenant.Schema
		message string
		level   zapcore.Level
	}{
		"own":                         {schema: expected},
		"another configuration":       {with(func(s *tenant.Schema) { s.Configuration = "crypto" }), foreign, zapcore.InfoLevel},
		"the base without the add-on": {with(func(s *tenant.Schema) { s.AddOn, s.AddOnVersion = "", 0 }), foreign, zapcore.InfoLevel},
		"another add-on":              {with(func(s *tenant.Schema) { s.AddOn = "garage" }), foreign, zapcore.InfoLevel},
		"outdated platform":           {with(func(s *tenant.Schema) { s.Version-- }), outdated, zapcore.ErrorLevel},
		"outdated configuration":      {with(func(s *tenant.Schema) { s.ConfigurationVersion-- }), outdated, zapcore.ErrorLevel},
		"outdated add-on":             {with(func(s *tenant.Schema) { s.AddOnVersion-- }), outdated, zapcore.ErrorLevel},
		"newer than the worker":       {with(func(s *tenant.Schema) { s.Version++ }), outdated, zapcore.ErrorLevel},
	} {
		t.Run(name, func(t *testing.T) {
			core, logs := observer.New(zapcore.InfoLevel)
			worker := NewMultiTenantWorker(nil, &logger.Logger{SugaredLogger: zap.New(core).Sugar()}, expected, configuration.Compose(none.New()), configuration.Worker{}, nil)
			entry := tenantAt("acme", test.schema)

			// The registry is read every minute; the reason is logged once.
			served := worker.servedTenants(t.Context(), []*tenant.Tenant{entry})
			require.Equal(t, served, worker.servedTenants(t.Context(), []*tenant.Tenant{entry}))
			if test.message == "" {
				require.Equal(t, []*tenant.Tenant{entry}, served)
				require.Empty(t, logs.All())
				return
			}
			require.Empty(t, served)
			require.Len(t, logs.All(), 1)
			require.Contains(t, logs.All()[0].Message, test.message)
			require.Equal(t, test.level, logs.All()[0].Level)
			require.Equal(t, "acme", logs.All()[0].ContextMap()["tenant_id"])

			// Migrated, it is served, and a later mismatch is logged again.
			require.Len(t, worker.servedTenants(t.Context(), []*tenant.Tenant{tenantAt("acme", expected)}), 1)
			require.Empty(t, worker.servedTenants(t.Context(), []*tenant.Tenant{entry}))
			require.Len(t, logs.All(), 2)
		})
	}
}

func TestTheSchemaMismatchIsLoggedWithBothVersions(t *testing.T) {
	expected, err := configuration.ExpectedSchema(none.New())
	require.NoError(t, err)
	core, logs := observer.New(zapcore.InfoLevel)
	worker := NewMultiTenantWorker(nil, &logger.Logger{SugaredLogger: zap.New(core).Sugar()}, expected, configuration.Compose(none.New()), configuration.Worker{}, nil)
	old := expected
	old.Version--
	require.Empty(t, worker.servedTenants(t.Context(), []*tenant.Tenant{tenantAt("acme", old)}))
	require.Len(t, logs.All(), 1)
	require.Equal(t, old.Versions(), logs.All()[0].ContextMap()["tenant_schema"])
	require.Equal(t, expected.Versions(), logs.All()[0].ContextMap()["expected_schema"])
}
