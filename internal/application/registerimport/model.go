// Package registerimport owns the upload and execution lifecycle for information registers.
package registerimport

import (
	"context"
	"io"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/application/command"
	"github.com/alex-bogatiuk/metapus/internal/application/operation"
	"github.com/alex-bogatiuk/metapus/internal/application/tempfile"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/information"
)

const (
	Kind            = "register_import"
	ChunkSize       = tempfile.ChunkSize
	MaxFileSize     = tempfile.MaxSize
	MaxWorkbookSize = 100 << 20
	BatchSize       = 10_000
	LeaseDuration   = operation.LeaseDuration
	MaxErrors       = operation.MaxErrors
)

type Status = operation.Status

const (
	Uploading       = operation.Uploading
	Queued          = operation.Queued
	Running         = operation.Running
	CancelRequested = operation.CancelRequested
	Checked         = operation.Checked
	Completed       = operation.Completed
	Failed          = operation.Failed
	Cancelled       = operation.Cancelled
	Expired         = operation.Expired
)

const (
	Upsert  = "upsert"
	Replace = "replace"
)

var (
	ErrOwnership  = operation.ErrOwnership
	ErrWriterBusy = operation.ErrBusy
)

func Permission(key string) string { return "register:" + key + ":import" }

type Options struct {
	Mapping map[string]string `json:"mapping" binding:"required"`
	Mode    string            `json:"mode" binding:"required"`
	Scope   map[string]string `json:"scope,omitzero"`
	Period  string            `json:"period,omitzero"`
	DryRun  bool              `json:"dryRun,omitzero"`
}

type Progress = operation.Progress

type Result struct {
	Written     int64 `json:"written"`
	Deleted     int64 `json:"deleted"`
	WouldWrite  int64 `json:"wouldWrite"`
	WouldDelete int64 `json:"wouldDelete"`
}

type Job = operation.Job[Options, Result]
type RowError = operation.RowError

type Field struct {
	Column    string              `json:"column"`
	Label     string              `json:"label"`
	Type      registers.FieldType `json:"type"`
	Dimension bool                `json:"dimension"`
	Required  bool                `json:"required"`
	RefKey    string              `json:"refKey,omitempty"`
	RefTable  string              `json:"refTable,omitempty"`
	Currency  string              `json:"currency,omitempty"`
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

type Transaction = operation.Transaction

type Jobs interface {
	Commands() *command.Executor
	// Location is the tenant's time zone, in which a file's periods are.
	Location(ctx context.Context) (*time.Location, error)
	Create(context.Context, Job) error
	Get(ctx context.Context, uid id.ID, lock bool) (Job, error)
	List(ctx context.Context, key string, offset, limit uint64) ([]Job, error)
	Errors(ctx context.Context, uid id.ID, after, limit int) ([]RowError, error)
	tempfile.Store
	Start(context.Context, Job) error
	Cancel(ctx context.Context, job Job, by id.ID) error
}

type Attempts = operation.Attempts[Options, Result]
type Outcome = operation.Outcome[Result]

type Plan struct {
	Schema  *information.Schema
	Fields  []Field
	Mode    string
	Scope   map[string]string
	Period  time.Time
	Mapping map[string]string
	// Location is the time zone the periods of the file are read in.
	Location *time.Location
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
