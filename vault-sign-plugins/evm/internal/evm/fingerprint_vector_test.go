package evm

import (
	"testing"

	gethtypes "github.com/ethereum/go-ethereum/core/types"
	"github.com/stretchr/testify/require"
)

// Metapus authorizes the fingerprint of the payload it builds and the plugin
// recomputes it from the payload it signs, so both must hash the same bytes.
// The same vector and hash are asserted in Metapus
// (configurations/crypto/domain/crypto, TestCanonicalUnsignedFingerprintMatchesSigningPlugins).
func TestUnsignedFingerprintMatchesMetapus(t *testing.T) {
	t.Parallel()
	got, err := UnsignedFingerprint(UnsignedTransaction{
		ChainID: "1", Nonce: "7", MaxPriorityFeePerGasWei: "1000000000", MaxFeePerGasWei: "30000000000", GasLimit: 21000,
		To: "0x1111111111111111111111111111111111111111", ValueWei: "1000000000000000000", Data: "0x", AccessList: gethtypes.AccessList{},
	})
	require.NoError(t, err)
	require.Equal(t, "c1fff96b0318888be344f00eef9cdc71e69d12773582cfa5a11e5c7a5991ca71", got)
}
