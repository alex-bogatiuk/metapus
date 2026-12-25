// Package dto provides Data Transfer Objects for API requests/responses.
package dto

import (
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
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

// RegisterRecordsResponse is a page of the stored records of a register by the
// names of its metadata fields; references come with their displays.
type RegisterRecordsResponse = TypedCursorListResponse[map[string]any]

// ChangeRegisterRecordRequest changes one record of an information register
// open to editing by hand. Original is the record as the person saw it; without
// it Record is new. Without Record the original is deleted.
type ChangeRegisterRecordRequest struct {
	Original json.RawMessage `json:"original,omitempty"`
	Record   json.RawMessage `json:"record,omitempty"`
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

// --- Deletion ---
type SetDeletionMarkRequest struct {
	Marked bool `json:"marked"`
}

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

// ListCountResponse uses null when the read policy cannot be counted within the budget.
type ListCountResponse struct {
	TotalCount *int64 `json:"totalCount"`
}

// LookupItem is the complete public vocabulary of a suggestion. The absence
// of an optional field does not imply its zero value.
type LookupItem struct {
	ID       id.ID   `json:"id"`
	Name     *string `json:"name,omitempty"`
	Code     *string `json:"code,omitempty"`
	Number   *string `json:"number,omitempty"`
	IsFolder *bool   `json:"isFolder,omitempty"`
	ParentID *id.ID  `json:"parentId,omitempty"`
}

type LookupResponse struct {
	Items      []LookupItem `json:"items"`
	HasMore    bool         `json:"hasMore"`
	NextCursor string       `json:"nextCursor,omitempty"`
}
