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
	Uploading       Status = "uploading"
	Queued          Status = "queued"
	Running         Status = "running"
	CancelRequested Status = "cancel_requested"
	Checked         Status = "checked"
	Completed       Status = "completed"
	Failed          Status = "failed"
	Cancelled       Status = "cancelled"
	Expired         Status = "expired"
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
	Checkpoint     int64
	Status         Status
	Options        P
	Progress       Progress
	Result         R
	Run            int
	Failures       int
	Token          id.ID
	CreatedAt      time.Time
	LastActivityAt time.Time
	QueuedAt       *time.Time
	StartedAt      *time.Time
	FinishedAt     *time.Time
	ErrorCode      string
	ErrorMessage   string
}

const MaxErrors = 1000

// RowErrors returned from Execute rolls back the current transaction.
// Supply only public diagnostics. The journal stores the first MaxErrors entries.
type RowErrors struct{ Rows []RowError }

func (*RowErrors) Error() string { return "operation row errors" }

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
	SaveCheckpoint(context.Context, Job[P, R], int64, int64) error
	Cleanup(context.Context) error
	Ready(context.Context) error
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
