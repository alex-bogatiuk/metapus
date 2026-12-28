package accumulation

import (
	"context"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain/posting"
)

type addOnMovement struct {
	entity.MovementBase
	Code     string         `db:"code" json:"code" register:"dimension"`
	Quantity types.Quantity `db:"quantity" json:"quantity" register:"resource"`
}

type addOnPostingDocument struct {
	entity.Document
	base func(*Movements)
}

func (*addOnPostingDocument) GetDocumentType() string { return "Fixture" }
func (d *addOnPostingDocument) RegisterMovements(_ context.Context, out *Movements) error {
	d.base(out)
	return nil
}

func addOnRegister(key string) *Register[addOnMovement] {
	return New[addOnMovement](Definition{Key: key, Table: "reg_" + key, Label: "Fixture", Kind: Balances})
}

func TestAddOnSourcesAreCollectedOnce(t *testing.T) {
	base, addOn := addOnRegister("base_stock"), addOnRegister("shop_stock")
	store := &controlTestStore{rows: make(map[string][]addOnMovement)}
	base.Bind(store)
	addOn.Bind(store)
	doc := &addOnPostingDocument{Document: entity.NewDocument()}
	doc.Date = time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)
	doc.PostedVersion = 2
	specialPeriod := doc.Date.Add(time.Hour)
	order := make([]string, 0, 3)
	doc.base = func(out *Movements) {
		order = append(order, "base")
		base.Receipt(out, addOnMovement{Code: "base", Quantity: 1})
	}
	generate := func(code string, period time.Time) AddOnSource {
		return AddOnSource{Owner: "shop", Generate: func(_ context.Context, _ posting.Postable, out *Movements) error {
			order = append(order, code)
			addOn.Receipt(out, addOnMovement{MovementBase: entity.MovementBase{Period: period}, Code: code, Quantity: 1})
			return nil
		}}
	}
	visitor := NewVisitor(map[reflect.Type][]AddOnSource{
		reflect.TypeOf(doc): {generate("first", time.Time{}), generate("second", specialPeriod)},
	}, map[string]string{addOn.Key(): "shop"})
	engine := posting.NewEngine(nil)
	Install(engine, base, addOn)
	posting.InstallRegistryPlanningVisitor(engine, visitor)
	ctx := tenant.WithTxManager(t.Context(), controlTestTx{})
	require.NoError(t, engine.Post(ctx, doc, func(ctx context.Context) (posting.Postable, error) { return doc, nil }, func(context.Context) error { return nil }))
	require.Equal(t, []string{"base", "first", "second"}, order)
	require.Len(t, store.rows, 2)
	for _, tt := range []struct {
		key   string
		codes []string
		dates []time.Time
	}{
		{base.Key(), []string{"base"}, []time.Time{doc.Date}},
		{addOn.Key(), []string{"first", "second"}, []time.Time{doc.Date, specialPeriod}},
	} {
		rows := store.rows[tt.key]
		require.Len(t, rows, len(tt.codes))
		for i, row := range rows {
			require.Equal(t, tt.codes[i], row.Code)
			require.Equal(t, doc.ID, row.RecorderID)
			require.Equal(t, doc.GetDocumentType(), row.RecorderType)
			require.Equal(t, 3, row.RecorderVersion)
			require.Equal(t, tt.dates[i], row.Period)
		}
	}
}

type documentWithoutSource struct{ entity.Document }

func (*documentWithoutSource) GetDocumentType() string { return "FixtureWithoutSource" }

func TestVisitorWithoutMovementsLeavesTheSetEmpty(t *testing.T) {
	base, addOn := addOnRegister("base_stock"), addOnRegister("shop_stock")
	noMovements := func(*Movements) {}
	recordBase := func(out *Movements) {
		base.Receipt(out, addOnMovement{Code: "base", Quantity: 1})
	}
	recordAddOn := func(out *Movements) {
		addOn.Receipt(out, addOnMovement{Code: "shop", Quantity: 1})
	}
	tests := []struct {
		name      string
		giveBase  func(*Movements)
		giveAddOn func(*Movements)
		want      []string
	}{
		{name: "without sources"},
		{name: "empty document source", giveBase: noMovements},
		{name: "empty add-on source without document source", giveAddOn: noMovements},
		{name: "empty document source with add-on movements", giveBase: noMovements, giveAddOn: recordAddOn, want: []string{addOn.Key()}},
		{name: "document movements with empty add-on source", giveBase: recordBase, giveAddOn: noMovements, want: []string{base.Key()}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var doc posting.Postable = &documentWithoutSource{entity.NewDocument()}
			if tt.giveBase != nil {
				doc = &addOnPostingDocument{Document: entity.NewDocument(), base: tt.giveBase}
			}
			var visitor Visitor
			if tt.giveAddOn != nil {
				visitor = NewVisitor(map[reflect.Type][]AddOnSource{
					reflect.TypeOf(doc): {{Owner: "shop", Generate: func(_ context.Context, _ posting.Postable, out *Movements) error {
						tt.giveAddOn(out)
						return nil
					}}},
				}, map[string]string{addOn.Key(): "shop"})
			}
			set := posting.NewMovementSet()
			require.NoError(t, visitor.CollectMovements(t.Context(), doc, set))
			require.Equal(t, tt.want, set.Registers())
			require.Equal(t, len(tt.want) == 0, set.IsEmpty())
		})
	}
}

func TestAddOnWritesOnlyItsRegisters(t *testing.T) {
	for _, tt := range []struct {
		name       string
		key        string
		baseWrites bool
	}{
		{"base accumulation", "base_stock", false},
		{"base information recorder", "base_records", false},
		{"unknown", "unknown", false},
		{"base already contributed", "base_stock", true},
		{"other add-on", "other_addon", false},
		{"platform", "platform_register", false},
		{"extensions", "client_register", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			doc := &addOnPostingDocument{Document: entity.NewDocument(), base: func(out *Movements) {
				if tt.baseWrites {
					Collect(out, tt.key, "base")
				}
			}}
			visitor := NewVisitor(map[reflect.Type][]AddOnSource{
				reflect.TypeOf(doc): {{Owner: "shop", Generate: func(_ context.Context, _ posting.Postable, out *Movements) error {
					Collect(out, tt.key, "add-on")
					return nil
				}}},
			}, map[string]string{"other_addon": "outside"})
			set := posting.NewMovementSet()
			err := visitor.CollectMovements(t.Context(), doc, set)
			require.Equal(t, apperror.CodeInternal, apperror.Public(err).Code)
			require.True(t, set.IsEmpty())
		})
	}
}

type controlTestStore struct {
	Store
	locks []int64
	rows  map[string][]addOnMovement
}

func (*controlTestStore) SelectMovementsBetween(context.Context, *Schema, time.Time, time.Time, Filter, any) error {
	return nil
}
func (*controlTestStore) SelectRecorderTotals(context.Context, *Schema, id.ID, any) error { return nil }
func (s *controlTestStore) LockCombinations(_ context.Context, keys []int64) error {
	s.locks = append(s.locks, keys...)
	return nil
}
func (s *controlTestStore) CreateMovements(_ context.Context, schema *Schema, rows []Movement) error {
	for _, row := range rows {
		s.rows[schema.Key] = append(s.rows[schema.Key], *row.(*addOnMovement))
	}
	return nil
}

type controlTestTx struct{}

func (controlTestTx) RunInTransaction(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

func TestControlPlansAddOnMovements(t *testing.T) {
	base, addOn := addOnRegister("base_stock"), addOnRegister("shop_stock")
	store := &controlTestStore{rows: make(map[string][]addOnMovement)}
	base.Bind(store)
	addOn.Bind(store)
	baseCalls, addOnCalls := 0, 0
	doc := &addOnPostingDocument{Document: entity.NewDocument()}
	doc.Date = time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)
	doc.base = func(out *Movements) {
		baseCalls++
		base.Receipt(out, addOnMovement{Code: "A", Quantity: 1})
	}
	visitor := NewVisitor(map[reflect.Type][]AddOnSource{
		reflect.TypeOf(doc): {{Owner: "shop", Generate: func(_ context.Context, _ posting.Postable, out *Movements) error {
			addOnCalls++
			_, _, _, at := out.Recorder()
			require.Equal(t, doc.Date, at)
			addOn.Receipt(out, addOnMovement{Code: "B", Quantity: 2})
			return nil
		}}},
	}, map[string]string{addOn.Key(): "shop"})
	want := []int64{lockKey(base.Key(), combinationKey([]any{"A"})), lockKey(addOn.Key(), combinationKey([]any{"B"}))}
	slices.Sort(want)
	engine := posting.NewEngine(nil)
	if lockKey(base.Key(), combinationKey([]any{"A"})) == want[0] {
		InstallRecorders(engine, addOn, base)
	} else {
		InstallRecorders(engine, base, addOn)
	}
	posting.InstallDefaultPlanningVisitor(engine, visitor)
	ctx := tenant.WithTxManager(t.Context(), controlTestTx{})
	require.NoError(t, engine.Post(ctx, doc, func(ctx context.Context) (posting.Postable, error) { return doc, nil }, func(context.Context) error { return nil }))
	require.Equal(t, 1, baseCalls)
	require.Equal(t, 1, addOnCalls)
	require.Equal(t, want, store.locks)
	require.Equal(t, doc.Date, store.rows[base.Key()][0].Period)
	require.Equal(t, doc.Date, store.rows[addOn.Key()][0].Period)
}

func TestNewVisitorRejectsInvalidAddOnSources(t *testing.T) {
	generate := func(context.Context, posting.Postable, *Movements) error { return nil }
	model := reflect.TypeFor[*addOnPostingDocument]()
	for _, tt := range []struct {
		name string
		give AddOnSource
	}{
		{"empty owner", AddOnSource{Generate: generate}},
		{"nil generator", AddOnSource{Owner: "shop"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			require.Panics(t, func() {
				NewVisitor(map[reflect.Type][]AddOnSource{model: {tt.give}}, nil)
			})
		})
	}

	t.Run("restricted collection rejects an empty owner", func(t *testing.T) {
		out := NewMovements(id.New(), "Fixture", 1, time.Time{})
		out.restricted = true
		Collect(out, "unknown", "row")
		require.ErrorAs(t, out.Err(), new(registerOwnershipViolation))
		require.Empty(t, out.byKey)
	})
}
