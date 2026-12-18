// Package cursor provides opaque keyset pagination cursors: the request
// parameters and the boundary token (KeysetPayload).
package cursor

// Direction of cursor-based pagination.
type Direction string

const (
	DirAfter  Direction = "after"  // forward: load items after cursor (scroll down)
	DirBefore Direction = "before" // backward: load items before cursor (scroll up)
	DirAround Direction = "around" // teleportation: load items around target ID
)

// Request contains cursor pagination parameters parsed from query string.
type Request struct {
	Direction Direction
	Token     string // opaque cursor token (for after/before)
	TargetID  string // UUID string (for around)
}
