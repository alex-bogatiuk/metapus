// Package operation executes durable tenant-scoped jobs independently of the initiating request.
package operation

import (
	"context"
	"errors"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/application/tempfile"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

const LeaseDuration = time.Minute

var (
	ErrOwnership   = errors.New("operation attempt is no longer running")
	ErrBusy        = errors.New("operation resource is busy")
	ErrInterrupted = errors.New("operation transaction was interrupted")
)

type Status string

const (
	Queued          Status = "queued"
	Running         Status = "running"
	CancelRequested Status = "cancel_requested"
	Completed       Status = "completed"
	Failed          Status = "failed"
	Cancelled       Status = "cancelled"
)

type Progress struct {
	Phase      string `json:"phase"`
	Bytes      int64  `json:"bytesRead"`
	Rows       int64  `json:"rows"`
	Applied    int64  `json:"applied"`
	ErrorCount int64  `json:"errorCount"`
}

type Job[P, R any] struct {
	ID     id.ID
	Key    string
	Author id.ID
	tempfile.File
	Checkpoint   int64
	Status       Status
	Options      P
	Progress     Progress
	Result       R
	Failures     int
	Token        id.ID
	CancelledBy  *id.ID
	ErrorCode    string
	ErrorMessage string
}

// MaxErrors bounds the journal of one operation. Progress.ErrorCount counts every error.
const MaxErrors = 1000

// RowErrors returned from Execute rolls back the current transaction.
// Supply only public diagnostics. To record an error and carry on, use Run.Report.
type RowErrors struct {
	Rows []RowError
	// Count is the number of all errors of the operation, when Rows is only
	// their beginning or some of them have been counted already.
	Count int64
	// Message says what failed; empty is a general text.
	Message string
}

func (*RowErrors) Error() string { return "operation row errors" }

// RowError is one diagnostic. Seq is assigned by the journal; Line is zero for
// an object that did not come from a file.
type RowError struct {
	Seq     int    `json:"seq"`
	Line    int    `json:"line"`
	Column  string `json:"column"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type Transaction func(context.Context, func(context.Context) error) error

type Attempts[P, R any] interface {
	Claim(context.Context) (Job[P, R], bool, error)
	Renew(context.Context, Job[P, R]) (Status, error)
	Publish(context.Context, Job[P, R], Progress) (bool, error)
	Finish(context.Context, Job[P, R], Outcome[R]) (bool, error)
	SaveCheckpoint(context.Context, Job[P, R], Batch) error
	// Transient reports a storage failure after which the attempt may be repeated.
	Transient(error) bool
	Cleanup(context.Context) error
	Ready(context.Context) error
}

// Batch is what a committed batch leaves behind besides its business writes.
type Batch struct {
	From, To int64
	Progress Progress
	Errors   []RowError
}

type Outcome[R any] struct {
	Status      Status
	Progress    Progress
	Result      R
	Errors      []RowError
	Code        string
	Message     string
	Interrupted bool
	Backoff     bool
	Shutdown    bool
}
