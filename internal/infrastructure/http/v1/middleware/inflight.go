package middleware

import (
	"time"

	"github.com/gin-gonic/gin"

	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	domain "github.com/alex-bogatiuk/metapus/internal/domain/diagnostics"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/diagnostics"
)

// InFlightRequests keeps each request in the tracker while it runs. It stands
// after the tenant and the user are known.
func InFlightRequests(tracker *diagnostics.InFlightTracker) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		request := domain.InFlightRequest{Method: c.Request.Method, Route: c.FullPath(), StartedAt: time.Now().UTC()}
		if trace := appctx.GetTrace(ctx); trace != nil {
			request.RequestID = trace.RequestID
		}
		if user := appctx.GetUser(ctx); user != nil {
			request.UserID, request.UserEmail = user.UserID, user.Email
		}
		defer tracker.Track(tenant.GetTenantID(ctx), request)()
		c.Next()
	}
}
