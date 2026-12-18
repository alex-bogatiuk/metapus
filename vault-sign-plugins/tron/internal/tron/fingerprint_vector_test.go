package tron

import (
	"testing"

	"vault-plugin-secrets-tron/internal/json"

	"github.com/stretchr/testify/require"
)

// Metapus authorizes the fingerprint of the payload it builds and the plugin
// recomputes it from the payload it signs, so both must hash the same bytes.
// The same vector and hash are asserted in Metapus
// (configurations/crypto/domain/crypto, TestCanonicalUnsignedFingerprintMatchesSigningPlugins).
// The amount exceeds 2^53: integer digits must survive canonicalization.
func TestUnsignedFingerprintMatchesMetapus(t *testing.T) {
	t.Parallel()
	got, err := UnsignedFingerprint(UnsignedTransaction{
		TxID:       "9f1c0b6c1c1d4f6f8a2e5b7c3d9e0f1a2b3c4d5e6f708192a3b4c5d6e7f80910",
		RawDataHex: "0a02abcd",
		RawData: json.RawMessage(`{"contract":[{"parameter":{"value":{"amount":100000000000000000,"owner_address":"TQrY8tryqsYVCYS3MFbtffiPp2ccyn4STm",
			"to_address":"TLyqzVGLV1srkB7dToTAEqgDSfPtXRJZYH"},"type_url":"type.googleapis.com/protocol.TransferContract"},"type":"TransferContract"}],
			"ref_block_bytes":"abcd","ref_block_hash":"0011223344556677","expiration":1700000060000,"timestamp":1700000000000}`),
		Visible: true,
	})
	require.NoError(t, err)
	require.Equal(t, "4022b1557e1f80442fbde377686cc1aa51193db7f4e26b14a5de531e5e60c42a", got)
}
