package handlers

import (
	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/domain/auth"
	"github.com/alex-bogatiuk/metapus/internal/domain/settings"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
)

// SettingsGroupHandler serves the settings a configuration declares.
type SettingsGroupHandler struct {
	*BaseHandler
	service *settings.GroupService
}

func NewSettingsGroupHandler(base *BaseHandler, service *settings.GroupService) *SettingsGroupHandler {
	return &SettingsGroupHandler{BaseHandler: base, service: service}
}

func (h *SettingsGroupHandler) RegisterRoutes(rg *gin.RouterGroup, updateGuard gin.HandlerFunc) {
	group := rg.Group("/settings/configuration", middleware.RequirePermissionOrSystemAdmin(auth.PermissionSystemAdmin))
	group.GET("", h.list)
	group.PUT("/:key", updateGuard, h.update)
}

func (h *SettingsGroupHandler) list(c *gin.Context) {
	states, err := h.service.List(c.Request.Context())
	if err != nil {
		h.Error(c, err)
		return
	}
	response := make([]dto.SettingsGroupResponse, 0, len(states))
	for _, state := range states {
		response = append(response, dto.NewSettingsGroupResponse(state))
	}
	h.OK(c, response)
}

func (h *SettingsGroupHandler) update(c *gin.Context) {
	var req dto.UpdateSettingsGroupRequest
	if !h.BindJSON(c, &req) {
		return
	}
	state, err := h.service.Set(c.Request.Context(), c.Param("key"), req.Values, *req.Version)
	if err != nil {
		h.Error(c, err)
		return
	}
	h.OK(c, dto.NewSettingsGroupResponse(state))
}
