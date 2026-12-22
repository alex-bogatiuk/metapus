package domain

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain/cursor"
)

type batchSelectionRepo struct {
	DocumentRepository[*rlsTestDocument]
	pages     []CursorListResult[*rlsTestDocument]
	filters   []ListFilter
	directIDs []id.ID
}

func (r *batchSelectionRepo) List(_ context.Context, f ListFilter) (CursorListResult[*rlsTestDocument], error) {
	page := r.pages[len(r.filters)]
	r.filters = append(r.filters, f)
	return page, nil
}

func (r *batchSelectionRepo) ListIDs(context.Context, ListFilter, int) ([]id.ID, error) {
	return r.directIDs, nil
}

func TestDocumentListIDsReadPolicy(t *testing.T) {
	engine, err := security.NewPolicyEngine()
	require.NoError(t, err)
	defer engine.Stop()

	hidden := &rlsTestDocument{Document: entity.NewDocument(), OrgID: "hidden"}
	visible := &rlsTestDocument{Document: entity.NewDocument(), OrgID: "visible"}
	other := &rlsTestDocument{Document: entity.NewDocument(), OrgID: "other"}
	scope := &security.DataScope{ReadOnly: true}
	ctx := security.WithDataScope(t.Context(), scope)
	readCtx := security.WithPolicyRules(ctx, []security.PolicyRule{
		testPolicyRule{id: "hide", expr: `doc.organizationId == "hidden"`, effect: "deny", actions: map[string]bool{"read": true}},
	})
	backend := &batchSelectionRepo{directIDs: []id.ID{hidden.ID, visible.ID, other.ID}}
	repo := &rlsTestDocRepo{DocumentRepository: backend}
	for _, target := range buildRLSDocServices(t, repo, engine) {
		t.Run(target.name, func(t *testing.T) {
			backend.filters = nil
			postCtx := security.WithPolicyRules(ctx, []security.PolicyRule{
				testPolicyRule{id: "post", expr: "true", effect: "deny", actions: map[string]bool{"post": true}},
			})
			ids, err := target.svc.ListIDs(postCtx, ListFilter{}, 3)
			require.NoError(t, err)
			require.Equal(t, backend.directIDs, ids)
			require.Empty(t, backend.filters)

			rawTotal := int64(3)
			candidates := []*rlsTestDocument{hidden, visible, other}
			backend.pages = []CursorListResult[*rlsTestDocument]{{Items: candidates, TotalCount: &rawTotal}, {Items: candidates}}
			page, err := target.svc.List(readCtx, ListFilter{})
			require.NoError(t, err)
			require.Nil(t, page.TotalCount)
			require.True(t, backend.filters[0].SkipCount)
			count, err := target.svc.List(readCtx, ListFilter{CountOnly: true})
			require.NoError(t, err)
			require.Empty(t, count.Items)
			require.NotNil(t, count.TotalCount)
			require.Equal(t, int64(2), *count.TotalCount)
			require.ElementsMatch(t, []string{"id", "organization_id"}, CountColumns(backend.filters[1]))
			backend.filters = nil

			backend.pages = []CursorListResult[*rlsTestDocument]{
				{Items: []*rlsTestDocument{hidden}, HasMore: true, NextCursor: "next"},
				{Items: []*rlsTestDocument{visible, other}},
			}
			filter := ListFilter{Search: "D", Limit: 1, CursorReq: &cursor.Request{Direction: cursor.DirBefore, Token: "ignored"}}
			ids, err = target.svc.ListIDs(readCtx, filter, 2)
			require.NoError(t, err)
			require.Equal(t, []id.ID{visible.ID, other.ID}, ids)
			require.Equal(t, ids, []id.ID{page.Items[0].ID, page.Items[1].ID})
			require.Len(t, backend.filters, 2)
			require.Nil(t, backend.filters[0].CursorReq)
			require.Equal(t, &cursor.Request{Direction: cursor.DirAfter, Token: "next"}, backend.filters[1].CursorReq)
			for _, f := range backend.filters {
				require.Same(t, scope, f.DataScope)
				require.True(t, f.SkipCount)
				require.Equal(t, filter.Search, f.Search)
			}

			backend.filters = nil
			ids, err = target.svc.ListIDs(readCtx, filter, 1)
			require.Nil(t, ids)
			var appErr *apperror.AppError
			require.ErrorAs(t, err, &appErr)
			require.Equal(t, "TOO_MANY_RESULTS", appErr.Code)
			require.Equal(t, "1", appErr.Details["limit"])

			backend.filters = nil
			backend.pages = []CursorListResult[*rlsTestDocument]{{Items: []*rlsTestDocument{hidden}}}
			ids, err = target.svc.ListIDs(readCtx, filter, 1)
			require.NoError(t, err)
			require.Empty(t, ids)
		})
	}
}
