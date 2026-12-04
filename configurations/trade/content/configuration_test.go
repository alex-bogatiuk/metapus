package content_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

func TestTradeKeepsTheConfigurationContract(t *testing.T) {
	t.Parallel()
	cfg := content.Trade()
	require.Equal(t, "4.0.0", cfg.APIVersion())
	sdktest.Check(t, cfg)
}
