package handlers

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/application/automation"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/tenantdb"
	"github.com/alex-bogatiuk/metapus/pkg/logger"
)

const _maxWebhookBody = 256 * 1024

type AutomationWebhookHandler struct {
	*BaseHandler
	service *automation.WebhookService
	manager *tenantdb.Manager
	limit   *middleware.RateLimiter
}

func NewAutomationWebhookHandler(service *automation.WebhookService, manager *tenantdb.Manager, limit *middleware.RateLimiter) *AutomationWebhookHandler {
	return &AutomationWebhookHandler{BaseHandler: NewBaseHandler(), service: service, manager: manager, limit: limit}
}

func (h *AutomationWebhookHandler) unauthorized(c *gin.Context, reason string) {
	logger.Warn(c.Request.Context(), "incoming webhook rejected", "reason", reason)
	c.Header("WWW-Authenticate", "Bearer")
	h.Error(c, apperror.NewUnauthorized("invalid webhook credentials"))
}

func (h *AutomationWebhookHandler) Accept(c *gin.Context) {
	tenantID, tenantErr := id.Parse(c.Param("tenantId"))
	ruleID, ruleErr := id.Parse(c.Param("ruleId"))
	parts := strings.Fields(c.GetHeader("Authorization"))
	if tenantErr != nil || ruleErr != nil || id.IsNil(tenantID) || id.IsNil(ruleID) || len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		h.unauthorized(c, "invalid path or authorization header")
		return
	}
	ctx, release, err := middleware.BindTenant(c.Request.Context(), h.manager, tenantID.String())
	if err != nil {
		h.tenantError(c, err)
		return
	}
	defer release()
	active, err := h.service.Authenticate(ctx, ruleID, parts[1])
	if err != nil {
		if appErr, ok := apperror.AsAppError(err); ok && appErr.HTTPStatus == http.StatusUnauthorized {
			c.Header("WWW-Authenticate", "Bearer")
		}
		h.Error(c, err)
		return
	}
	if !h.limit.Check(c, tenantID.String()+"/"+ruleID.String()) {
		return
	}
	if !active {
		h.Error(c, apperror.NewConflict("webhook rule is disabled"))
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, _maxWebhookBody))
	if err != nil {
		appErr := apperror.NewValidation("invalid webhook body")
		var limitErr *http.MaxBytesError
		if errors.As(err, &limitErr) {
			appErr.HTTPStatus = http.StatusRequestEntityTooLarge
			appErr.Message = "webhook body exceeds 256 KiB"
		}
		h.Error(c, appErr)
		return
	}
	if err := h.service.Accept(ctx, ruleID, body); err != nil {
		h.Error(c, err)
		return
	}
	c.Status(http.StatusAccepted)
}

func (h *AutomationWebhookHandler) tenantError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, tenant.ErrTenantNotFound), errors.Is(err, tenant.ErrTenantNotActive):
		h.unauthorized(c, err.Error())
	case errors.Is(err, tenant.ErrMaxPoolLimit), errors.Is(err, tenant.ErrSchemaMismatch):
		appErr := apperror.NewInternal(err)
		appErr.HTTPStatus = http.StatusServiceUnavailable
		h.Error(c, appErr)
	default:
		h.Error(c, apperror.NewInternal(err))
	}
}
