// Package operation describes user-initiated background jobs. Construct a queue
// with postgres.NewOperationQueue and register its Run as a tenant component.
package operation

import core "github.com/alex-bogatiuk/metapus/internal/application/operation"

type (
	RowError             = core.RowError
	RowErrors            = core.RowErrors
	Definition[P, R any] = core.Definition[P, R]
	Queue[P, R any]      = core.Queue[P, R]
	Request[P any]       = core.Request[P]
	Run[P any]           = core.Run[P]
	State[R any]         = core.State[R]
	Mode                 = core.Mode
	Status               = core.Status
	Action               = core.Action
	Progress             = core.Progress
)

const (
	Atomic          = core.Atomic
	Batched         = core.Batched
	External        = core.External
	Start           = core.Start
	Inspect         = core.Inspect
	Cancel          = core.Cancel
	Queued          = core.Queued
	Running         = core.Running
	CancelRequested = core.CancelRequested
	Completed       = core.Completed
	Failed          = core.Failed
	Cancelled       = core.Cancelled
)

// ErrInterrupted requests a bounded retry for recoverable attempts.
var ErrInterrupted = core.ErrInterrupted
