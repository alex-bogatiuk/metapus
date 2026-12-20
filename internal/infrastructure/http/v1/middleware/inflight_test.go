package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/diagnostics"
)

// A request is in the list while its handler runs, and leaves it when the
// handler panics too.
func TestInFlightRequestsWhileTheHandlerRuns(t *testing.T) {
	t.Parallel()
	tracker := diagnostics.NewInFlightTracker()
	router := gin.New()
	router.Use(gin.CustomRecoveryWithWriter(nil, func(c *gin.Context, _ any) { c.AbortWithStatus(http.StatusInternalServerError) }), InFlightRequests(tracker))
	router.GET("/items/:id", func(c *gin.Context) {
		running := tracker.ListByTenant("a", time.Now())
		require.Len(t, running, 1)
		require.Equal(t, "/items/:id", running[0].Route)
		if c.Param("id") == "broken" {
			panic("broken")
		}
	})
	for id, status := range map[string]int{"1": http.StatusOK, "broken": http.StatusInternalServerError} {
		req := httptest.NewRequest(http.MethodGet, "/items/"+id, http.NoBody)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req.WithContext(tenant.WithTenant(req.Context(), &tenant.Tenant{ID: "a"})))
		require.Equal(t, status, w.Code)
		require.Empty(t, tracker.ListByTenant("a", time.Now()))
	}
}
