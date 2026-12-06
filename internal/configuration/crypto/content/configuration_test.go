package content_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/configuration/crypto/content"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

func TestCryptoKeepsTheConfigurationContract(t *testing.T) {
	t.Parallel()
	cfg := content.Crypto(content.Services{})
	require.Equal(t, "5.0.0", cfg.APIVersion())
	sdktest.Check(t, cfg)
}
