package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/application/registermaintenance"
)

// RegisterMaintenanceHandler serves the checks, rebuilds and statistics of
// accumulation registers under /system/diagnostics/registers.
type RegisterMaintenanceHandler struct {
	service *registermaintenance.Service
}

// NewRegisterMaintenanceHandler creates the handler.
func NewRegisterMaintenanceHandler(service *registermaintenance.Service) *RegisterMaintenanceHandler {
	return &RegisterMaintenanceHandler{service: service}
}

// CheckIntegrity handles GET /system/diagnostics/registers/integrity; the
// query parameter register limits the check to one register.
func (h *RegisterMaintenanceHandler) CheckIntegrity(c *gin.Context) {
	result, err := h.service.Check(c.Request.Context(), c.Query("register"))
	respondMaintenance(c, result, err)
}

// Rebuild handles POST /system/diagnostics/registers/:key/rebuild.
func (h *RegisterMaintenanceHandler) Rebuild(c *gin.Context) {
	result, err := h.service.Rebuild(c.Request.Context(), c.Param("key"), c.ClientIP())
	respondMaintenance(c, result, err)
}

// Analyze handles POST /system/diagnostics/registers/analyze.
func (h *RegisterMaintenanceHandler) Analyze(c *gin.Context) {
	result, err := h.service.Analyze(c.Request.Context(), c.ClientIP())
	respondMaintenance(c, result, err)
}

func respondMaintenance(c *gin.Context, result any, err error) {
	if err != nil {
		_ = c.Error(err)
		c.Abort()
		return
	}
	c.JSON(http.StatusOK, result)
}
