// Package posting — recorder.go provides the RegisterRecorder abstraction.
// RegisterRecorder decouples the Engine from concrete register services,
// enabling client extensions to add new register types without modifying core.
package posting

import (
	"context"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

// RegisterRecorder handles recording and reversal of movements for one register type.
// Declarative registers supply their recorders when installed. For a custom
// register, a Module installs a visitor that calls MovementSet.SetMovements
// and a recorder that reads with MovementSet.Movements and writes to the register.
type RegisterRecorder interface {
	// Name returns the register name for logging/debugging.
	Name() string

	// RecordFromSet extracts and records relevant movements from the set.
	// Implementations should no-op if there are no movements of their type.
	RecordFromSet(ctx context.Context, set *MovementSet) error

	// ReverseMovements reverses a document version. Append-only ledgers append
	// opposite entries rather than deleting their original movements.
	ReverseMovements(ctx context.Context, recorderID id.ID, beforeVersion int) error
}

// PostingValidator is an optional interface for recorders that need to validate
// constraints before recording movements (e.g., balance availability check).
// If a RegisterRecorder also implements PostingValidator, the Engine calls
// ValidateBeforePost after collecting movements but before recording.
type PostingValidator interface {
	ValidateBeforePost(ctx context.Context, set *MovementSet) error
}

// PostingResourceLocker runs before evidence validators, balances and old
// movement reversals. It locks a complete resource set, without writing money.
type PostingResourceLocker interface {
	LockPostingResources(context.Context, Postable) error
	LockReversalResources(context.Context, id.ID) error
}

// PostingController is an optional interface for recorders that check what a
// posting or unposting did to their registers, such as a balance that may not
// go negative. Inside the transaction, after the resource locks and before any
// movement is reversed, the engine calls BeginControl; it may lock what it
// will check and note the state before. The check it returns runs once every
// register is written, still in the transaction, and its error fails the
// operation. movements contains the new movements from the planning visitor
// and is nil when unposting.
type PostingController interface {
	BeginControl(ctx context.Context, doc Postable, movements *MovementSet) (PostingCheck, error)
}

// PostingCheck checks the outcome of a posting; a nil check checks nothing.
type PostingCheck func(ctx context.Context) error

// PlannedTypedRef is a polymorphic reference target carried by a planned
// register movement that must be validated and locked before balance controls.
type PlannedTypedRef struct {
	Ref   entity.TypedRef
	Table string
	// Field names the register field as "<register>.<field>".
	Field string
}

// PlannedReferenceCollector is implemented by recorders whose planned
// movements may contain polymorphic TypedRef targets.
type PlannedReferenceCollector interface {
	PlannedTypedRefs(set *MovementSet) ([]PlannedTypedRef, error)
}

// PlannedReferenceLocker validates and locks polymorphic reference targets
// in the platform's global reference lock order and marks them locked in ctx.
type PlannedReferenceLocker interface {
	LockPlannedTypedRefs(ctx context.Context, source entity.TypedRef, exists bool, refs []PlannedTypedRef) (context.Context, error)
}
