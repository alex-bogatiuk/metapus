//go:build integration

package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
)

func TestCommandReplayKeepsAccepted(t *testing.T) {
	db := testsupport.NewSecurityTenants(t)[0]
	ctx := db.Context(appctx.UserContext{UserID: id.New().String()})
	router := gin.New()
	calls := 0
	router.POST("/accept", CommandIdempotency(true), func(c *gin.Context) { calls++; c.JSON(http.StatusAccepted, gin.H{"queued": true}) })
	for _, want := range []string{"", "true"} {
		r := httptest.NewRequestWithContext(ctx, http.MethodPost, "/accept", nil)
		r.Header.Set(HeaderIdempotencyKey, "accept")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		require.Equal(t, http.StatusAccepted, w.Code, w.Body.String())
		require.Equal(t, want, w.Header().Get(HeaderIdempotentReplayed))
		require.JSONEq(t, `{"queued":true}`, w.Body.String())
	}
	require.Equal(t, 1, calls)
}
