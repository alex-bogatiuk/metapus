package domain

import (
	"context"
	"fmt"
	"strconv"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain/cursor"
)

type documentListRepository[T any] interface {
	List(context.Context, ListFilter) (CursorListResult[T], error)
	ListIDs(context.Context, ListFilter, int) ([]id.ID, error)
}

// listReadableDocumentIDs resolves the entire selection after FLS validation and RLS scoping.
func listReadableDocumentIDs[T DocumentEntity](ctx context.Context, repo documentListRepository[T], engine *security.PolicyEngine, name string, filter ListFilter, maxIDs int) ([]id.ID, error) {
	if len(security.GetApplicableRules(ctx, name, "read")) == 0 {
		return repo.ListIDs(ctx, filter, maxIDs)
	}

	if engine == nil {
		return nil, apperror.NewForbidden("policy evaluator is unavailable")
	}
	filter.CountOnly = false
	filter.CursorReq = nil
	filter.SkipCount = true
	filter.Limit = 500
	ids := make([]id.ID, 0)
	for {
		page, err := repo.List(ctx, filter)
		if err != nil {
			return nil, err
		}
		visible, _ := security.FilterByReadPolicy(ctx, engine, name, page.Items)
		for _, doc := range visible {
			if len(ids) >= maxIDs {
				return nil, TooManyDocuments(maxIDs)
			}
			ids = append(ids, doc.GetID())
		}
		// An entire page may be denied. Advance using the unfiltered page.
		if !page.HasMore {
			return ids, nil
		}
		if page.NextCursor == "" || (filter.CursorReq != nil && page.NextCursor == filter.CursorReq.Token) {
			return nil, fmt.Errorf("list document IDs: cursor did not advance")
		}
		filter.CursorReq = &cursor.Request{Direction: cursor.DirAfter, Token: page.NextCursor}
	}
}

// TooManyDocuments reports a batch selection exceeding the safety limit.
func TooManyDocuments(limit int) *apperror.AppError {
	return apperror.NewBusinessRule("TOO_MANY_RESULTS",
		fmt.Sprintf("Filter matches more than %d documents. Narrow your selection.", limit),
	).WithDetail("limit", strconv.Itoa(limit))
}
