package handlers

import (
	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/auth"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
)

type OptionsHandler struct {
	*BaseHandler
	service *options.Service
}

func NewOptionsHandler(base *BaseHandler, service *options.Service) *OptionsHandler {
	return &OptionsHandler{BaseHandler: base, service: service}
}

func (h *OptionsHandler) RegisterRoutes(rg *gin.RouterGroup, updateGuard gin.HandlerFunc) {
	rg.GET("/options", h.list)
	rg.PUT("/options/:key", middleware.RequirePermissionOrSystemAdmin(auth.PermissionSystemAdmin), updateGuard, h.update)
}

func (h *OptionsHandler) list(c *gin.Context) {
	states, err := h.service.List(c.Request.Context())
	h.respond(c, states, err)
}

func (h *OptionsHandler) update(c *gin.Context) {
	var req dto.UpdateOptionRequest
	if !h.BindJSON(c, &req) {
		return
	}
	user, err := id.Parse(h.GetUserID(c))
	if err != nil {
		h.Error(c, apperror.NewInternal(err))
		return
	}
	states, err := h.service.Set(c.Request.Context(), c.Param("key"), *req.Enabled, &user)
	h.respond(c, states, err)
}

func (h *OptionsHandler) respond(c *gin.Context, states []options.State, err error) {
	if err != nil {
		h.Error(c, err)
		return
	}
	response := make([]dto.OptionResponse, 0, len(states))
	for _, state := range states {
		response = append(response, dto.OptionResponse(state))
	}
	h.OK(c, response)
}
