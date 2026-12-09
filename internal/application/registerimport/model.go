// Package registerimport owns the upload and execution lifecycle for information registers.
package registerimport

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
)

const (
	ChunkSize       = 4 << 20
	MaxFileSize     = 1 << 30
	MaxWorkbookSize = 100 << 20
	BatchSize       = 10_000
	LeaseDuration   = 60 * time.Second
	MaxErrors       = 1000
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

const (
	Upsert  = "upsert"
	Replace = "replace"
)

var (
	ErrOwnership   = errors.New("register import attempt is no longer running")
	ErrWriterBusy  = errors.New("information register writer is busy")
	ErrInterrupted = errors.New("register import transaction was interrupted")
)

func Permission(key string) string { return "register:" + key + ":import" }

type Options struct {
	Mapping map[string]string `json:"mapping" binding:"required"`
	Mode    string            `json:"mode" binding:"required"`
	Scope   map[string]string `json:"scope,omitzero"`
	Period  string            `json:"period,omitzero"`
	DryRun  bool              `json:"dryRun,omitzero"`
}

type Progress struct {
	Phase      string `json:"phase"`
	Bytes      int64  `json:"bytesRead"`
	Rows       int64  `json:"rows"`
	Applied    int64  `json:"applied"`
	ErrorCount int64  `json:"errorCount"`
}

type Result struct {
	Written     int64 `json:"written"`
	Deleted     int64 `json:"deleted"`
	WouldWrite  int64 `json:"wouldWrite"`
	WouldDelete int64 `json:"wouldDelete"`
}

type Job struct {
	ID             id.ID
	Key            string
	Author         id.ID
	Name           string
	Size           int64
	Hash           []byte
	Chunks         int
	Status         Status
	Options        Options
	Progress       Progress
	Result         Result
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

type RowError struct {
	Seq     int    `json:"seq"`
	Line    int    `json:"line"`
	Column  string `json:"column"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type Field struct {
	Column    string                `json:"column"`
	Label     string                `json:"label"`
	Type      information.FieldType `json:"type"`
	Dimension bool                  `json:"dimension"`
	Required  bool                  `json:"required"`
	RefKey    string                `json:"refKey,omitempty"`
	RefTable  string                `json:"refTable,omitempty"`
	Currency  string                `json:"currency,omitempty"`
}

// Register is an importable register as the user sees it.
type Register struct {
	Key         string                  `json:"key"`
	Label       string                  `json:"label"`
	Periodicity information.Periodicity `json:"periodicity"`
}

type Fields struct {
	Periodicity information.Periodicity `json:"periodicity"`
	Columns     []Field                 `json:"columns"`
}

type Preview struct {
	Headers []string          `json:"headers"`
	Mapping map[string]string `json:"mapping"`
	Rows    [][]string        `json:"rows"`
}

// File is a sequential reader already positioned after its header.
type File interface {
	Header() []string
	Next() (line int, cells []string, err error)
	Close() error
}

type OpenFile func(ctx context.Context, name string, source io.Reader) (File, error)

// OpenUpload may reopen the immutable parts after inspecting the first stream.
type OpenUpload func(ctx context.Context, name string, source io.Reader, reopen func() (io.Reader, error)) (File, error)

type CatalogLookup func(key string) (table string, ok bool)

type Transaction func(context.Context, func(context.Context) error) error

type Jobs interface {
	Create(context.Context, Job) error
	Get(ctx context.Context, uid id.ID, lock bool) (Job, error)
	List(ctx context.Context, key string, offset, limit uint64) ([]Job, error)
	Errors(ctx context.Context, uid id.ID, after, limit int) ([]RowError, error)
	Put(ctx context.Context, uid id.ID, n int, hash, data []byte) error
	HasAllChunks(context.Context, Job) (bool, error)
	Chunk(ctx context.Context, uid id.ID, n int) ([]byte, error)
	Start(context.Context, Job) error
	Cancel(context.Context, Job) error
}

type Attempts interface {
	Claim(context.Context) (Job, bool, error)
	Renew(context.Context, Job) (Status, error)
	Publish(context.Context, Job, Progress) (bool, error)
	Finish(context.Context, Job, Outcome) (bool, error)
	Cleanup(context.Context) error
	Ready(context.Context) error
}

type Outcome struct {
	Status      Status
	Progress    Progress
	Result      Result
	Errors      []RowError
	Code        string
	Message     string
	Interrupted bool
	Backoff     bool
	Shutdown    bool
}

type Plan struct {
	Schema  *information.Schema
	Fields  []Field
	Mode    string
	Scope   map[string]string
	Period  time.Time
	Mapping map[string]string
}

type Row struct {
	Line   int
	Values []any
}

// Stage lives inside one transaction and returns a bounded error sample.
type Stage interface {
	Copy(context.Context, []Row, []RowError) error
	Resolve(context.Context, func() error) error
	Check(context.Context) error
	Errors(ctx context.Context, filePositions []int) (int64, []RowError, error)
	Forecast(context.Context) (Result, error)
	Lock(context.Context) error
	Recheck(context.Context, func() error) error
	Apply(context.Context, int, func(int64) error) (Result, error)
}

type OpenStage func(context.Context, Plan) (Stage, error)
