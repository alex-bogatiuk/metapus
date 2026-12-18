// Package audit provides utilities for audit field enrichment in domain entities.
package audit

import (
	"context"

	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

// getUserIDFromCtx extracts user ID from context and parses it as id.ID.
// Returns id.Nil() if user is not authenticated or ID is invalid.
func getUserIDFromCtx(ctx context.Context) id.ID {
	raw := appctx.GetUserID(ctx)
	if raw == "" {
		return id.Nil()
	}
	parsed, err := id.Parse(raw)
	if err != nil {
		return id.Nil()
	}
	return parsed
}

// EnrichCreatedByDirect is a type-safe helper that sets fields directly.
// Use when entity has public CreatedBy/UpdatedBy id.ID fields.
func EnrichCreatedByDirect(ctx context.Context, createdBy, updatedBy *id.ID) {
	userID := getUserIDFromCtx(ctx)
	if !id.IsNil(userID) && createdBy != nil && updatedBy != nil {
		*createdBy = userID
		*updatedBy = userID
	}
}

// EnrichUpdatedByDirect is a type-safe helper that sets UpdatedBy field directly.
func EnrichUpdatedByDirect(ctx context.Context, updatedBy *id.ID) {
	userID := getUserIDFromCtx(ctx)
	if !id.IsNil(userID) && updatedBy != nil {
		*updatedBy = userID
	}
}
