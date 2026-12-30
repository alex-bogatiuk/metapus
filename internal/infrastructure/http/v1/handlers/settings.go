package handlers

import (
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/domain/auth"
	"github.com/alex-bogatiuk/metapus/internal/domain/settings"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
)

// SettingsHandler handles system settings endpoints.
type SettingsHandler struct {
	*BaseHandler
	repo settings.Repository
}

// NewSettingsHandler creates a new settings handler.
func NewSettingsHandler(base *BaseHandler, repo settings.Repository) *SettingsHandler {
	return &SettingsHandler{
		BaseHandler: base,
		repo:        repo,
	}
}

// GetGeneral handles GET /settings/general — returns tenant-wide locale settings
// (IANA timezone) needed by all authenticated users to interpret document dates
// and timestamps consistently with the server's TenantLocation.
func (h *SettingsHandler) GetGeneral(c *gin.Context) {
	ctx := c.Request.Context()

	s, err := h.repo.Get(ctx)
	if err != nil {
		h.Error(c, err)
		return
	}

	c.JSON(http.StatusOK, s.General)
}

// Get handles GET /settings — returns the full settings object.
func (h *SettingsHandler) Get(c *gin.Context) {
	ctx := c.Request.Context()

	s, err := h.repo.Get(ctx)
	if err != nil {
		h.Error(c, err)
		return
	}

	c.JSON(http.StatusOK, s)
}

// UpdateSection handles PATCH /settings/:section — updates a single section with optimistic locking.
func (h *SettingsHandler) UpdateSection(c *gin.Context) {
	ctx := c.Request.Context()

	section := c.Param("section")
	if section == "" {
		h.Error(c, apperror.NewValidation("section parameter is required"))
		return
	}

	const maxSettingsBody = 1 << 20 // 1 MiB
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, maxSettingsBody+1))
	if err != nil {
		h.Error(c, apperror.NewValidation("failed to read request body"))
		return
	}
	if len(body) > maxSettingsBody {
		appErr := apperror.NewValidation("request body too large")
		appErr.HTTPStatus = http.StatusRequestEntityTooLarge
		h.Error(c, appErr)
		return
	}

	var req dto.SettingsSectionRequest[json.RawMessage]
	if err := json.Unmarshal(body, &req); err != nil {
		h.Error(c, apperror.NewInvalidRequest(err))
		return
	}

	if len(req.Data) == 0 {
		h.Error(c, apperror.NewValidation("data field is required"))
		return
	}

	updated, err := h.repo.UpdateSection(ctx, section, req.Data, req.Version)
	if err != nil {
		h.Error(c, err)
		return
	}

	c.JSON(http.StatusOK, updated)
}

// RegisterRoutes registers settings routes on the given router group.
func (h *SettingsHandler) RegisterRoutes(rg *gin.RouterGroup, updateGuards ...gin.HandlerFunc) {
	rg.GET("/settings/general", h.GetGeneral)

	sg := rg.Group("/settings")
	sg.Use(middleware.RequirePermissionOrSystemAdmin(auth.PermissionSystemAdmin))
	{
		sg.GET("", h.Get)
		sg.PATCH("/:section", appendRouteGuards(updateGuards, h.UpdateSection)...)
	}
}
