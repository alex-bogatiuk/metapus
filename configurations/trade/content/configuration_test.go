package content_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/configuration"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

func TestTradeKeepsTheConfigurationContract(t *testing.T) {
	t.Parallel()
	cfg := content.Trade()
	require.Equal(t, "11.7.0", cfg.APIVersion())
	require.Equal(t, "6.2.0", cfg.(configuration.Versioned).Version())
	sdktest.Check(t, cfg)
}
