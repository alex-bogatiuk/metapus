// Package handlers provides HTTP request handlers.
package handlers

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/contracts"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/jsoncodec"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
)

// CatalogHandler provides generic HTTP handlers for catalog entities.
// In Database-per-Tenant architecture, tenantID is not needed (isolation is physical).
type CatalogHandler[T entity.CatalogEntity, CreateDTO any, UpdateDTO any] struct {
	*BaseHandler
	service          *domain.CatalogService[T]
	entityName       string
	createOwnerField []int
	updateOwnerField []int

	// Mapper functions
	mapCreateDTO func(dto CreateDTO) T
	mapUpdateDTO func(dto UpdateDTO, existing T) T
	mapToDTO     func(entity T) any
	newCreateDTO func() CreateDTO
	newUpdateDTO func() UpdateDTO

	// ResolveRefs batch-resolves FK → display names. Returns an opaque refs bag.
	// If nil, no resolution is performed (same pattern as BaseDocumentHandler).
	resolveRefs      func(ctx context.Context, entities ...T) (any, error)
	mapToDTOWithRefs func(entity T, refs any) any

	// List projection callbacks populated by declarative registrations.
	// When nil, ?fields=... is rejected explicitly and List uses present().
	resolveListRefs func(ctx context.Context, included map[string]bool, entities ...T) (any, error)
	mapToListRow    func(entity T, refs any, included map[string]bool) any
}

// CatalogHandlerConfig configures the catalog handler.
type CatalogHandlerConfig[T entity.CatalogEntity, CreateDTO any, UpdateDTO any] struct {
	Service      *domain.CatalogService[T]
	EntityName   string
	MapCreateDTO func(dto CreateDTO) T
	MapUpdateDTO func(dto UpdateDTO, existing T) T
	MapToDTO     func(entity T) any

	// NewCreateDTO and NewUpdateDTO prepare the request body before it is
	// decoded, e.g. with the shape it decodes into; zero values otherwise.
	NewCreateDTO func() CreateDTO
	NewUpdateDTO func() UpdateDTO

	// ResolveRefs batch-resolves FK → display names. Returns an opaque refs bag.
	// If nil, no resolution is performed. Called after FLS projection, before DTO mapping.
	ResolveRefs func(ctx context.Context, entities ...T) (any, error)

	// MapToDTOWithRefs is an enhanced mapper that receives the resolved refs bag.
	// Used instead of MapToDTO when ResolveRefs is configured.
	MapToDTOWithRefs func(entity T, refs any) any

	// ResolveListRefs and MapToListRow enable <Name>ListRow responses and
	// ?fields=... server-side projection on GET /list.
	ResolveListRefs func(ctx context.Context, included map[string]bool, entities ...T) (any, error)
	MapToListRow    func(entity T, refs any, included map[string]bool) any
}

// NewCatalogHandler creates a new catalog handler.
func NewCatalogHandler[T entity.CatalogEntity, CreateDTO any, UpdateDTO any](
	base *BaseHandler,
	cfg CatalogHandlerConfig[T, CreateDTO, UpdateDTO],
) *CatalogHandler[T, CreateDTO, UpdateDTO] {
	return &CatalogHandler[T, CreateDTO, UpdateDTO]{
		BaseHandler:      base,
		service:          cfg.Service,
		entityName:       cfg.EntityName,
		mapCreateDTO:     cfg.MapCreateDTO,
		mapUpdateDTO:     cfg.MapUpdateDTO,
		mapToDTO:         cfg.MapToDTO,
		newCreateDTO:     cfg.NewCreateDTO,
		newUpdateDTO:     cfg.NewUpdateDTO,
		resolveRefs:      cfg.ResolveRefs,
		mapToDTOWithRefs: cfg.MapToDTOWithRefs,
		resolveListRefs:  cfg.ResolveListRefs,
		mapToListRow:     cfg.MapToListRow,
	}
}

// BindCatalogOwnership connects the configured service to the catalog graph
// during route assembly, including for handlers with explicit DTOs.
func (h *CatalogHandler[T, CreateDTO, UpdateDTO]) BindCatalogOwnership(port domain.OwnedCatalogs, hasChildren, requireOwnerDTO bool) {
	h.service.BindOwnership(port, hasChildren)
	if requireOwnerDTO {
		h.createOwnerField = h.ownerField(reflect.TypeFor[CreateDTO]())
		h.updateOwnerField = h.ownerField(reflect.TypeFor[UpdateDTO]())
	}
}

func (h *CatalogHandler[T, CreateDTO, UpdateDTO]) ownerField(t reflect.Type) []int {
	field, required, err := contracts.LookupJSONField(t, "ownerId", contracts.Input)
	if err != nil || !required || field.Type != reflect.TypeFor[id.ID]() {
		panic(fmt.Sprintf("catalog %q: handler DTO %v must require ownerId as id.ID", h.entityName, t))
	}
	return field.Index
}

func (h *CatalogHandler[T, CreateDTO, UpdateDTO]) bindCatalogJSON(c *gin.Context, request any, ownerField []int) bool {
	if len(ownerField) == 0 {
		return h.BindJSON(c, request)
	}
	if err := jsoncodec.DecodeRequest(c.Request.Body, request); err != nil {
		var semantic *json.SemanticError
		if errors.As(err, &semantic) && semantic.JSONPointer == "/ownerId" {
			h.Error(c, apperror.NewValidation("Укажите владельца").WithDetail("field", "ownerId").WithCause(err))
			return false
		}
		h.Error(c, bindError(err))
		return false
	}
	value := reflect.ValueOf(request)
	for value.Kind() == reflect.Pointer {
		value = value.Elem()
	}
	if !value.IsValid() || value.FieldByIndex(ownerField).IsZero() {
		h.Error(c, apperror.NewValidation("Укажите владельца").WithDetail("field", "ownerId"))
		return false
	}
	if err := binding.Validator.ValidateStruct(request); err != nil {
		h.Error(c, bindError(err))
		return false
	}
	return true
}

func (h *CatalogHandler[T, CreateDTO, UpdateDTO]) AuthorizeOwnerRead(ctx context.Context, uid id.ID, validateLink bool) error {
	return h.service.AuthorizeOwnerRead(ctx, uid, validateLink)
}

func (h *CatalogHandler[T, CreateDTO, UpdateDTO]) PreLockDeletionMark(ctx context.Context) error {
	return h.service.PreLockDeletionMark(ctx)
}

func (h *CatalogHandler[T, CreateDTO, UpdateDTO]) ApplyBranchDeletionMark(ctx context.Context, uid id.ID, marked, root bool) error {
	return h.service.ApplyBranchDeletionMark(ctx, uid, marked, root)
}

// ToDTO maps entity to DTO using the appropriate mapper.
// If refs is non-nil and mapToDTOWithRefs is configured, uses the enhanced mapper.
func (h *CatalogHandler[T, CreateDTO, UpdateDTO]) ToDTO(entity T, refs any) any {
	if h.mapToDTOWithRefs != nil && refs != nil {
		return h.mapToDTOWithRefs(entity, refs)
	}
	return h.mapToDTO(entity)
}

func (h *CatalogHandler[T, CreateDTO, UpdateDTO]) catalogFilter(c *gin.Context) (domain.ListFilter, error) {
	// Parse common filter params via shared helper
	filter, err := h.ParseListFilter(c, "name")
	if err != nil {
		return filter, err
	}

	// Catalog-specific: hierarchical filters
	if parentIDStr := c.Query("parentId"); parentIDStr != "" {
		parsed, err := id.Parse(parentIDStr)
		if err != nil {
			return filter, apperror.NewValidation("invalid parentId format")
		}
		filter.ParentID = &parsed
	}

	if isFolder := c.Query("isFolder"); isFolder != "" {
		val := isFolder == "true"
		filter.IsFolder = &val
	}

	return filter, nil
}

// List handles GET /{entity} - list with filtering and pagination.
func (h *CatalogHandler[T, CreateDTO, UpdateDTO]) List(c *gin.Context) {
	ctx := c.Request.Context()

	requestedFields, hasFields, err := parseListFields(c)
	if err != nil {
		h.Error(c, err)
		return
	}
	if hasFields && h.mapToListRow == nil {
		h.Error(c, apperror.NewValidation("fields projection is not supported for this entity"))
		return
	}

	filter, err := h.catalogFilter(c)
	if err != nil {
		h.Error(c, err)
		return
	}

	var responseFields map[string]bool
	if hasFields {
		reads, ok := readaccess.FromContext(ctx)
		if !ok {
			h.Error(c, apperror.NewForbidden("authorized reader is unavailable"))
			return
		}
		plan, err := reads.PlanList(ctx, h.entityName, requestedFields)
		if err != nil {
			h.Error(c, err)
			return
		}
		filter = domain.WithListProjection(filter, plan.Projection)
		responseFields = plan.ResponseFields
	}

	result, err := h.service.List(ctx, filter)
	if err != nil {
		h.Error(c, err)
		return
	}

	var items []any
	if h.mapToListRow != nil {
		items, err = h.presentListRows(ctx, responseFields, result.Items...)
	} else {
		items, _, err = h.present(ctx, result.Items...)
	}
	if err != nil {
		h.Error(c, err)
		return
	}

	jsoncodec.WriteList(c, dto.CursorListResponse{
		Items:       items,
		NextCursor:  result.NextCursor,
		PrevCursor:  result.PrevCursor,
		HasMore:     result.HasMore,
		HasPrev:     result.HasPrev,
		TargetIndex: result.TargetIndex,
		TotalCount:  result.TotalCount,
	})
}

// Get handles GET /{entity}/:id - get single entity.
func (h *CatalogHandler[T, CreateDTO, UpdateDTO]) Get(c *gin.Context) {
	ctx := c.Request.Context()

	entityID, err := id.Parse(c.Param("id"))
	if err != nil {
		h.Error(c, apperror.NewValidation("invalid id format"))
		return
	}

	entity, err := h.service.GetByID(ctx, entityID)
	if err != nil {
		h.Error(c, err)
		return
	}

	responses, _, err := h.present(ctx, entity)
	if err != nil {
		h.Error(c, err)
		return
	}
	c.JSON(http.StatusOK, responses[0])
}

// Create handles POST /{entity} - create new entity.
func (h *CatalogHandler[T, CreateDTO, UpdateDTO]) Create(c *gin.Context) {
	ctx := c.Request.Context()

	var req CreateDTO
	if h.newCreateDTO != nil {
		req = h.newCreateDTO()
	}
	if !h.bindCatalogJSON(c, &req, h.createOwnerField) {
		return
	}

	// Map DTO to domain entity
	// In Database-per-Tenant, no tenantID needed (isolation is physical)
	entity := h.mapCreateDTO(req)

	if err := h.service.Create(ctx, entity); err != nil {
		h.Error(c, err)
		return
	}

	responses, _, err := h.present(ctx, entity)
	if err != nil {
		h.Error(c, err)
		return
	}
	response := responses[0]
	h.CompleteIdempotency(c, http.StatusCreated, "application/json", response)
	c.JSON(http.StatusCreated, response)
}

// Update handles PUT /{entity}/:id - update existing entity.
func (h *CatalogHandler[T, CreateDTO, UpdateDTO]) Update(c *gin.Context) {
	ctx := c.Request.Context()

	entityID, err := id.Parse(c.Param("id"))
	if err != nil {
		h.Error(c, apperror.NewValidation("invalid id format"))
		return
	}

	var req UpdateDTO
	if h.newUpdateDTO != nil {
		req = h.newUpdateDTO()
	}
	if !h.bindCatalogJSON(c, &req, h.updateOwnerField) {
		return
	}

	// Get existing entity
	existing, err := h.service.GetByID(ctx, entityID)
	if err != nil {
		h.Error(c, err)
		return
	}

	// Map update DTO onto existing entity
	updated := h.mapUpdateDTO(req, existing)

	if err := h.service.Update(ctx, updated); err != nil {
		h.Error(c, err)
		return
	}

	responses, _, err := h.present(ctx, updated)
	if err != nil {
		h.Error(c, err)
		return
	}
	response := responses[0]
	h.CompleteIdempotency(c, http.StatusOK, "application/json", response)
	c.JSON(http.StatusOK, response)
}

// Delete handles DELETE /{entity}/:id - soft delete entity.
func (h *CatalogHandler[T, CreateDTO, UpdateDTO]) Delete(c *gin.Context) {
	ctx := c.Request.Context()

	entityID, err := id.Parse(c.Param("id"))
	if err != nil {
		h.Error(c, apperror.NewValidation("invalid id format"))
		return
	}

	if err := h.service.Delete(ctx, entityID); err != nil {
		h.Error(c, err)
		return
	}

	c.Status(http.StatusNoContent)
}

// SetDeletionMark handles POST /{entity}/:id/deletion-mark
func (h *CatalogHandler[T, CreateDTO, UpdateDTO]) SetDeletionMark(c *gin.Context) {
	ctx := c.Request.Context()

	idStr := c.Param("id")
	entityID, err := id.Parse(idStr)
	if err != nil {
		h.Error(c, apperror.NewValidation("invalid id format"))
		return
	}

	var req dto.SetDeletionMarkRequest
	if !h.BindJSON(c, &req) {
		return
	}

	// Call service method
	if err := h.service.SetDeletionMark(ctx, entityID, req.Marked); err != nil {
		h.Error(c, err)
		return
	}

	h.Success(c, "deletion mark updated")
}

// Hierarchical tells whether the catalog serves a tree (see RegisterCatalogRoutes).
func (h *CatalogHandler[T, CreateDTO, UpdateDTO]) Hierarchical() bool {
	return h.service.Hierarchical()
}

// GetTree handles GET /{entity}/tree - get hierarchical structure.
// Returns a nested tree with "children" arrays for frontend consumption.
// The route is mounted for hierarchical catalogs only; a direct call for a
// flat one gets 400 from CatalogService.
func (h *CatalogHandler[T, CreateDTO, UpdateDTO]) GetTree(c *gin.Context) {
	ctx := c.Request.Context()

	var rootID *id.ID
	if rootStr := c.Query("rootId"); rootStr != "" {
		parsed, err := id.Parse(rootStr)
		if err != nil {
			h.Error(c, apperror.NewValidation("invalid rootId format"))
			return
		}
		rootID = &parsed
	}

	items, err := h.service.GetTree(ctx, rootID)
	if err != nil {
		h.Error(c, err)
		return
	}

	responses, projected, err := h.present(ctx, items...)
	if err != nil {
		h.Error(c, err)
		return
	}

	// Build TreeNodes: map DTOs and extract hierarchy info from entities
	nodes := make([]*TreeNode, len(items))
	for i, item := range projected {
		node := &TreeNode{
			Data: responses[i],
		}
		// Extract hierarchy fields via ParentAccessor interface
		if accessor, ok := any(item).(interface {
			GetID() id.ID
			GetParentID() *id.ID
			GetIsFolder() bool
		}); ok {
			node.ID = accessor.GetID()
			node.ParentID = accessor.GetParentID()
			node.IsFolder = accessor.GetIsFolder()
		}
		nodes[i] = node
	}

	tree := BuildTreeFromNodes(nodes)
	c.JSON(http.StatusOK, gin.H{"items": tree})
}

// ExportList handles POST /{entity}/export-list — exports the current list view to XLSX.
// Reuses the same List pipeline (filters, sorting, RLS, FLS, FK resolution)
// but without pagination (capped at ExportMaxRows).
func (h *CatalogHandler[T, CreateDTO, UpdateDTO]) ExportList(c *gin.Context) {
	ctx := c.Request.Context()

	req, filter, err := ParseExportRequest(c)
	if err != nil {
		h.Error(c, err)
		return
	}

	result, err := h.service.List(ctx, filter)
	if err != nil {
		h.Error(c, err)
		return
	}

	dtoItems, _, err := h.present(ctx, result.Items...)
	if err != nil {
		h.Error(c, err)
		return
	}

	WriteExportXLSX(c, h.entityName, req, dtoItems)
}
