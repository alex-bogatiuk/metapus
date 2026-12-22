package content_test

import (
	"io/fs"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/content"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/configuration"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

func TestAutomotiveKeepsTheConfigurationContract(t *testing.T) {
	t.Parallel()
	cfg := content.Automotive()
	require.Equal(t, "12.0.0", cfg.APIVersion())
	require.Equal(t, "12.1.0", cfg.Base().APIVersion())
	require.Equal(t, "6.0.0", cfg.BaseVersion())
	base, ok := cfg.Base().(configuration.Versioned)
	require.True(t, ok)
	require.Equal(t, "6.3.0", base.Version())
	_, err := configuration.Assemble(cfg)
	require.NoError(t, err)
	sdktest.Check(t, cfg)
}

func TestCustomerOrderRecommendationMigrationHeaderAutomotive(t *testing.T) {
	sql, err := fs.ReadFile(content.Automotive().Migrations(), "00004_automotive_customer_order_recommendations.sql")
	require.NoError(t, err)
	header, _, found := strings.Cut(string(sql), "-- +goose Up")
	require.True(t, found)
	require.Contains(t, header, "-- «Автобизнес» recommendations for the base's customer orders")
}
