package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestRateLimiterRefillsAndEvictsWithoutBackgroundLifetime(t *testing.T) {
	now := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	limiter := NewRateLimiter(1, 2, func() time.Time { return now })
	require.Zero(t, limiter.retryAfter("one"))
	require.Zero(t, limiter.retryAfter("one"))
	require.Equal(t, 1, limiter.retryAfter("one"))
	now = now.Add(time.Second)
	require.Zero(t, limiter.retryAfter("one"))
	now = now.Add(11 * time.Minute)
	require.Zero(t, limiter.retryAfter("two"))
	require.NotContains(t, limiter.buckets, "one")
}

func TestRateLimit(t *testing.T) {
	now := time.Now()
	limiter := NewRateLimiter(0.5, 1, func() time.Time { return now })
	router := gin.New()
	router.Use(ErrorHandler())
	router.GET("/", limiter.ByIP(), func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})
	request := func(ip string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.RemoteAddr = ip + ":1234"
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}
	require.Equal(t, 204, request("192.0.2.1").Code)
	w := request("192.0.2.1")
	require.Equal(t, 429, w.Code)
	require.Equal(t, "2", w.Header().Get("Retry-After"))
	require.Contains(t, w.Body.String(), `"retryAfterSeconds":2`)
	require.Equal(t, 204, request("192.0.2.2").Code)
	now = now.Add(2 * time.Second)
	require.Equal(t, 204, request("192.0.2.1").Code)
}
