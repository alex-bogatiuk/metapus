package content_test

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/content"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/configuration"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
)

func TestAutomotiveKeepsTheConfigurationContract(t *testing.T) {
	t.Parallel()
	cfg := content.Automotive()
	require.Equal(t, "21.7.0", cfg.APIVersion())
	require.Equal(t, "21.7.0", cfg.Base().APIVersion())
	require.Equal(t, "14.1.0", cfg.BaseVersion())
	base, ok := cfg.Base().(configuration.Versioned)
	require.True(t, ok)
	require.Equal(t, "14.1.0", base.Version())
	_, err := sdktest.Assemble(cfg)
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

func TestAutomotiveOptionalProcessingsDeclareFunctionalOptions(t *testing.T) {
	gin.SetMode(gin.TestMode)
	reg := sdktest.Compose(content.Automotive())
	router := gin.New()
	sdktest.RegisterProcessingRoutes(router.Group(""), reg, nil, nil)

	ctx := appctx.WithUser(t.Context(), &appctx.UserContext{IsAdmin: true})
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/processings", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	var list []struct {
		Key    string `json:"key"`
		Option string `json:"option"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &list))
	byKey := make(map[string]string, len(list))
	for _, p := range list {
		byKey[p.Key] = p.Option
	}
	want := map[string]string{
		"estimate_pick":        "auto_service",
		"estimate_versions":    "auto_service",
		"inspection_revisions": "auto_service",
		"repair_reception":     "auto_service",
		"vehicle_handover":     "auto_service",
		"work_sheet":           "auto_service",
		"service_appointments": "auto_service",
		"service_reminders":    "auto_service",
		"car_recommendations":  "auto_service",
		"work_substitute":      "work_orders",
		"work_order_supply":    "work_orders",
		"work_execution":       "work_execution",
		"resource_schedule":    "resource_scheduling",
		"retail_pos":           "retail",
	}
	for key, option := range want {
		require.Equal(t, option, byKey[key], "processing %s must declare option %q", key, option)
	}
}
