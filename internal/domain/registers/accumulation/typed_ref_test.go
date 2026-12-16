package accumulation

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
)

func TestTypedRefDimension(t *testing.T) {
	key := id.New()
	lock := func(name string) int64 { return lockKey("pairs", combinationKey([]any{entity.NewTypedRef(name, key)})) }
	require.NotEqual(t, lock("A"), lock("B"))
}

type typedRecorder struct{ entity.Document }

func (*typedRecorder) GetDocumentType() string { return "owner" }

type typedEntry struct {
	entity.MovementBase
	Target entity.TypedRef `db:"target" json:"target" register:"dimension" meta:"refs:owner|other"`
	Units  types.Quantity  `db:"units" json:"units" register:"resource"`
}
type typedStore struct {
	Store
	target entity.TypedRef
}

func (s *typedStore) SelectMovements(_ context.Context, _ *Schema, _ id.ID, dst any) error {
	*dst.(*[]typedEntry) = []typedEntry{{Target: s.target}}
	return nil
}
func TestTypedRefRecorderRule(t *testing.T) {
	for _, kind := range []Kind{Balances, Turnovers} {
		t.Run(string(kind), func(t *testing.T) {
			doc := &typedRecorder{entity.NewDocument()}
			reg := New[typedEntry](Definition{Key: "pairs", Table: "reg_pairs", Label: "Pairs", Kind: kind})
			store := &typedStore{target: entity.NewTypedRef("owner", doc.ID)}
			reg.Bind(store)
			require.NoError(t, reg.CheckRecorder(t.Context(), doc))
			store.target.Type = "other"
			require.ErrorContains(t, reg.CheckRecorder(t.Context(), doc), "pairs.target")
			store.target = entity.NewTypedRef("owner", id.New())
			require.ErrorContains(t, reg.CheckRecorder(t.Context(), doc), "pairs.target")
		})
	}
}
