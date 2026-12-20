package handlers

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/application/processmonitor"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/domain/diagnostics"
)

// ProcessMonitorHandler serves the process monitor under
// /system/diagnostics/processes.
type ProcessMonitorHandler struct {
	service *processmonitor.Service
}

// NewProcessMonitorHandler creates the handler.
func NewProcessMonitorHandler(service *processmonitor.Service) *ProcessMonitorHandler {
	return &ProcessMonitorHandler{service: service}
}

// List handles GET /system/diagnostics/processes.
func (h *ProcessMonitorHandler) List(c *gin.Context) {
	result, err := h.service.Snapshot(c.Request.Context())
	respondMaintenance(c, result, err)
}

// Cancel handles POST /system/diagnostics/processes/:pid/cancel.
func (h *ProcessMonitorHandler) Cancel(c *gin.Context) {
	pid, err := strconv.ParseInt(c.Param("pid"), 10, 32)
	if err != nil {
		respondMaintenance(c, nil, apperror.NewValidation("Некорректный номер процесса"))
		return
	}
	var request diagnostics.CancelQueryRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		respondMaintenance(c, nil, apperror.NewInvalidRequest(err))
		return
	}
	result, err := h.service.Cancel(c.Request.Context(), int32(pid), request.QueryStart, c.ClientIP())
	respondMaintenance(c, result, err)
}
