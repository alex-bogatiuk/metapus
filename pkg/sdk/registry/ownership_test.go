package registry_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/pkg/sdk"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/configuration"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/metadata"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

type ownedPartMake struct{ entity.Catalog }

func (ownedPartMake) EntityDefinition() entity.Definition {
	return entity.Definition{Kind: entity.CatalogKind, Key: "owned_part_make", Name: "OwnedPartMake", Table: "cat_owned_part_makes", Route: "owned-part-makes"}
}

type ownedPartModel struct {
	entity.Catalog
	entity.Owned
}

func (ownedPartModel) EntityDefinition() entity.Definition {
	return entity.Definition{Kind: entity.CatalogKind, Key: "owned_part_model", Name: "OwnedPartModel", Table: "cat_owned_part_models", Route: "owned-part-models", Owner: "owned_part_make"}
}

type ownedBase struct{ configuration.Configuration }

func (ownedBase) Name() string       { return "owned_base" }
func (ownedBase) APIVersion() string { return sdk.APIVersion }
func (ownedBase) Version() string    { return "1.0.0" }
func (ownedBase) Register(reg *registry.Registry) {
	reg.RegisterCatalog(registry.Catalog[ownedPartMake](metadata.Presentation{Singular: "Марка"}))
}

type ownedAddOn struct{ ownedBase }

func (ownedAddOn) Name() string                        { return "owned_addon" }
func (a ownedAddOn) Base() configuration.Configuration { return a.ownedBase }
func (ownedAddOn) BaseVersion() string                 { return "1.0.0" }
func (ownedAddOn) Register(reg *registry.Registry) {
	reg.RegisterCatalog(registry.Catalog[ownedPartModel](metadata.Presentation{Singular: "Модель"}))
}

func TestSubordinateCatalogSDKStack(t *testing.T) {
	base := ownedBase{configuration.None()}
	for _, tt := range []struct {
		cfg  configuration.Configuration
		want []string
	}{
		{base, []string{"/api/v1/catalog/owned-part-makes"}},
		{ownedAddOn{base}, []string{"/api/v1/catalog/owned-part-makes", "/api/v1/catalog/owned-part-models"}},
	} {
		t.Run(tt.cfg.Name(), func(t *testing.T) {
			cfg, err := configuration.Assemble(tt.cfg)
			require.NoError(t, err)
			router := sdktest.NewRouter(configuration.Compose(cfg))
			var lists []string
			for _, route := range router.Routes() {
				if route.Method == "GET" && (route.Path == "/api/v1/catalog/owned-part-makes" || route.Path == "/api/v1/catalog/owned-part-models") {
					lists = append(lists, route.Path)
				}
			}
			require.ElementsMatch(t, tt.want, lists)
		})
	}
}
