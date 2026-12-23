package content_test

import (
	"testing"

	"github.com/alex-bogatiuk/metapus/configurations/crypto/content"
	"github.com/alex-bogatiuk/metapus/configurations/crypto/infrastructure/http/cryptohttp/cryptohandlers"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/configuration"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/contracts"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// The crypto service routes have wire contracts; the platform's own are
// checked by the platform (configuration/none).
func TestServiceRouteRegistrationsHaveWireContracts(t *testing.T) {
	router := gin.New()
	root := router.Group("")
	new(cryptohandlers.WithdrawalRequestWorkflowHandler).RegisterDocumentRoutes(router.Group("/document/withdrawal-request"), "document:withdrawal_request")
	new(cryptohandlers.CryptoProviderBalanceOperationHandler).RegisterCustomDocumentRoutes(router.Group("/document/crypto-provider-balance-operation"), "document:crypto_provider_balance_operation")
	guard := func(c *gin.Context) { c.Next() }
	cryptohandlers.NewWalletPoolHandler(nil, nil).RegisterRoutes(root, guard)
	cryptohandlers.NewCryptoNetworkHandler(nil, nil, nil).RegisterRoutes(root, guard)
	cryptohandlers.NewCryptoRPCConfigurationHandler(nil).RegisterRoutes(root, guard)
	registry := map[string]contracts.RouteContract{}
	for _, route := range sdktest.HTTPRoutes(sdktest.HTTPContractBundles(content.Crypto(content.Services{}), configuration.Extensions)...) {
		if route.Scope == "api" {
			registry[route.Method+" "+route.Path] = route
		}
	}
	for _, route := range router.Routes() {
		_, ok := registry[route.Method+" "+route.Path]
		require.True(t, ok, "unregistered service contract: %s %s", route.Method, route.Path)
	}
}
