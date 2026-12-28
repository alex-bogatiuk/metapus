package handlers

import (
	"context"
	"net/http"
	"slices"

	"github.com/gin-gonic/gin"

	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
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
			RegisterKind:   e.RegisterKind,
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
			Scan:           e.Scan,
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
// GET /api/v1/meta/:name/filters, the fields behind a nested reference:
// GET /api/v1/meta/:name/filters?path=contractId.counterpartyId
func (h *MetadataHandler) GetEntityFilters(c *gin.Context) {
	readable := h.readable(c)
	def, ok := readable.Get(c.Param("name"))
	if !ok {
		c.Status(http.StatusNotFound)
		return
	}
	if path := c.Query("path"); path != "" {
		c.JSON(http.StatusOK, def.ReferenceFilterMeta(readable, path))
		return
	}
	c.JSON(http.StatusOK, def.ToFilterMeta(readable))
}

// readable is the registry without the fields a list refuses to filter by:
// those the reader's profile hides and, behind a reference, those of an object
// the reader has no right to read.
func (h *MetadataHandler) readable(c *gin.Context) *metadata.Registry {
	return readableFields(c.Request.Context(), h.registry, c.Param("name"))
}

func readableFields(ctx context.Context, registry *metadata.Registry, name string) *metadata.Registry {
	disabled := options.HiddenFields(ctx)
	listed, _ := registry.Get(name)
	user := appctx.GetUser(ctx)
	return registry.VisibleFields(func(key, part, name string) bool {
		if disabled != nil && disabled(key, part, name) {
			return true
		}
		def, ok := registry.ByKey(key)
		if !ok {
			return false
		}
		if key != listed.Key && def.ReadPermission != "" && (user == nil || !user.IsAdmin && !slices.Contains(user.Permissions, def.ReadPermission)) {
			return true
		}
		policy := security.GetFieldPolicy(ctx, key, "read")
		return policy != nil && !fieldAllowed(policy, def, part, name)
	})
}

func fieldAllowed(policy *security.FieldPolicy, def metadata.EntityDef, part, name string) bool {
	named := func(f metadata.FieldDef) bool { return f.Name == name }
	if part == "" {
		i := slices.IndexFunc(def.Fields, named)
		return i < 0 || policy.IsFieldAllowed(def.Fields[i].PolicyKey)
	}
	for _, tp := range def.TableParts {
		if tp.Name == part {
			i := slices.IndexFunc(tp.Columns, named)
			return i < 0 || policy.IsTablePartFieldAllowed(part, tp.Columns[i].PolicyKey)
		}
	}
	return true
}
