package accumulation

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"sync/atomic"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/posting"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers"
)

// Store keeps the movements and balances of any declarative register. The
// platform's PostgreSQL store implements it; it holds no state of its own
// and takes the transaction from the context. dst is a pointer to a slice of
// the register's movement type.
type Store interface {
	// Location is the tenant's time zone.
	Location(ctx context.Context) (*time.Location, error)
	CreateMovements(ctx context.Context, schema *Schema, movements []Movement) error
	DeleteMovements(ctx context.Context, schema *Schema, recorderID id.ID, beforeVersion int) error
	SelectMovements(ctx context.Context, schema *Schema, recorderID id.ID, dst any) error
	SelectBalances(ctx context.Context, schema *Schema, filter Filter, dst any) error
	SelectBalancesAt(ctx context.Context, schema *Schema, at time.Time, filter Filter, dst any) error
	SelectTurnovers(ctx context.Context, schema *Schema, from, to time.Time, filter Filter, dst any) error
	// SelectMovementsBetween reads the movements of [from, to), a zero bound
	// being open, by period.
	SelectMovementsBetween(ctx context.Context, schema *Schema, from, to time.Time, filter Filter, dst any) error
	// SelectRecorderTotals sums the document's movements per combination of
	// dimensions, receipts less expenses.
	SelectRecorderTotals(ctx context.Context, schema *Schema, recorderID id.ID, dst any) error
	// SelectBalancesOf reads the balances rows of the given combinations,
	// each the dimension values in schema order; a combination without a row
	// is left out.
	SelectBalancesOf(ctx context.Context, schema *Schema, combinations [][]any, dst any) error
	// LockCombinations takes a transaction lock on each key in the order
	// given; the posting sorts the keys of all registers it moves.
	LockCombinations(ctx context.Context, keys []int64) error
}

// Filter selects combinations of dimensions: column → value, or a slice of
// values for any of them. An empty filter selects all.
type Filter map[string]any

// Declared is a register as the platform sees it, whatever its movement
// type: it binds to the store, records postings and shows a document's
// movements. Only New makes one.
type Declared interface {
	Schema() *Schema
	Bind(store Store)
	BindNames(names domain.RefResolver)
	posting.RegisterRecorder
	entity.MovementProvider
	planControl(ctx context.Context, doc posting.Postable, set *posting.MovementSet) (*controlPlan, error)
}

// Register is an accumulation register whose movements have type M.
// Declare it once as a package variable with New and register it with the
// configuration's registry (RegisterAccumulation), which binds its storage.
type Register[M any] struct {
	schema  *Schema
	store   atomic.Pointer[storeBox]
	names   atomic.Pointer[namesBox]
	control atomic.Pointer[controlBox[M]]
}

type storeBox struct{ Store }

type namesBox struct{ domain.RefResolver }

type controlBox[M any] struct {
	check func(ctx context.Context, doc posting.Postable, balances []M) error
}

// Control gives the register a rule of its own for what a posting leaves,
// beside NonNegative: check runs in the transaction of every posting and
// unposting that moves the register, once every register is written, with
// the combinations the posting moves locked. It gets the document being
// posted (as stored, for an unposting) and the balances rows of those
// combinations; an error refuses the posting as it is. Controlling again
// replaces the check.
func (r *Register[M]) Control(check func(ctx context.Context, doc posting.Postable, balances []M) error) {
	r.control.Store(&controlBox[M]{check})
}

// BindNames lets the register name the references in its messages, such as
// the warehouse and item of a shortage, as the user may read them. Without
// it the messages show their IDs.
func (r *Register[M]) BindNames(names domain.RefResolver) {
	r.names.Store(&namesBox{names})
}

// Present names the objects as the user of the context may read them, for the
// messages of the register's own check (Control). An object the user may not
// read is left out, and all of them are without BindNames.
func (r *Register[M]) Present(ctx context.Context, refs []entity.TypedRef) (map[entity.TypedRef]domain.RefResolveResult, error) {
	named := make(map[entity.TypedRef]domain.RefResolveResult, len(refs))
	names := r.resolver()
	if names == nil || len(refs) == 0 {
		return named, nil
	}
	requests := make([]domain.RefResolveRequest, len(refs))
	for i, ref := range refs {
		requests[i] = domain.RefResolveRequest{RefType: ref.Type, RefID: ref.ID}
	}
	resolved, err := names.ResolveRefs(ctx, requests)
	if err != nil {
		return nil, fmt.Errorf("name the objects of register %s: %w", r.schema.Key, err)
	}
	for _, result := range resolved {
		named[entity.NewTypedRef(result.RefType, result.RefID)] = result
	}
	return named, nil
}

func (r *Register[M]) resolver() domain.RefResolver {
	if box := r.names.Load(); box != nil {
		return box.RefResolver
	}
	return nil
}

// New declares the register def with movements of type M. It panics when
// the description is wrong, as a mistake in a declaration found at start-up.
func New[M any](def Definition) *Register[M] {
	if _, ok := any(new(M)).(Movement); !ok {
		panic(fmt.Sprintf("accumulation register %q: *%s has no Header method; embed entity.MovementBase", def.Key, reflect.TypeFor[M]()))
	}
	schema, err := NewSchema(def, reflect.TypeFor[M]())
	if err != nil {
		panic(err.Error())
	}
	return &Register[M]{schema: schema}
}

// Schema describes the register's tables and fields.
func (r *Register[M]) Schema() *Schema { return r.schema }

// Key is the register's key.
func (r *Register[M]) Key() string { return r.schema.Key }

// Bind gives the register its storage. The registry binds every register it
// is given; binding again replaces the store.
func (r *Register[M]) Bind(store Store) { r.store.Store(&storeBox{store}) }

// Location is the tenant's time zone: the days and months of the register's
// reports are days and months in it. A document whose movements depend on a
// calendar period, such as a month closing, takes the period in it.
func (r *Register[M]) Location(ctx context.Context) (*time.Location, error) {
	store, err := r.storage()
	if err != nil {
		return nil, err
	}
	return store.Location(ctx)
}

func (r *Register[M]) storage() (Store, error) {
	box := r.store.Load()
	if box == nil {
		return nil, apperror.NewInternal(fmt.Errorf("accumulation register %s is not bound to storage", r.schema.Key))
	}
	return box.Store, nil
}

// Receipt adds m to the register's balance in out: the document's movements.
// The recorder and period come from out, unless m sets its own period.
func (r *Register[M]) Receipt(out *Movements, m M) { r.add(out, entity.RecordTypeReceipt, m) }

// Expense takes m away from the register's balance in out. A Turnovers
// register has no expense; use Turnover.
func (r *Register[M]) Expense(out *Movements, m M) {
	if r.schema.Kind != Balances {
		out.fail(fmt.Errorf("turnovers register %s has no expenses", r.schema.Key))
		return
	}
	r.add(out, entity.RecordTypeExpense, m)
}

// Turnover adds m to a Turnovers register in out.
func (r *Register[M]) Turnover(out *Movements, m M) { r.add(out, entity.RecordTypeReceipt, m) }

func (r *Register[M]) add(out *Movements, recordType entity.RecordType, m M) {
	if err := r.schema.check(reflect.ValueOf(m)); err != nil {
		out.fail(err)
		return
	}
	h := any(&m).(Movement).Header()
	period := h.Period
	if period.IsZero() {
		period = out.period
	}
	*h = entity.NewMovementBase(out.recorderID, out.recorderType, out.recorderVersion, period, recordType)
	Collect(out, r.schema.Key, m)
}

// Name is the register's key: its place in a posting's movement set.
func (r *Register[M]) Name() string { return r.schema.Key }

// RecordFromSet writes the movements a posting collected for the register.
func (r *Register[M]) RecordFromSet(ctx context.Context, set *posting.MovementSet) error {
	raw, ok := set.Movements(r.schema.Key)
	if !ok {
		return nil
	}
	plan, ok := raw.([]M)
	if !ok {
		return fmt.Errorf("register %s movements have type %T", r.schema.Key, raw)
	}
	if len(plan) == 0 {
		return nil
	}
	store, err := r.storage()
	if err != nil {
		return err
	}
	// The plan stays as generated; the store stamps copies.
	rows := make([]M, len(plan))
	copy(rows, plan)
	movements := make([]Movement, len(rows))
	for i := range rows {
		if err := r.schema.check(reflect.ValueOf(&rows[i]).Elem()); err != nil {
			return err
		}
		movements[i] = any(&rows[i]).(Movement)
	}
	if err := store.CreateMovements(ctx, r.schema, movements); err != nil {
		return fmt.Errorf("record %s movements: %w", r.schema.Key, err)
	}
	return nil
}

// ReverseMovements removes the movements of the document's earlier
// postings; the balances follow them.
func (r *Register[M]) ReverseMovements(ctx context.Context, recorderID id.ID, beforeVersion int) error {
	store, err := r.storage()
	if err != nil {
		return err
	}
	if err := store.DeleteMovements(ctx, r.schema, recorderID, beforeVersion); err != nil {
		return fmt.Errorf("reverse %s movements: %w", r.schema.Key, err)
	}
	return nil
}

// Movements returns the movements of the document recorderID.
func (r *Register[M]) Movements(ctx context.Context, recorderID id.ID) ([]M, error) {
	store, err := r.storage()
	if err != nil {
		return nil, err
	}
	var result []M
	if err := store.SelectMovements(ctx, r.schema, recorderID, &result); err != nil {
		return nil, fmt.Errorf("select %s movements: %w", r.schema.Key, err)
	}
	return result, nil
}

// Balances returns the current balances of the combinations filter selects,
// one movement-shaped row per combination with its dimensions and resources;
// combinations whose resources are all zero are left out.
func (r *Register[M]) Balances(ctx context.Context, filter Filter) ([]M, error) {
	if r.schema.Kind != Balances {
		return nil, apperror.NewValidation(fmt.Sprintf("turnovers register %s has no balances", r.schema.Key))
	}
	return r.query(ctx, filter, func(store Store, dst *[]M) error {
		return store.SelectBalances(ctx, r.schema, filter, dst)
	})
}

// BalancesAt returns the balances at the moment at: the movements before it.
func (r *Register[M]) BalancesAt(ctx context.Context, at time.Time, filter Filter) ([]M, error) {
	if r.schema.Kind != Balances {
		return nil, apperror.NewValidation(fmt.Sprintf("turnovers register %s has no balances", r.schema.Key))
	}
	return r.query(ctx, filter, func(store Store, dst *[]M) error {
		return store.SelectBalancesAt(ctx, r.schema, at, filter, dst)
	})
}

// Turnovers returns the change of each combination over [from, to): the
// receipts less the expenses, or the sum of a Turnovers register.
func (r *Register[M]) Turnovers(ctx context.Context, from, to time.Time, filter Filter) ([]M, error) {
	if !from.Before(to) {
		return nil, apperror.NewValidation("the period start must precede its end")
	}
	return r.query(ctx, filter, func(store Store, dst *[]M) error {
		return store.SelectTurnovers(ctx, r.schema, from, to, filter, dst)
	})
}

// MovementsBetween returns the movements of [from, to) with their recorders and
// attributes, ordered by period and then by recorder, in the order each
// document recorded its own. A zero bound is open. Prefer Turnovers and
// BalancesAt when their sums are enough: this reads every row.
func (r *Register[M]) MovementsBetween(ctx context.Context, from, to time.Time, filter Filter) ([]M, error) {
	if !from.IsZero() && !to.IsZero() && !from.Before(to) {
		return nil, apperror.NewValidation("the period start must precede its end")
	}
	return r.query(ctx, filter, func(store Store, dst *[]M) error {
		return store.SelectMovementsBetween(ctx, r.schema, from, to, filter, dst)
	})
}

func (r *Register[M]) query(ctx context.Context, filter Filter, run func(Store, *[]M) error) ([]M, error) {
	for column := range filter {
		if !r.schema.IsDimension(column) {
			return nil, apperror.NewValidation(fmt.Sprintf("register %s has no dimension %s", r.schema.Key, column))
		}
	}
	store, err := r.storage()
	if err != nil {
		return nil, err
	}
	var result []M
	if err := run(store, &result); err != nil {
		return nil, fmt.Errorf("query %s: %w", r.schema.Key, err)
	}
	return result, nil
}

// RegisterName is the register's name for people.
func (r *Register[M]) RegisterName() string { return r.schema.Label }

// GetDocumentMovements shows the document's movements in the register.
func (r *Register[M]) GetDocumentMovements(ctx context.Context, recorderID id.ID) ([]entity.DocumentMovement, error) {
	return r.ReadableDocumentMovements(ctx, recorderID, nil)
}

// ReadableDocumentMovements shows the document's movements that keep
// admits; nil keeps all. keep sees the movement (a pointer to the register's
// movement type) and the IDs of its reference dimensions by column, before
// any column is hidden from the reader.
func (r *Register[M]) ReadableDocumentMovements(ctx context.Context, recorderID id.ID, keep func(movement any, references map[string]string) bool) ([]entity.DocumentMovement, error) {
	movements, err := r.Movements(ctx, recorderID)
	if err != nil {
		return nil, err
	}
	fields := slices.Concat(r.schema.Dimensions, r.schema.Attributes, r.schema.Resources)
	columns := make([]entity.MovementColumnDef, 0, len(fields))
	for _, f := range fields {
		columns = append(columns, entity.MovementColumnDef{
			AllowedRefTypes: slices.Clone(f.AllowedRefTypes), Key: f.Column, PolicyField: f.Column, Label: f.Label, Type: string(f.Type), RefEntity: f.Ref, CurrencyRef: f.Currency,
		})
	}
	result := make([]entity.DocumentMovement, 0, len(movements))
	for i := range movements {
		v := reflect.ValueOf(&movements[i]).Elem()
		if keep != nil {
			references := map[string]string{}
			for _, f := range r.schema.Dimensions {
				if f.Type == registers.FieldRef {
					references[f.Column] = v.FieldByIndex(f.index).Interface().(id.ID).String()
				}
			}
			if !keep(&movements[i], references) {
				continue
			}
		}
		h := any(&movements[i]).(Movement).Header()
		data := make(map[string]any, len(columns))
		for _, f := range slices.Concat(r.schema.Dimensions, r.schema.Attributes) {
			if value := v.FieldByIndex(f.index).Interface(); !registers.Empty(value) {
				data[f.Column] = registers.MovementValue(value, f.EnumValues())
			}
		}
		for _, f := range r.schema.Resources {
			data[f.Column] = v.FieldByIndex(f.index).Interface()
		}
		result = append(result, entity.DocumentMovement{
			PolicyEntity: r.schema.Key,
			RegisterName: r.schema.Label,
			RecordType:   string(h.RecordType),
			Period:       h.Period,
			Columns:      columns,
			Data:         data,
		})
	}
	return result, nil
}

var (
	_ posting.RegisterRecorder = (*Register[entity.MovementBase])(nil)
	_ entity.MovementProvider  = (*Register[entity.MovementBase])(nil)
	_ Declared                 = (*Register[entity.MovementBase])(nil)
)

func (r *Register[M]) HasTypedRefs() bool { return r.schema.HasTypedRefs() }

// PlannedTypedRefs collects polymorphic reference targets from the planned
// movements of an accumulation register.
func (r *Register[M]) PlannedTypedRefs(set *posting.MovementSet) ([]posting.PlannedTypedRef, error) {
	if !r.schema.HasTypedRefs() {
		return nil, nil
	}
	raw, ok := set.Movements(r.schema.Key)
	if !ok {
		return nil, nil
	}
	plan, ok := raw.([]M)
	if !ok {
		return nil, fmt.Errorf("register %s movements have type %T", r.schema.Key, raw)
	}
	if len(plan) == 0 {
		return nil, nil
	}
	var refs []posting.PlannedTypedRef
	for i := range plan {
		if err := r.schema.check(reflect.ValueOf(&plan[i]).Elem()); err != nil {
			return nil, err
		}
	}
	for _, f := range r.schema.typedRefs() {
		for i := range plan {
			ref := reflect.ValueOf(&plan[i]).Elem().FieldByIndex(f.index).Interface().(entity.TypedRef)
			if ref.IsZero() {
				continue
			}
			refs = append(refs, posting.PlannedTypedRef{
				Ref:   ref,
				Table: r.schema.refTables[ref.Type],
				Field: r.schema.Key + "." + f.Column,
			})
		}
	}
	return refs, nil
}

// LockPlannedTypedRefs locks planned polymorphic reference targets in global
// entity lock order through the bound store.
func (r *Register[M]) LockPlannedTypedRefs(ctx context.Context, source entity.TypedRef, exists bool, refs []posting.PlannedTypedRef) (context.Context, error) {
	store, err := r.storage()
	if err != nil {
		return ctx, err
	}
	return r.schema.LockPlanned(ctx, store, source, exists, refs)
}

// CheckRecorder reads the final rows, after both the movements and the document were saved.
func (r *Register[M]) CheckRecorder(ctx context.Context, stored posting.Postable) error {
	allowed := r.schema.StoredReferences(stored)
	rows, err := r.Movements(ctx, stored.GetID())
	if err != nil {
		return err
	}
	for _, row := range rows {
		for _, field := range r.schema.typedRefs() {
			ref := reflect.ValueOf(row).FieldByIndex(field.index).Interface().(entity.TypedRef)
			if ref.IsZero() {
				continue
			}
			if !allowed[ref] || !slices.Contains(field.AllowedRefTypes, ref.Type) {
				return apperror.NewValidation(fmt.Sprintf("%s.%s: ссылка отсутствует в документе", r.schema.Key, field.Column))
			}
		}
	}
	return nil
}
