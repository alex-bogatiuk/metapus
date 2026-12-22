package handlers

import (
	"net/http"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
	"github.com/gin-gonic/gin"
)

func (h *CatalogHandler[T, CreateDTO, UpdateDTO]) Lookup(c *gin.Context) {
	if v := c.Query("isFolder"); v != "" && v != "true" && v != "false" {
		h.Error(c, apperror.NewValidation("invalid isFolder"))
		return
	}
	filter, err := h.catalogFilter(c)
	if err != nil {
		h.Error(c, err)
		return
	}
	lookup(c, h.BaseHandler, h.entityName, filter, h.service)
}

func (h *BaseDocumentHandler[T, CreateDTO, UpdateDTO]) Lookup(c *gin.Context) {
	filter, err := h.ParseListFilter(c, "-date")
	if err != nil {
		h.Error(c, err)
		return
	}
	if c.Query("parentId") != "" || c.Query("isFolder") != "" {
		h.Error(c, apperror.NewValidation("hierarchy requires a catalog"))
		return
	}
	lookup(c, h.BaseHandler, h.entityName, filter, domain.LookupFrom(h.service))
}

func lookup(c *gin.Context, h *BaseHandler, key string, filter domain.ListFilter, source domain.LookupService) {
	if c.Query("before") != "" || c.Query("around") != "" || filter.IncludeDeleted {
		h.Error(c, apperror.NewValidation("invalid lookup parameters"))
		return
	}
	ctx := c.Request.Context()
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		h.Error(c, apperror.NewForbidden("authorized reader is unavailable"))
		return
	}
	page, err := reads.Lookup(ctx, key, filter, source)
	if err != nil {
		h.Error(c, err)
		return
	}
	result := dto.LookupResponse{Items: make([]dto.LookupItem, 0, len(page.Items)), HasMore: page.HasMore, NextCursor: page.NextCursor}
	for _, row := range page.Items {
		result.Items = append(result.Items, dto.LookupItem{ID: row.ID, Name: row.Name, Code: row.Code, Number: row.Number, IsFolder: row.IsFolder, ParentID: row.ParentID})
	}
	c.JSON(http.StatusOK, result)
}
