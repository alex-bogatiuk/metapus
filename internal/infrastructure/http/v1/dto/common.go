// Package dto provides Data Transfer Objects for API requests/responses.
package dto

import (
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

// StatusResponse acknowledges a command whose only result is its status.
type StatusResponse struct {
	Status string `json:"status"`
}

// --- List Response ---

// CursorListResponse wraps cursor-paginated list results.
type CursorListResponse struct {
	Items       any    `json:"items"`
	NextCursor  string `json:"nextCursor,omitempty"`
	PrevCursor  string `json:"prevCursor,omitempty"`
	HasMore     bool   `json:"hasMore"`
	HasPrev     bool   `json:"hasPrev"`
	TargetIndex *int   `json:"targetIndex,omitempty"`
	TotalCount  *int64 `json:"totalCount"`
}

// --- Base DTOs ---

// BaseResponse contains common response fields.
type BaseResponse struct {
	ID           string            `json:"id"`
	DeletionMark bool              `json:"deletionMark"`
	Version      int               `json:"version"`
	Attributes   entity.Attributes `json:"attributes,omitempty"`
	CreatedAt    time.Time         `json:"createdAt"`
	UpdatedAt    time.Time         `json:"updatedAt"`
}

// --- Document DTOs ---

// DocumentResponse contains document fields.
type DocumentResponse struct {
	BaseResponse
	Number        string    `json:"number"`
	Date          time.Time `json:"date"`
	Posted        bool      `json:"posted"`
	PostedVersion int       `json:"postedVersion"`
	Description   string    `json:"description,omitempty"`
}

// --- ID Response ---

// IDResponse for create operations.
type IDResponse struct {
	ID string `json:"id"`
}

// --- Success Response ---

// SuccessResponse for operations without data.
type SuccessResponse struct {
	Success bool   `json:"success"`
	Message string `json:"message,omitempty"`
}

// --- Error Response ---

// ErrorResponse for error details.
type ErrorResponse struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
}

// --- Deletion ---
type SetDeletionMarkRequest struct {
	Marked bool `json:"marked"`
}

// --- Reference Resolution Table Constants ---
// Centralized table names for postgres.ReferenceResolver / ResolvedRefs.
// Used by CollectXxxRefs and FromXxx functions across all entity DTOs.

const (
	TableOrganizations = "cat_organizations"
	TableCurrencies    = "cat_currencies"
)

// --- ID Conversion Helpers ---

// IDToStringPtr converts *id.ID to *string for JSON response.
func IDToStringPtr(v *id.ID) *string {
	if v == nil {
		return nil
	}
	s := v.String()
	return &s
}

// StringPtrToIDPtr converts *string to *id.ID for entity mapping.
func StringPtrToIDPtr(s *string) *id.ID {
	if s == nil || *s == "" {
		return nil
	}
	parsed, err := id.Parse(*s)
	if err != nil {
		return nil
	}
	return &parsed
}
