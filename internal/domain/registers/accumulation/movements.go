package accumulation

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/posting"
	"github.com/alex-bogatiuk/metapus/pkg/logger"
)

// Source is implemented by a document that moves declarative registers.
// RegisterMovements adds the document's movements to out with each
// register's Receipt, Expense or Turnover. It is a pure function of the
// document: the same document gives the same movements.
//
//	func (d *GoodsReceipt) RegisterMovements(_ context.Context, out *accumulation.Movements) error {
//		for _, line := range d.Goods {
//			warehouse_stock.Register.Receipt(out, warehouse_stock.Movement{WarehouseID: d.WarehouseID, ItemID: line.ItemID, Quantity: line.Quantity})
//		}
//		return nil
//	}
type Source interface {
	RegisterMovements(ctx context.Context, out *Movements) error
}

// Movements collects a document's movements in all declarative registers.
// The registers fill each movement's recorder, version and record type; the
// period is the document's date unless the movement sets its own.
type Movements struct {
	recorderID      id.ID
	recorderType    string
	recorderVersion int
	period          time.Time
	byKey           map[string]any
	keys            []string
	errs            []error
	restricted      bool
	addOn           string
	owners          map[string]string
}

// NewMovements starts the movements of the posting of recorderType
// recorderID as its version recorderVersion, dated period.
func NewMovements(recorderID id.ID, recorderType string, recorderVersion int, period time.Time) *Movements {
	return &Movements{recorderID: recorderID, recorderType: recorderType, recorderVersion: recorderVersion, period: period, byKey: map[string]any{}}
}

func (m *Movements) fail(err error) { m.errs = append(m.errs, err) }

// Recorder is the document whose movements m collects: its ID and type, the
// version this posting gives it and its date.
func (m *Movements) Recorder() (recorderID id.ID, recorderType string, version int, period time.Time) {
	return m.recorderID, m.recorderType, m.recorderVersion, m.period
}

// Fail notes a mistake made while adding records; Err reports it and the
// posting stops.
func (m *Movements) Fail(err error) { m.fail(err) }

// Collect adds item to the list kept under key. Accumulation registers add
// their movements through it, and other declarative registers (information
// registers) their records, so one Source fills all of a document's
// registers. Every item under a key has the same type.
func Collect[T any](m *Movements, key string, item T) {
	if m.restricted && (m.addOn == "" || m.owners[key] != m.addOn) {
		m.fail(registerOwnershipViolation{register: key})
		return
	}
	list, _ := m.byKey[key].([]T)
	if list == nil {
		m.keys = append(m.keys, key)
	}
	m.byKey[key] = append(list, item)
}

type registerOwnershipViolation struct{ register string }

func (e registerOwnershipViolation) Error() string {
	return fmt.Sprintf("register %q is not owned by the movement source", e.register)
}

// Err reports mistakes made while adding movements.
func (m *Movements) Err() error { return errors.Join(m.errs...) }

// AddOnSource adds an add-on owner's movements for one declared document type.
type AddOnSource struct {
	Owner    string
	Generate func(context.Context, posting.Postable, *Movements) error
}

// Visitor collects a document's movements and those of its add-on sources into
// a single movement set. A zero Visitor collects only the document's own.
// Install it through the register installers, which share the engine's planning
// slot. When calling CollectMovements directly, the caller controls how often
// it runs. A repeated call invokes the sources again and overwrites only the
// register keys collected on that call.
type Visitor struct {
	sources map[reflect.Type][]AddOnSource
	owners  map[string]string
}

// NewVisitor takes the sources by document pointer type and the add-on owners
// of register keys. Keys of registers outside an add-on have no add-on owner.
func NewVisitor(sources map[reflect.Type][]AddOnSource, owners map[string]string) Visitor {
	snapshot := make(map[reflect.Type][]AddOnSource, len(sources))
	for model, list := range sources {
		for _, source := range list {
			if source.Owner == "" || source.Generate == nil {
				panic(fmt.Sprintf("invalid add-on movement source for %v: owner and generator are required", model))
			}
		}
		snapshot[model] = slices.Clone(list)
	}
	return Visitor{sources: snapshot, owners: maps.Clone(owners)}
}

func (Visitor) Name() string { return "accumulation" }

func (v Visitor) CollectMovements(ctx context.Context, doc posting.Postable, set *posting.MovementSet) error {
	source, hasSource := doc.(Source)
	sources := v.sources[reflect.TypeOf(doc)]
	if !hasSource && len(sources) == 0 {
		return nil
	}
	var period time.Time
	if dated, ok := doc.(interface{ GetDate() time.Time }); ok {
		period = dated.GetDate()
	}
	out := NewMovements(doc.GetID(), doc.GetDocumentType(), doc.GetPostedVersion()+1, period)
	out.owners = v.owners
	if hasSource {
		if err := source.RegisterMovements(ctx, out); err != nil {
			return fmt.Errorf("generate register movements: %w", err)
		}
		if err := out.Err(); err != nil {
			return fmt.Errorf("generate register movements: %w", err)
		}
	}
	for _, source := range sources {
		out.restricted = true
		out.addOn = source.Owner
		err := source.Generate(ctx, doc, out)
		if collected := out.Err(); collected != nil {
			if violation, ok := errors.AsType[registerOwnershipViolation](collected); ok {
				logger.Error(ctx, "add-on register ownership violation",
					"addon", source.Owner, "register", violation.register,
					"document_type", doc.GetDocumentType(), "document_id", doc.GetID())
				return apperror.NewInternal(nil)
			}
			return fmt.Errorf("generate register movements: %w", collected)
		}
		if err != nil {
			return fmt.Errorf("generate %s register movements: %w", source.Owner, err)
		}
	}
	for _, key := range out.keys {
		set.SetMovements(key, out.byKey[key])
	}
	return nil
}

// Install attaches accumulation registers to an engine without a registry.
func Install(engine *posting.Engine, registers ...Declared) []entity.MovementProvider {
	if len(registers) == 0 {
		return nil
	}
	posting.InstallDefaultPlanningVisitor(engine, Visitor{})
	return InstallRecorders(engine, registers...)
}

// InstallRecorders adds the recorders and one control for the supplied
// registers. The engine must use the shared declarative planning visitor.
func InstallRecorders(engine *posting.Engine, registers ...Declared) []entity.MovementProvider {
	if len(registers) == 0 {
		return nil
	}
	providers := make([]entity.MovementProvider, 0, len(registers))
	for _, r := range registers {
		engine.AddRecorder(r)
		providers = append(providers, r)
	}
	engine.AddRecorder(controller{registers: slices.Clone(registers)})
	return providers
}

var _ posting.RegisterVisitor = Visitor{}
