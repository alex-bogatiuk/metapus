package retailcloud

import (
	"context"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/billing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/billing_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/http/middleware"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/http/v1"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
)

const NotificationPath = "/trade/sbp/:channel"

type Notifications struct{}

func channelMap(raw string) map[string]string {
	channels := map[string]string{}
	for _, pair := range strings.Split(raw, ",") {
		if k, v, ok := strings.Cut(pair, "="); ok && k != "" && v != "" {
			if _, duplicate := channels[k]; duplicate {
				return nil
			}
			channels[k] = v
		} else {
			return nil
		}
	}
	return channels
}
func (Notifications) RegisterRoutes(rc v1.RouteContext) {
	channels := channelMap(os.Getenv("TRADE_SBP_CHANNELS"))
	rc.API.POST(NotificationPath, func(c *gin.Context) {
		tenantID := channels[c.Param("channel")]
		if tenantID == "" || rc.Config.TenantManager == nil || c.GetHeader(middleware.TenantHeader) != "" || c.Request.URL.RawQuery != "" {
			c.AbortWithStatus(http.StatusNotFound)
			return
		}
		ctx, release, err := middleware.BindTenant(c.Request.Context(), rc.Config.TenantManager, tenantID)
		if err != nil {
			c.AbortWithStatus(http.StatusServiceUnavailable)
			return
		}
		defer release()
		c.Request = c.Request.WithContext(ctx)
		Receive(c)
	})
}

// Receive consumes only authenticated evidence. It has no document writer.
// No body, payer information, token or provider error is logged.
func Receive(c *gin.Context) {
	raw, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10))
	if err != nil {
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}
	n, err := ParseNotice(raw)
	if err != nil {
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}
	ctx := c.Request.Context()
	var bank SBP
	var r *billing.Request
	tx := postgres.MustGetTxManager(ctx)
	err = tx.RunInTransaction(ctx, func(ctx context.Context) error {
		var e error
		r, e = billing_repo.Request(ctx, n.Request, true)
		if e != nil || r == nil || r.Payload == "" {
			return billing.Conflict()
		}
		bank, e = ConnectSBP(ctx, r.Account)
		if e != nil || !bank.Verify(n, *r) {
			return billing.Conflict()
		}
		return nil
	})
	if err != nil {
		c.AbortWithStatus(http.StatusForbidden)
		return
	}
	if !r.Terminal() {
		checked, e := bank.Execute(ctx, *r, false)
		if e != nil || !checked.Terminal() && n.fields["Status"] == "CONFIRMED" {
			c.AbortWithStatus(http.StatusServiceUnavailable)
			return
		}
		if checked.Terminal() {
			if e = billing_repo.Complete(ctx, checked); e != nil {
				stored, e := billing_repo.Request(ctx, r.ID, true)
				if e != nil || stored == nil || stored.State != checked.State || stored.Payment != checked.Payment {
					c.AbortWithStatus(http.StatusServiceUnavailable)
					return
				}
			}
		}
	}
	if err = billing_repo.Notify(ctx, r.ID); err != nil {
		c.AbortWithStatus(http.StatusServiceUnavailable)
		return
	}
	c.String(http.StatusOK, "OK")
}
