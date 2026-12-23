// Package operation describes the run of a background command of a processing:
// its parameters, progress and row errors. registry.Processing declares the
// command; the platform owns its queue.
package operation

import core "github.com/alex-bogatiuk/metapus/internal/application/operation"

type (
	// RowError is a problem of one row or object, shown to the author.
	RowError = core.RowError
	// RowErrors fails an Atomic command with the errors of its rows.
	RowErrors = core.RowErrors
	// Run gives a background command its parameters, file and progress.
	Run[P any] = core.Run[P]
	// Mode is the transaction boundary of a background command.
	Mode = core.Mode
	// Progress counts what a command has done so far.
	Progress = core.Progress
)

const (
	// Atomic commits the work and its outcome together.
	Atomic = core.Atomic
	// Batched commits each batch with its checkpoint.
	Batched = core.Batched
	// External works outside a transaction.
	External = core.External
)
