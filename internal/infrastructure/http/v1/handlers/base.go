package handlers

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/cursor"
	domainFilter "github.com/alex-bogatiuk/metapus/internal/domain/filter"
	_ "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/jsoncodec"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/dto"
)

// BaseHandler provides common handler utilities.
type BaseHandler struct{}

// NewBaseHandler creates a new base handler.
func NewBaseHandler() *BaseHandler {
	return &BaseHandler{}
}

// BindJSON binds and validates JSON request body.
func (h *BaseHandler) BindJSON(c *gin.Context, obj any) bool {
	if err := c.ShouldBindJSON(obj); err != nil {
		h.Error(c, bindError(err))
		return false
	}
	return true
}

// bindError keeps validation errors of the binding and reports the rest as
// an invalid request body.
func bindError(err error) *apperror.AppError {
	appErr, ok := apperror.AsAppError(err)
	if !ok || appErr.Code != apperror.CodeValidation {
		appErr = apperror.NewInvalidRequest(err)
	}
	return appErr
}

// BindQuery binds and validates query parameters.
func (h *BaseHandler) BindQuery(c *gin.Context, obj any) bool {
	if err := c.ShouldBindQuery(obj); err != nil {
		h.Error(c, apperror.NewInvalidQuery(err))
		return false
	}
	return true
}

// Error processes error and sends appropriate response.
func (h *BaseHandler) Error(c *gin.Context, err error) {
	h.HandleError(c, err)
}

// HandleError registers error on Gin context and aborts request.
// Actual JSON response is produced by middleware.ErrorHandler (single source of truth).
func (h *BaseHandler) HandleError(c *gin.Context, err error) {
	_ = c.Error(err)
	c.Abort()
}

// ParseIntQuery parses integer query parameter with default value.
func (h *BaseHandler) ParseIntQuery(c *gin.Context, key string, defaultVal int) int {
	val := c.Query(key)
	if val == "" {
		return defaultVal
	}
	parsed, err := strconv.Atoi(val)
	if err != nil {
		return defaultVal
	}
	return parsed
}

// GetTenantID extracts tenant ID from request context.
func (h *BaseHandler) GetTenantID(c *gin.Context) string {
	return appctx.GetTenantID(c.Request.Context())
}

// GetUserID extracts user ID from request context.
func (h *BaseHandler) GetUserID(c *gin.Context) string {
	userCtx := appctx.GetUser(c.Request.Context())
	if userCtx == nil {
		return ""
	}
	return userCtx.UserID
}

// CompleteIdempotency marks idempotency key as completed with the same HTTP semantics
// (status code + content type + body) for correct replay.
func (h *BaseHandler) CompleteIdempotency(c *gin.Context, statusCode int, contentType string, response any) {
	// Completion belongs to application/command.Executor after all nested
	// financial work has succeeded in the same transaction.
}

// Created sends 201 response with ID.
func (h *BaseHandler) Created(c *gin.Context, id string) {
	response := dto.IDResponse{ID: id}
	h.CompleteIdempotency(c, http.StatusCreated, "application/json", response)
	c.JSON(http.StatusCreated, response)
}

// OK sends 200 response with data.
func (h *BaseHandler) OK(c *gin.Context, data any) {
	h.CompleteIdempotency(c, http.StatusOK, "application/json", data)
	c.JSON(http.StatusOK, data)
}

// NoContent sends 204 response.
func (h *BaseHandler) NoContent(c *gin.Context) {
	// 204 must replay as 204 with empty body.
	h.CompleteIdempotency(c, http.StatusNoContent, "", nil)
	c.Status(http.StatusNoContent)
}

// Success sends success response.
func (h *BaseHandler) Success(c *gin.Context, message string) {
	response := dto.SuccessResponse{Success: true, Message: message}
	h.CompleteIdempotency(c, http.StatusOK, "application/json", response)
	c.JSON(http.StatusOK, response)
}

// ParseListFilter parses standard query params for List requests.
// This is the single entry point for parsing filters across all catalogs and documents.
// defaultOrderBy is the default ORDER BY field (e.g., "name" for catalogs, "-date" for documents).
//
// Cursor params (mutually exclusive): after, before, around.
func (h *BaseHandler) ParseListFilter(c *gin.Context, defaultOrderBy string) (domain.ListFilter, error) {
	filter := domain.DefaultListFilter()
	filter.Search = c.Query("search")
	filter.Limit = min(max(h.ParseIntQuery(c, "limit", 50), 1), 500)
	filter.OrderBy = c.DefaultQuery("orderBy", defaultOrderBy)
	filter.IncludeDeleted = c.Query("includeDeleted") == "true"
	filter.SkipCount = c.Query("skipCount") == "true"

	// Parse cursor-based pagination params
	afterToken := c.Query("after")
	beforeToken := c.Query("before")
	aroundID := c.Query("around")

	switch {
	case afterToken != "":
		filter.CursorReq = &cursor.Request{Direction: cursor.DirAfter, Token: afterToken}
	case beforeToken != "":
		filter.CursorReq = &cursor.Request{Direction: cursor.DirBefore, Token: beforeToken}
	case aroundID != "":
		filter.CursorReq = &cursor.Request{Direction: cursor.DirAround, TargetID: aroundID}
	}

	// Parse advanced filters from JSON
	filterJSON := c.Query("filter")
	if filterJSON != "" {
		var advFilters []domainFilter.Item
		if err := json.UnmarshalPreserveNumbers([]byte(filterJSON), &advFilters); err != nil {
			return filter, apperror.NewValidation("invalid filter format (json expected)").WithCause(err)
		}
		if err := domainFilter.ValidateItems(advFilters); err != nil {
			return filter, apperror.NewValidation("invalid filter").WithCause(err)
		}
		filter.AdvancedFilters = advFilters
	}

	// Inject RLS DataScope from context (populated by SecurityContext middleware)
	filter.DataScope = security.GetDataScope(c.Request.Context())

	return filter, nil
}
