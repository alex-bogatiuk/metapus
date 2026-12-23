package content

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/crypto/domain/crypto/cryptointegrations"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/integrations"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/metadata"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

// Composing the application lists its catalog's providers, the crypto ones
// included, as the values of integration accounts' and pools' provider.
func TestIntegrationProviderMetadataIncludesAllRegisteredProfiles(t *testing.T) {
	sdktest.Compose(Crypto(Services{}))
	for _, model := range []any{integrations.Account{}, integrations.Pool{}} {
		definition := sdktest.InspectMetadata(model, "", metadata.TypeCatalog)
		found := false
		for _, field := range definition.Fields {
			if field.Name != "provider" {
				continue
			}
			found = true
			require.Len(t, field.EnumValues, len(cryptointegrations.Catalog().Providers()))
			require.Contains(t, field.EnumValues, metadata.EnumValue{Value: "infura", Label: "Infura"})
		}
		require.True(t, found)
	}
}
