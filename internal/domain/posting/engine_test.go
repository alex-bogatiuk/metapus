package posting

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
)

func TestNewEngineHasNoBuiltInRegisters(t *testing.T) {
	tests := []struct {
		name         string
		giveRegister bool
	}{
		{name: "without registers"},
		{name: "with an installed register", giveRegister: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := tenant.WithTxManager(t.Context(), postingTestTxManager{})
			doc := &postingTestDocument{entity.NewDocument()}
			engine := NewEngine(nil)
			require.Empty(t, engine.visitors)
			require.Empty(t, engine.recorders)

			register := &postingTestRegister{}
			if tt.giveRegister {
				engine.AddVisitor(register)
				engine.AddRecorder(register)
			}
			var collectedVersions []int
			engine.PrepareMovementsInTransaction(func(_ context.Context, doc Postable, set *MovementSet) error {
				nextVersion := doc.GetPostedVersion() + 1
				if tt.giveRegister {
					require.False(t, set.IsEmpty())
					require.Equal(t, map[string]any{register.Name(): []int{nextVersion}}, set.Extensions)
				} else {
					require.True(t, set.IsEmpty())
				}
				collectedVersions = append(collectedVersions, nextVersion)
				return nil
			})

			persist := func(context.Context) error { return nil }
			require.NoError(t, engine.Post(ctx, doc, persist))
			require.True(t, doc.IsPosted())
			require.Equal(t, 1, doc.GetPostedVersion())
			require.NoError(t, engine.Post(ctx, doc, persist))
			require.True(t, doc.IsPosted())
			require.Equal(t, 2, doc.GetPostedVersion())
			require.NoError(t, engine.Unpost(ctx, doc, persist))
			require.False(t, doc.IsPosted())
			require.Equal(t, 2, doc.GetPostedVersion())
			require.Equal(t, []int{1, 2}, collectedVersions)

			if tt.giveRegister {
				require.Equal(t, []registerCall{
					{operation: "record", movements: []int{1}},
					{operation: "reverse", documentID: doc.GetID(), version: 2},
					{operation: "record", movements: []int{2}},
					{operation: "reverse", documentID: doc.GetID(), version: 3},
				}, register.calls)
			} else {
				require.Empty(t, register.calls)
			}
		})
	}
}

type postingTestTxManager struct{}

func (postingTestTxManager) RunInTransaction(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

type postingTestDocument struct{ entity.Document }

func (*postingTestDocument) GetDocumentType() string { return "PostingTestDocument" }

type registerCall struct {
	operation  string
	movements  any
	documentID id.ID
	version    int
}

type postingTestRegister struct {
	calls []registerCall
}

func (*postingTestRegister) Name() string { return "test_register" }

func (r *postingTestRegister) CollectMovements(_ context.Context, doc Postable, set *MovementSet) error {
	set.SetExtension(r.Name(), []int{doc.GetPostedVersion() + 1})
	return nil
}

func (r *postingTestRegister) RecordFromSet(_ context.Context, set *MovementSet) error {
	movements, _ := set.GetExtension(r.Name())
	r.calls = append(r.calls, registerCall{operation: "record", movements: movements})
	return nil
}

func (r *postingTestRegister) ReverseMovements(_ context.Context, recorderID id.ID, beforeVersion int) error {
	r.calls = append(r.calls, registerCall{operation: "reverse", documentID: recorderID, version: beforeVersion})
	return nil
}
