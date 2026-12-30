package configuration_test

import (
	"context"
	"fmt"
	"io/fs"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/configuration"
	"github.com/alex-bogatiuk/metapus/internal/configuration/none"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	"github.com/alex-bogatiuk/metapus/internal/domain/posting"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
	"github.com/alex-bogatiuk/metapus/pkg/sdk"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
)

// layer is a configuration of a stack under test: none's behaviour with its
// own name, migrations, version and registration log.
type layer struct {
	configuration.Configuration
	name           string
	version        string
	apiVersion     string
	migrations     fs.FS
	log            *[]string
	modules        []posting.Module
	register       func(*v1.FactoryRegistry)
	serverRegister func(*v1.FactoryRegistry)
}

func (l layer) Name() string       { return l.name }
func (l layer) Version() string    { return l.version }
func (l layer) APIVersion() string { return l.apiVersion }
func (l layer) Migrations() fs.FS  { return l.migrations }
func (l layer) Register(reg *v1.FactoryRegistry) {
	*l.log = append(*l.log, l.name)
	if l.register != nil {
		l.register(reg)
	}
}
func (l layer) Server(context.Context, configuration.ServerEnv) (configuration.Server, error) {
	return configuration.Server{PostingModules: l.modules, Register: l.serverRegister}, nil
}
func (l layer) Seed(context.Context, configuration.SeedEnv) error {
	*l.log = append(*l.log, "seed "+l.name)
	return nil
}

type addOn struct {
	layer
	base        configuration.Configuration
	baseVersion string
}

func (a addOn) Base() configuration.Configuration { return a.base }
func (a addOn) BaseVersion() string               { return a.baseVersion }

func migrations(highest string) fs.FS {
	return fstest.MapFS{highest + "_probe.sql": {Data: []byte("-- +goose Up\nSELECT 1;\n")}}
}

func stack(log *[]string) (layer, addOn) {
	base := layer{Configuration: none.New(), name: "store", version: "1.4.0", apiVersion: sdk.APIVersion, migrations: migrations("00003"), log: log}
	shop := addOn{layer: layer{Configuration: none.New(), name: "shop", apiVersion: sdk.APIVersion, log: log}, base: base, baseVersion: "1.2.0"}
	return base, shop
}

func TestAnAddOnIsAssembledOnItsBase(t *testing.T) {
	t.Parallel()
	var log []string
	base, shop := stack(&log)
	require.Equal(t, []configuration.Configuration{base, shop}, configuration.Stack(shop))
	require.Equal(t, []configuration.Configuration{base}, configuration.Stack(base))
	require.Equal(t, "store", configuration.BaseName(shop))
	require.Equal(t, "shop", configuration.AddOnName(shop))
	require.Empty(t, configuration.AddOnName(base))

	app, err := configuration.Assemble(shop)
	require.NoError(t, err)
	require.Equal(t, "shop", app.Name())
	require.Equal(t, []configuration.Configuration{base, shop}, configuration.Stack(app), "the assembled application keeps its layers")
	again, err := configuration.Assemble(app)
	require.NoError(t, err)
	require.Equal(t, app, again)

	configuration.Compose(shop)
	require.Equal(t, []string{"store", "shop"}, log, "the base registers first")
	log = nil
	require.NoError(t, app.Seed(context.Background(), configuration.SeedEnv{}))
	require.Equal(t, []string{"seed store", "seed shop"}, log, "the base seeds first")
}

type pointAnswer string

func (a pointAnswer) String() string { return string(a) }

func TestStackResolvesReplacementPoints(t *testing.T) {
	t.Parallel()
	var log []string
	base, shop := stack(&log)
	point := v1.NewPoint[fmt.Stringer]("stack_point")
	var declared *v1.DeclaredPoint[fmt.Stringer]
	base.register = func(reg *v1.FactoryRegistry) {
		declared = v1.DeclarePoint[fmt.Stringer](reg, point, pointAnswer("base"))
	}
	shop.base = base
	shop.register = func(reg *v1.FactoryRegistry) {
		v1.ReplacePoint(reg, point, func(next fmt.Stringer) fmt.Stringer { return pointAnswer(next.String() + " and add-on") })
	}
	configuration.Compose(base)
	require.Equal(t, "base", declared.Get().String())
	configuration.Compose(shop)
	require.Equal(t, "base and add-on", declared.Get().String())

	shop.serverRegister = func(reg *v1.FactoryRegistry) {
		v1.ReplacePoint(reg, point, func(next fmt.Stringer) fmt.Stringer { return pointAnswer(next.String() + " at server start") })
	}
	app := configuration.MustAssemble(shop)
	server, err := app.Server(t.Context(), configuration.ServerEnv{})
	require.NoError(t, err)
	configuration.Compose(configuration.WithRegister(app, server.Register))
	require.Equal(t, "base at server start", declared.Get().String())

	configuration.OwnHTTPContractBundles(base)
	require.Equal(t, "base", declared.Get().String())

	shop.register = func(reg *v1.FactoryRegistry) {
		v1.ReplacePoint(reg, point, func(fmt.Stringer) fmt.Stringer { return nil })
	}
	const want = `point "stack_point": wrapper returned a nil implementation`
	require.PanicsWithValue(t, want, func() { configuration.Compose(shop) })
	require.PanicsWithValue(t, want, func() { configuration.OwnHTTPContractBundles(shop) })
}

func TestAnAddOnRunsOnlyOnACompatibleBase(t *testing.T) {
	t.Parallel()
	var log []string
	base, shop := stack(&log)
	require.NoError(t, configuration.CheckStack(shop))

	for name, broken := range map[string]func(*addOn){
		"a newer minor base":    func(a *addOn) { a.baseVersion = "1.5.0" },
		"another major base":    func(a *addOn) { a.baseVersion = "2.0.0" },
		"no version":            func(a *addOn) { a.baseVersion = "next" },
		"its base's name":       func(a *addOn) { a.name = "store" },
		"an unversioned base":   func(a *addOn) { a.base = none.New() },
		"an add-on as its base": func(a *addOn) { inner := *a; inner.name = "inner"; a.base = inner },
	} {
		addOn := shop
		broken(&addOn)
		require.Error(t, configuration.CheckStack(addOn), name)
		_, err := configuration.Assemble(addOn)
		require.Error(t, err, name)
	}

	tests := []struct {
		name        string
		baseVersion string
		baseAPI     string
		addOnAPI    string
		wantError   string
	}{
		{name: "both layers are compatible", baseVersion: "2.0.0", baseAPI: sdk.APIVersion, addOnAPI: sdk.APIVersion},
		{name: "base on SDK 5", baseVersion: "2.0.0", baseAPI: "5.11.0", addOnAPI: sdk.APIVersion,
			wantError: "configuration store: the platform serves API " + sdk.APIVersion + ", the configuration needs 5.11.0"},
		{name: "add-on on SDK 5", baseVersion: "2.0.0", baseAPI: sdk.APIVersion, addOnAPI: "5.11.0",
			wantError: "configuration shop: the platform serves API " + sdk.APIVersion + ", the configuration needs 5.11.0"},
		{name: "add-on for base 2 on base 1", baseVersion: "1.4.0", baseAPI: sdk.APIVersion, addOnAPI: sdk.APIVersion,
			wantError: "version 1.4.0 cannot run what was built for 2.0.0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			base, shop := base, shop
			base.version = tt.baseVersion
			base.apiVersion = tt.baseAPI
			shop.base = base
			shop.baseVersion = "2.0.0"
			shop.apiVersion = tt.addOnAPI
			err := configuration.CheckStack(shop)
			if tt.wantError == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tt.wantError)
			}
		})
	}
}

func TestTheServerPartsOfTheLayersAreMerged(t *testing.T) {
	t.Parallel()
	var log []string
	base, shop := stack(&log)
	first, second := posting.Module(nil), posting.Module(nil)
	base.modules = []posting.Module{first}
	shop.modules = []posting.Module{second}
	shop.base = base
	app := configuration.MustAssemble(shop)
	part, err := app.Server(context.Background(), configuration.ServerEnv{})
	require.NoError(t, err)
	require.Len(t, part.PostingModules, 2)
	reg := v1.NewFactoryRegistry()
	part.Register(reg)
	require.Equal(t, []string{"store", "shop"}, log, "without a register of their own the layers register as declared")
}

func TestTheTenantSchemaHoldsTheBaseAndTheAddOn(t *testing.T) {
	t.Parallel()
	var log []string
	base, shop := stack(&log)
	shop.migrations = migrations("00002")
	schema, err := configuration.ExpectedSchema(shop)
	require.NoError(t, err)
	require.Equal(t, "store", schema.Configuration)
	require.Equal(t, 3, schema.ConfigurationVersion)
	require.Equal(t, "shop", schema.AddOn)
	require.Equal(t, 2, schema.AddOnVersion)

	alone, err := configuration.ExpectedSchema(base)
	require.NoError(t, err)
	require.Empty(t, alone.AddOn)
	require.Zero(t, alone.AddOnVersion)
	require.Len(t, configuration.MigrationOptions(shop), len(configuration.MigrationOptions(base))+1, "the add-on's migrations have a history of their own")
}

type metaBase struct{ layer }

func (metaBase) MetaMigrations() fs.FS { return migrations("00001") }

func TestTheMetadataDatabaseHoldsThePartsOfTheLayers(t *testing.T) {
	t.Parallel()
	var log []string
	base, shop := stack(&log)
	require.Empty(t, configuration.MetaSources(shop), "a configuration without meta tables adds nothing")

	shop.base = metaBase{base}
	for _, app := range []configuration.Configuration{shop, configuration.MustAssemble(shop), configuration.WithRegister(configuration.MustAssemble(shop), func(*v1.FactoryRegistry) {})} {
		sources := configuration.MetaSources(app)
		require.Len(t, sources, 1, "an assembled application keeps the parts of its layers")
		require.Equal(t, "store", sources[0].Configuration)
	}
}

type movementBase struct{ layer }

func (b movementBase) Register(reg *v1.FactoryRegistry) {
	reg.RegisterDocument(v1.Document[movementContractDocument](metadata.Presentation{}))
}

type movementContractDocument struct{ entity.Document }

func (movementContractDocument) EntityDefinition() entity.Definition {
	return entity.Definition{Kind: entity.DocumentKind, Key: "movement_fixture", Name: "MovementFixture", Route: "movement-fixture", Table: "doc_movement_fixture"}
}

func (*movementContractDocument) GetDocumentType() string { return "MovementFixture" }

type movementAddOn struct {
	addOn
	movements bool
}

func (a movementAddOn) Register(reg *v1.FactoryRegistry) {
	if a.movements {
		reg.RegisterExtension(v1.AddMovements[movementContractDocument](a.Name(),
			func(context.Context, *movementContractDocument, *accumulation.Movements) error { return nil }))
	}
}

func (a movementAddOn) Server(context.Context, configuration.ServerEnv) (configuration.Server, error) {
	return configuration.Server{Register: a.Register}, nil
}

func TestAddOnMovementSourcesAreRegisteredInEachStack(t *testing.T) {
	var log []string
	base, shop := stack(&log)
	shop.base = movementBase{base}
	shop.apiVersion = sdk.APIVersion
	app := movementAddOn{addOn: shop, movements: true}
	require.NoError(t, configuration.CheckAPIVersion(app))
	require.NotPanics(t, func() { configuration.Compose(app) })

	server, err := configuration.MustAssemble(app).Server(t.Context(), configuration.ServerEnv{})
	require.NoError(t, err)
	require.NotPanics(t, func() {
		reg := configuration.Compose(configuration.WithRegister(configuration.MustAssemble(app), server.Register))
		v1.InstallRegisters(posting.NewEngine(nil), reg)
	})

	before := configuration.OwnHTTPContractBundles(movementAddOn{addOn: shop})
	require.Equal(t, before, configuration.OwnHTTPContractBundles(app))
	require.Panics(t, func() {
		configuration.Compose(base, func(reg *v1.FactoryRegistry) {
			movementBase{base}.Register(reg)
			app.Register(reg)
		})
	})

	shop.apiVersion = "99.0.0"
	require.Error(t, configuration.CheckAPIVersion(movementAddOn{addOn: shop}))
}

func TestStackDeclaresOptions(t *testing.T) {
	t.Parallel()
	var log []string
	base, shop := stack(&log)
	a := registry.NewOption("a", "A", registry.OptionEnabledByDefault())
	b := registry.NewOption("b", "B", registry.OptionDependsOn(a))
	base.register = func(reg *v1.FactoryRegistry) { registry.DeclareOption(reg, a) }
	shop.base = base
	shop.register = func(reg *v1.FactoryRegistry) { registry.DeclareOption(reg, b) }

	reg := configuration.Compose(shop)
	declared := reg.DeclaredOptions()
	require.Len(t, declared, 3)
	require.Equal(t, options.LayerPlatform, declared[0].Layer)
	require.Equal(t, "equipment", declared[0].Option.Key())
	require.False(t, declared[0].Option.EnabledByDefault())
	require.Equal(t, []options.Declared{{Option: a, Layer: options.LayerBase}, {Option: b, Layer: options.LayerAddOn}}, declared[1:])
	base.register = nil
	shop.base = base
	require.PanicsWithValue(t, `option "b": dependency "a" must be declared in an eligible layer with the same descriptor`, func() {
		configuration.Compose(shop)
	})
}
