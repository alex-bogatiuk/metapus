package handlers

import (
	"context"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/domain/listview"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// ListViewHandler handles list view CRUD endpoints.
type ListViewHandler struct {
	*BaseHandler
	service  *listview.Service
	registry *metadata.Registry
}

// NewListViewHandler creates a new list view handler; registry holds the
// views the configuration ships.
func NewListViewHandler(base *BaseHandler, service *listview.Service, registry *metadata.Registry) *ListViewHandler {
	return &ListViewHandler{
		BaseHandler: base,
		service:     service,
		registry:    registry,
	}
}

// GetList handles GET /me/list-views/:entityType
func (h *ListViewHandler) GetList(c *gin.Context) {
	ctx := c.Request.Context()

	entityType := c.Param("entityType")
	if entityType == "" {
		h.Error(c, apperror.NewValidation("entityType is required"))
		return
	}

	list, err := h.service.GetList(ctx, entityType)
	if err != nil {
		_ = c.Error(err)
		c.Abort()
		return
	}

	shipped, err := h.shipped(ctx, entityType)
	if err != nil {
		h.Error(c, err)
		return
	}
	c.JSON(http.StatusOK, dto.MapListViewListResponse(append(shipped, list...)))
}

// shipped are the configuration's views of the list, without those by a field
// the reader may not see.
func (h *ListViewHandler) shipped(ctx context.Context, entityType string) ([]*listview.ListView, error) {
	def, ok := readableFields(ctx, h.registry, entityType).Get(entityType)
	if !ok {
		return nil, nil
	}
	seen := map[string]bool{}
	for _, field := range def.Fields {
		seen[field.Name] = true
	}
	var views []*listview.ListView
	for i, view := range def.ListViews {
		if !allSeen(view.Filters, seen) {
			continue
		}
		filters, err := json.Marshal(view.Filters)
		if err != nil {
			return nil, apperror.NewInternal(fmt.Errorf("list view %s of %s: %w", view.Key, def.Key, err))
		}
		views = append(views, &listview.ListView{
			ID:         uuid.NewSHA1(uuid.NameSpaceOID, []byte("list-view:"+def.Key+":"+view.Key)),
			EntityType: entityType, Name: view.Name, Visibility: listview.VisibilitySystem,
			SortOrder: i, BuiltIn: true, Config: listview.Config{Filters: filters},
		})
	}
	return views, nil
}

func allSeen(filters map[string]metadata.ListViewFilter, seen map[string]bool) bool {
	for field := range filters {
		if !seen[field] {
			return false
		}
	}
	return true
}

// Create handles POST /me/list-views
func (h *ListViewHandler) Create(c *gin.Context) {
	ctx := c.Request.Context()

	var req dto.CreateListViewRequest
	if !h.BindJSON(c, &req) {
		return
	}

	view := &listview.ListView{
		ID:         uuid.New(),
		EntityType: req.EntityType,
		Name:       req.Name,
		Visibility: req.Visibility,
		IsDefault:  req.IsDefault,
		Config:     req.Config,
	}

	if err := h.service.Create(ctx, view); err != nil {
		_ = c.Error(err)
		c.Abort()
		return
	}

	c.JSON(http.StatusCreated, dto.MapListViewResponse(view))
}

// Update handles PUT /me/list-views/:id
func (h *ListViewHandler) Update(c *gin.Context) {
	ctx := c.Request.Context()

	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		h.Error(c, apperror.NewValidation("invalid UUID"))
		return
	}

	var req dto.UpdateListViewRequest
	if !h.BindJSON(c, &req) {
		return
	}

	view := &listview.ListView{
		ID:         id,
		Name:       req.Name,
		Visibility: req.Visibility,
		IsDefault:  req.IsDefault,
		Config:     req.Config,
		Version:    req.Version,
	}

	if err := h.service.Update(ctx, view); err != nil {
		_ = c.Error(err)
		c.Abort()
		return
	}

	c.JSON(http.StatusOK, dto.MapListViewResponse(view))
}

// Delete handles DELETE /me/list-views/:id
func (h *ListViewHandler) Delete(c *gin.Context) {
	ctx := c.Request.Context()

	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		h.Error(c, apperror.NewValidation("invalid UUID"))
		return
	}

	if err := h.service.Delete(ctx, id); err != nil {
		_ = c.Error(err)
		c.Abort()
		return
	}

	c.Status(http.StatusNoContent)
}

// SetDefault handles PUT /me/list-views/:id/default
func (h *ListViewHandler) SetDefault(c *gin.Context) {
	ctx := c.Request.Context()

	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		h.Error(c, apperror.NewValidation("invalid UUID"))
		return
	}

	if err := h.service.SetDefault(ctx, id); err != nil {
		_ = c.Error(err)
		c.Abort()
		return
	}

	c.Status(http.StatusNoContent)
}

// RegisterListViewRoutes registers list view routes on the given router group.
func RegisterListViewRoutes(rg *gin.RouterGroup, handler *ListViewHandler) {
	views := rg.Group("/me/list-views")
	{
		views.GET("/:entityType", handler.GetList)
		views.POST("", handler.Create)
		views.PUT("/:id", handler.Update)
		views.DELETE("/:id", handler.Delete)
		views.PUT("/:id/default", handler.SetDefault)
	}
}
