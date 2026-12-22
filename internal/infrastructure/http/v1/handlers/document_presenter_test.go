package handlers

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
)

type documentReadFixture struct{}

func (documentReadFixture) Definition(key string) (readaccess.Definition, bool) {
	return readaccess.Definition{Key: "fixture", Permission: "document:fixture:read"}, key == "fixture"
}

func withDocumentReader(ctx context.Context) context.Context {
	return readaccess.WithService(ctx, readaccess.New(documentReadFixture{}, nil, nil))
}

func TestDocumentListProjectsBeforeResolving(t *testing.T) {
	type model struct {
		Hidden id.ID   `db:"hidden_id" json:"hiddenId"`
		Label  *string `db:"label" json:"label"`
	}
	ctx := withDocumentReader(t.Context())
	ctx = security.WithFieldPolicies(ctx, map[string]*security.FieldPolicy{"fixture:read": {AllowedFields: []string{"*", "-hidden_id"}}})
	label := "original"
	key := id.New()
	source := &model{Hidden: key, Label: &label}
	calls := 0
	h := BaseDocumentHandler[*model, struct{}, struct{}]{
		entityName: "fixture",
		resolveRefs: func(_ context.Context, docs ...*model) (any, error) {
			calls++
			require.Len(t, docs, 2)
			require.True(t, id.IsNil(docs[0].Hidden))
			require.True(t, id.IsNil(docs[1].Hidden))
			*docs[0].Label = "projected"
			return nil, nil
		},
		mapToDTO: func(doc *model) any { return *doc.Label },
	}
	_, err := h.presentList(ctx, []*model{source})
	require.Error(t, err)
	require.Zero(t, calls)
	ctx = appctx.WithUser(ctx, &appctx.UserContext{Permissions: []string{"document:fixture:read"}})
	got, err := h.presentList(ctx, []*model{source, source})
	require.NoError(t, err)
	require.Equal(t, 1, calls)
	require.Equal(t, []any{"projected", "original"}, got)
	require.Equal(t, key, source.Hidden)
	require.Equal(t, "original", *source.Label)
}
