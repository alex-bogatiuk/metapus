package content

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

// The viewer profile's field policies (seeded in
// db/configuration/crypto/00001_crypto_core.sql and offered as the viewer
// preset in frontend/configuration/crypto/lib/security.ts) name entities by
// key and fields by DB column, as the server checks them.
func TestCryptoViewerFieldPoliciesNameCheckedColumns(t *testing.T) {
	registry := sdktest.BuildReadRegistry(sdktest.Compose(Crypto(Services{})))
	for entity, columns := range map[string][]string{
		"crypto_invoice": {"expected_amount", "received_amount"},
		"crypto_payment": {"amount"},
	} {
		fields, _, ok := registry.FieldPolicyVocabulary(entity)
		require.True(t, ok, entity)
		for _, column := range columns {
			require.True(t, fields[column], "%s has no field %s", entity, column)
		}
	}
}
