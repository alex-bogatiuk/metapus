//go:build integration

package v1

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/reporting/reporttest"
)

// TestReportDrillDownRoute: the route reads the report as the page formed it
// and answers with its errors.
func TestReportDrillDownRoute(t *testing.T) {
	r := reporttest.NewRegisters(t)
	gin.SetMode(gin.TestMode)
	permissions := reporttest.RegisterPermissions
	router := gin.New()
	router.Use(middleware.ErrorHandler(), func(c *gin.Context) {
		set := map[string]struct{}{}
		for _, permission := range permissions {
			set[permission] = struct{}{}
		}
		c.Set("permissions_set", set)
		c.Request = c.Request.WithContext(r.Context(permissions...))
		c.Next()
	})
	mountDatasetReports(router.Group("/reports"), r.Compiler, nil, r.Compiler.AllDatasets())
	post := func(body string) (int, map[string]any) {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/reports/debts-balances_and_turnovers/drilldown", strings.NewReader(body)))
		var answer map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &answer), w.Body.String())
		return w.Code, answer
	}
	query := `"query":{"select":["lot","quantity_closing"],"filters":{"from_date":"2026-02-01","to_date":"2026-02-28"}}`

	status, answer := post(`{` + query + `,"column":"quantity_closing","row":{"lot":"L1"}}`)
	require.Equal(t, http.StatusOK, status, answer)
	require.Equal(t, "19", answer["total"])
	require.EqualValues(t, 4, answer["totalItems"])
	require.Len(t, answer["items"], 4)

	status, answer = post(`{` + query + `,"column":"quantity_closing"}`)
	require.Equal(t, http.StatusBadRequest, status)
	require.Contains(t, answer["message"], "Партия")
	status, _ = post(`{` + query + `,"column":"quantity_closing","row":{"lot":"L4"}}`)
	require.Equal(t, http.StatusConflict, status)
	status, _ = post(`{"query":{"dataset":"debts-balances"},"column":"quantity","row":{}}`)
	require.Equal(t, http.StatusBadRequest, status)

	for _, denied := range []string{"register:debts:read", "report:debts-balances_and_turnovers:read"} {
		permissions = nil
		for _, permission := range reporttest.RegisterPermissions {
			if permission != denied {
				permissions = append(permissions, permission)
			}
		}
		status, _ = post(`{` + query + `,"column":"quantity_closing","row":{"lot":"L1"}}`)
		require.Equal(t, http.StatusForbidden, status, denied)
	}
}
