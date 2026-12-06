package posting

import "context"

// RegisterVisitor examines a Postable document and collects register-specific movements.
// Each register type provides its own visitor; configuration-specific
// registers keep their visitors next to the register, outside this package.
//
// The Engine iterates all registered visitors during posting.
// Declarative registers share a planning visitor. A Module can install a
// custom visitor with Engine.AddVisitor.
type RegisterVisitor interface {
	// Name identifies the visitor uniquely within an engine.
	Name() string

	// CollectMovements examines the document and replaces movements for the
	// registers it collects in the set.
	// If the document doesn't implement the corresponding source interface,
	// the visitor must return nil (skip silently).
	CollectMovements(ctx context.Context, doc Postable, set *MovementSet) error
}
