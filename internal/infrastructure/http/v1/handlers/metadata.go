package handlers

import (
	"context"
	"net/http"
	"slices"

	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type MetadataHandler struct {
	registry *metadata.Registry
}

func NewMetadataHandler(registry *metadata.Registry) *MetadataHandler {
	return &MetadataHandler{registry: registry}
}

func (h *MetadataHandler) visible(c *gin.Context) *metadata.Registry {
	return h.registry.VisibleFields(options.HiddenFields(c.Request.Context()))
}

// readableFields is the registry without the header fields of the entity name
// that an option or the reader's profile hides.
func readableFields(ctx context.Context, registry *metadata.Registry, name string) *metadata.Registry {
	disabled := options.HiddenFields(ctx)
	listed, _ := registry.Get(name)
	policy := security.GetFieldPolicy(ctx, listed.Key, "read")
	return registry.VisibleFields(func(key, part, name string) bool {
		if disabled != nil && disabled(key, part, name) {
			return true
		}
		if policy == nil || key != listed.Key || part != "" {
			return false
		}
		i := slices.IndexFunc(listed.Fields, func(f metadata.FieldDef) bool { return f.Name == name })
		return i >= 0 && !policy.IsFieldAllowed(listed.Fields[i].PolicyKey)
	})
}

// ListEntities returns a list of all registered entities (summarized).
// GET /api/v1/meta
func (h *MetadataHandler) ListEntities(c *gin.Context) {
	// We might want to return a simplified list (names/types/labels) only,
	// but for now returning full definitions is fine for MVP.
	entities := h.visible(c).List()
	c.JSON(http.StatusOK, entities)
}

// ListEntitiesSummary returns a lightweight list of all registered entities.
// Includes summary-safe contract data — no field definitions.
// GET /api/v1/meta/entities
func (h *MetadataHandler) ListEntitiesSummary(c *gin.Context) {
	entities := h.registry.List()
	result := make([]dto.EntitySummaryResponse, 0, len(entities))
	for _, e := range entities {
		result = append(result, dto.EntitySummaryResponse{
			Key:            e.Key,
			Name:           e.Name,
			Type:           e.Type,
			Presentation:   e.Presentation,
			RoutePrefix:    e.RoutePrefix,
			Capabilities:   e.Capabilities,
			Option:         e.Option,
			Owner:          e.Owner,
			Actions:        e.Actions,
			Code:           e.Code,
			Hierarchy:      e.Hierarchy,
			ReadPermission: e.ReadPermission,
			ListProjection: e.ListProjection,
		})
	}
	c.JSON(http.StatusOK, result)
}

// GetEntity returns the full metadata for a specific entity.
// GET /api/v1/meta/:name
func (h *MetadataHandler) GetEntity(c *gin.Context) {
	name := c.Param("name")
	if def, ok := h.visible(c).Get(name); ok {
		c.JSON(http.StatusOK, def)
	} else {
		c.Status(http.StatusNotFound)
	}
}

// GetEntityFilters returns a flat list of FilterFieldMeta for a specific entity.
// This is the contract between backend and frontend for the filter configuration dialog.
// GET /api/v1/meta/:name/filters
func (h *MetadataHandler) GetEntityFilters(c *gin.Context) {
	name := c.Param("name")
	visible := h.visible(c)
	def, ok := visible.Get(name)
	if !ok {
		c.Status(http.StatusNotFound)
		return
	}
	fields := def.ToFilterMeta(visible)
	if def.Owner != "" {
		policy := security.GetFieldPolicy(c.Request.Context(), def.Key, "read")
		if policy != nil && !policy.IsFieldAllowed("owner_id") {
			fields = slices.DeleteFunc(fields, func(field metadata.FilterFieldMeta) bool { return field.Key == "ownerId" })
		}
	}
	c.JSON(http.StatusOK, fields)
}
