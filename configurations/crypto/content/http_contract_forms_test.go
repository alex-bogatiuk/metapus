package content_test

import (
	"github.com/alex-bogatiuk/metapus/pkg/sdk/configuration"
	"testing"

	"github.com/alex-bogatiuk/metapus/configurations/crypto/content"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/contracts"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/http/v1"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/stretchr/testify/require"
)

func TestEveryBuiltInFactoryHasConcreteFormContracts(t *testing.T) {
	factories := sdktest.Compose(content.Crypto(content.Services{}))
	routes := map[string]contracts.RouteContract{}
	for _, route := range sdktest.HTTPRoutes(sdktest.HTTPContractBundles(content.Crypto(content.Services{}), configuration.Extensions)...) {
		routes[route.Scope+" "+route.Method+" "+route.Path] = route
	}
	check := func(prefix string, canCreate, canUpdate bool) {
		operations := []struct{ method, suffix string }{{"GET", "/:id"}}
		if canCreate {
			operations = append(operations, struct{ method, suffix string }{"POST", ""})
		}
		if canUpdate {
			operations = append(operations, struct{ method, suffix string }{"PUT", "/:id"})
		}
		for _, operation := range operations {
			key := "api " + operation.method + " " + prefix + operation.suffix
			route, ok := routes[key]
			require.True(t, ok, "factory lacks HTTP contract: %s", key)
			require.NotEmpty(t, route.Response, key)
			if operation.method != "GET" {
				require.NotEmpty(t, route.Request, key)
			}
		}
	}
	for _, factory := range factories.Catalogs() {
		check("/catalog/"+factory.RoutePrefix(), true, true)
	}
	for _, factory := range factories.Documents() {
		canCreate, canUpdate := true, true
		if provider, ok := factory.(v1.DocumentCapabilitiesProvider); ok {
			caps := provider.DocumentCapabilities()
			canCreate = caps.Create
			canUpdate = caps.Update
		}
		check("/document/"+factory.RoutePrefix(), canCreate, canUpdate)
	}
}
