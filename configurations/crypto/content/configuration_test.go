package content_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/crypto/content"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

func TestCryptoKeepsTheConfigurationContract(t *testing.T) {
	t.Parallel()
	cfg := content.Crypto(content.Services{})
	require.Equal(t, "11.10.0", cfg.APIVersion())
	sdktest.Check(t, cfg)
}
