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
		giveEmpty    bool
	}{
		{name: "without registers"},
		{name: "with an installed register", giveRegister: true},
		{name: "with a register that has no movements", giveRegister: true, giveEmpty: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := tenant.WithTxManager(t.Context(), postingTestTxManager{})
			doc := &postingTestDocument{entity.NewDocument()}
			engine := NewEngine(nil)
			require.Empty(t, engine.visitors)
			require.Empty(t, engine.recorders)

			register := &postingTestRegister{name: "test_register", empty: tt.giveEmpty}
			if tt.giveRegister {
				engine.AddVisitor(register)
				engine.AddRecorder(register)
			}
			saved := *doc
			load := func(context.Context) (Postable, error) { return &saved, nil }
			persist := func(context.Context) error { saved = *doc; return nil }
			require.NoError(t, engine.Post(ctx, doc, load, persist))
			require.True(t, doc.IsPosted())
			require.Equal(t, 1, doc.GetPostedVersion())
			require.NoError(t, engine.Post(ctx, doc, load, persist))
			require.True(t, doc.IsPosted())
			require.Equal(t, 2, doc.GetPostedVersion())
			require.NoError(t, engine.Unpost(ctx, doc, persist))
			require.False(t, doc.IsPosted())
			require.Equal(t, 2, doc.GetPostedVersion())

			if tt.giveRegister {
				want := []registerCall{
					{operation: "record", movements: []int{1}},
					{operation: "reverse", documentID: doc.GetID(), version: 2},
					{operation: "record", movements: []int{2}},
					{operation: "reverse", documentID: doc.GetID(), version: 3},
				}
				if tt.giveEmpty {
					want[0].movements = nil
					want[2].movements = nil
				}
				require.Equal(t, want, register.calls)
			} else {
				require.Empty(t, register.calls)
			}
		})
	}
}

func TestMovementSetKeepsMovementsByRegister(t *testing.T) {
	tests := []struct {
		name string
		give *MovementSet
	}{
		{name: "zero value", give: &MovementSet{}},
		{name: "constructor", give: NewMovementSet()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			set := tt.give
			movements, ok := set.Movements("a")
			require.False(t, ok)
			require.Nil(t, movements)
			require.True(t, set.IsEmpty())
			require.Nil(t, set.Registers())

			set.SetMovements("b", []int{1})
			set.SetMovements("a", []string{"first"})
			movements, ok = set.Movements("b")
			require.True(t, ok)
			require.Equal(t, []int{1}, movements)
			movements, ok = set.Movements("a")
			require.True(t, ok)
			require.Equal(t, []string{"first"}, movements)
			require.False(t, set.IsEmpty())
			registers := set.Registers()
			require.Equal(t, []string{"a", "b"}, registers)
			registers[0] = "changed"
			require.Equal(t, []string{"a", "b"}, set.Registers())

			set.SetMovements("a", []string{"replacement"})
			movements, ok = set.Movements("a")
			require.True(t, ok)
			require.Equal(t, []string{"replacement"}, movements)
			for _, empty := range []any{nil, []int{}, []int(nil), [0]int{}, map[string]int{}, map[string]int(nil)} {
				set.SetMovements("a", empty)
				movements, ok = set.Movements("a")
				require.False(t, ok, "clearing with %T", empty)
				require.Nil(t, movements)
				require.Equal(t, []string{"b"}, set.Registers())
				set.SetMovements("a", []string{"replacement"})
			}

			set.SetMovements("a", nil)
			set.SetMovements("b", nil)
			require.True(t, set.IsEmpty())
			require.Nil(t, set.Registers())
			require.Nil(t, set.byRegister)

			set.SetMovements("missing", []int{})
			require.Nil(t, set.byRegister)
			set.SetMovements("scalar", 1)
			movements, ok = set.Movements("scalar")
			require.True(t, ok)
			require.Equal(t, 1, movements)
		})
	}
}

func TestDefaultPlanningVisitorIgnoresNil(t *testing.T) {
	engine := NewEngine(nil)
	require.NotPanics(t, func() { InstallDefaultPlanningVisitor(engine, nil) })
	require.Nil(t, engine.planningVisitor)
}

func TestEngineRefusesADuplicateVisitor(t *testing.T) {
	tests := []struct {
		name       string
		giveFirst  func(*Engine, RegisterVisitor)
		giveSecond func(*Engine, RegisterVisitor)
	}{
		{"two additional visitors", (*Engine).AddVisitor, (*Engine).AddVisitor},
		{"additional after default", InstallDefaultPlanningVisitor, (*Engine).AddVisitor},
		{"additional after registry", InstallRegistryPlanningVisitor, (*Engine).AddVisitor},
		{"default after additional", (*Engine).AddVisitor, InstallDefaultPlanningVisitor},
		{"registry after additional", (*Engine).AddVisitor, InstallRegistryPlanningVisitor},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			engine := NewEngine(nil)
			tt.giveFirst(engine, &postingTestRegister{name: "stock"})
			require.PanicsWithValue(t,
				`posting visitor "stock" is already installed. Use AddVisitor for custom visitors and InstallRegisters for the shared register visitor`,
				func() { tt.giveSecond(engine, &postingTestRegister{name: "stock"}) })
			require.NotPanics(t, func() { tt.giveSecond(engine, &postingTestRegister{name: "prices"}) })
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
	name  string
	empty bool
	calls []registerCall
}

func (r *postingTestRegister) Name() string { return r.name }

func (r *postingTestRegister) CollectMovements(_ context.Context, doc Postable, set *MovementSet) error {
	var movements []int
	if !r.empty {
		movements = []int{doc.GetPostedVersion() + 1}
	}
	set.SetMovements(r.Name(), movements)
	return nil
}

func (r *postingTestRegister) RecordFromSet(_ context.Context, set *MovementSet) error {
	movements, _ := set.Movements(r.Name())
	r.calls = append(r.calls, registerCall{operation: "record", movements: movements})
	return nil
}

func (r *postingTestRegister) ReverseMovements(_ context.Context, recorderID id.ID, beforeVersion int) error {
	r.calls = append(r.calls, registerCall{operation: "reverse", documentID: recorderID, version: beforeVersion})
	return nil
}

type recorderProbe struct {
	postingTestRegister
	saved Postable
}

func (*recorderProbe) HasTypedRefs() bool { return true }
func (r *recorderProbe) CheckRecorder(_ context.Context, saved Postable) error {
	r.saved = saved
	return nil
}
func TestTypedRefRecorderRule(t *testing.T) {
	for _, posted := range []bool{false, true} {
		ctx := tenant.WithTxManager(t.Context(), postingTestTxManager{})
		doc := &postingTestDocument{entity.NewDocument()}
		stored := *doc
		stored.RestorePostingState(posted, 7)
		doc.RestorePostingState(!posted, 0)
		reg := &recorderProbe{postingTestRegister: postingTestRegister{name: "pairs"}}
		engine := NewEngine(nil, reg)
		engine.AddVisitor(reg)
		err := engine.PostStored(ctx, doc, func(context.Context) error {
			require.Nil(t, reg.saved)
			stored.RestorePostingState(doc.Posted, doc.PostedVersion)
			return nil
		}, func(context.Context) (Postable, error) { return &stored, nil }, nil)
		require.NoError(t, err)
		require.Same(t, &stored, reg.saved)
		require.Equal(t, 8, stored.PostedVersion)
		if posted {
			require.Len(t, reg.calls, 2)
			require.Equal(t, "reverse", reg.calls[0].operation)
			require.Equal(t, 8, reg.calls[0].version)
		} else {
			require.Len(t, reg.calls, 1)
		}
		require.Equal(t, []int{8}, reg.calls[len(reg.calls)-1].movements)
	}
}

func TestPostRequiresStoredState(t *testing.T) {
	ctx := tenant.WithTxManager(t.Context(), postingTestTxManager{})
	doc := &postingTestDocument{entity.NewDocument()}
	saved := *doc
	saved.RestorePostingState(true, 5)
	ordinary := &postingTestRegister{name: "ordinary"}
	unrelated := &recorderProbe{postingTestRegister: postingTestRegister{name: "unrelated"}}
	engine := NewEngine(nil, ordinary, unrelated)
	engine.AddVisitor(ordinary)
	persist := func(context.Context) error { return nil }
	require.Error(t, engine.Post(ctx, doc, nil, persist))
	require.NoError(t, engine.Post(ctx, doc, func(context.Context) (Postable, error) { return &saved, nil }, persist))
	require.Equal(t, 6, doc.GetPostedVersion())
	require.Equal(t, "reverse", ordinary.calls[0].operation)
	require.Equal(t, 6, ordinary.calls[0].version)
	require.Nil(t, unrelated.saved)
}

type postingLockProbe struct{ locked bool }

func (l *postingLockProbe) LockDocument(context.Context, string, id.ID) error {
	l.locked = true
	return nil
}

func TestPostStoredWithStateReadsUnderLock(t *testing.T) {
	for _, typed := range []bool{false, true} {
		ctx := tenant.WithTxManager(t.Context(), postingTestTxManager{})
		doc := &postingTestDocument{entity.NewDocument()}
		// The submitted document was read before another transaction posted it.
		stored := *doc
		stored.RestorePostingState(true, 7)
		locker := &postingLockProbe{}
		ordinary := &postingTestRegister{name: "plain"}
		check := &recorderProbe{postingTestRegister: postingTestRegister{name: "typed"}}
		engine := NewEngine(locker, ordinary, check)
		engine.AddVisitor(ordinary)
		if typed {
			engine.AddVisitor(check)
		}
		stateReads, modelReads := 0, 0
		err := engine.PostStoredWithState(ctx, doc, func(context.Context) error {
			require.Equal(t, 1, stateReads)
			require.Zero(t, modelReads)
			stored = *doc
			return nil
		}, func(context.Context) (*StoredState, error) {
			require.True(t, locker.locked)
			stateReads++
			return StateOf(&stored), nil
		}, func(context.Context) (Postable, error) {
			require.Equal(t, 8, stored.PostedVersion)
			modelReads++
			return &stored, nil
		}, nil)
		require.NoError(t, err)
		require.Equal(t, 1, stateReads)
		require.Equal(t, 8, doc.PostedVersion)
		require.Equal(t, "reverse", ordinary.calls[0].operation)
		require.Equal(t, 8, ordinary.calls[0].version)
		if typed {
			require.Equal(t, 1, modelReads)
			require.Same(t, &stored, check.saved)
		} else {
			require.Zero(t, modelReads)
		}
	}
}
