package handlers

import (
	"context"
	"net/http"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
	"github.com/gin-gonic/gin"
)

func (h *CatalogHandler[T, CreateDTO, UpdateDTO]) Count(c *gin.Context) {
	filter, err := h.catalogFilter(c)
	if err != nil {
		h.Error(c, err)
		return
	}
	countList(c, h.BaseHandler, h.entityName, filter, h.service.List)
}

func (h *BaseDocumentHandler[T, CreateDTO, UpdateDTO]) Count(c *gin.Context) {
	filter, err := h.ParseListFilter(c, "-date")
	if err != nil {
		h.Error(c, err)
		return
	}
	countList(c, h.BaseHandler, h.entityName, filter, h.service.List)
}

func countList[T any](c *gin.Context, h *BaseHandler, key string, filter domain.ListFilter, list func(context.Context, domain.ListFilter) (domain.CursorListResult[T], error)) {
	if filter.CursorReq != nil {
		h.Error(c, apperror.NewValidation("count does not accept a cursor"))
		return
	}
	ctx := c.Request.Context()
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		h.Error(c, apperror.NewForbidden("authorized reader is unavailable"))
		return
	}
	if _, err := reads.Require(ctx, key); err != nil {
		h.Error(c, err)
		return
	}
	filter.CountOnly = true
	result, err := list(ctx, filter)
	if err != nil {
		h.Error(c, err)
		return
	}
	c.JSON(http.StatusOK, dto.ListCountResponse{TotalCount: result.TotalCount})
}
