package operation

import (
	"context"
	"io"
	"strings"

	"github.com/alex-bogatiuk/metapus/internal/application/command"
	"github.com/alex-bogatiuk/metapus/internal/application/tempfile"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
)

type Mode string

const (
	Atomic   Mode = "atomic"
	Batched  Mode = "batched"
	External Mode = "external"
)

type Action string

const (
	Start   Action = "start"
	Inspect Action = "inspect"
	Cancel  Action = "cancel"
)

// Definition binds a stable operation kind to a typed executor. Authorize is
// checked both on submission and under fresh author permissions on each attempt.
type Definition[P, R any] struct {
	Kind      string
	Mode      Mode
	Authorize func(context.Context, Action, string) error
	Execute   func(context.Context, Run[P]) (R, error)
	// KeepFile returns the file to its author when the operation ends, so that
	// another one can use it; without it the file is deleted.
	KeepFile bool
	// Terminal runs in the transaction recording the final state. DB writes only.
	Terminal func(context.Context, State[R]) error
}

// Request.Key serializes related jobs within a kind. FileID may be zero.
type Request[P any] struct {
	Key     string
	Options P
	FileID  id.ID
}

type State[R any] struct {
	ID           id.ID
	Author       id.ID
	Key          string
	Status       Status
	Progress     Progress
	Checkpoint   int64
	Result       R
	ErrorCode    string
	ErrorMessage string
	// FileName and FileSize describe the file the operation reads, if any.
	FileName string
	FileSize int64
	// CancelledBy is the user who requested the cancellation, if any.
	CancelledBy *id.ID
}

func (j Job[P, R]) State() State[R] {
	return State[R]{ID: j.ID, Author: j.Author, Key: j.Key, Status: j.Status, Progress: j.Progress,
		Checkpoint: j.Checkpoint, Result: j.Result, ErrorCode: j.ErrorCode, ErrorMessage: j.ErrorMessage,
		FileName: j.Name, FileSize: j.Size, CancelledBy: j.CancelledBy}
}

// Run is valid only during Execute. In batched mode CommitBatch writes a
// resume position atomically with work, together with the counters and errors
// that work reported; they are dropped if the batch rolls back. External calls
// must deduplicate by ID.
type Run[P any] struct {
	ID         id.ID
	Key        string
	Options    P
	Checkpoint int64
	File       io.Reader
	Advance    func(func(*Progress))
	// Report records errors of single objects without failing the operation and
	// adds them to Progress.ErrorCount. Supply only public diagnostics.
	Report      func(...RowError)
	CommitBatch func(context.Context, int64, func(context.Context) error) error
}

type Repository[P, R any] interface {
	Attempts[P, R]
	tempfile.Repository
	Commands() *command.Executor
	// Enqueue stores a new job at the end of its queue and takes over its file.
	Enqueue(context.Context, Job[P, R]) error
	Get(context.Context, id.ID, bool) (Job[P, R], error)
	Cancel(ctx context.Context, job Job[P, R], by id.ID) error
	Errors(context.Context, id.ID, int, int) ([]RowError, error)
}

type Queue[P, R any] struct {
	definition Definition[P, R]
	repo       Repository[P, R]
	principal  func(context.Context, id.ID) (context.Context, error)
}

func NewQueue[P, R any](def Definition[P, R], repo Repository[P, R], principal func(context.Context, id.ID) (context.Context, error)) *Queue[P, R] {
	if strings.TrimSpace(def.Kind) == "" || len(def.Kind) > 160 || def.Authorize == nil || def.Execute == nil || principal == nil ||
		(def.Mode != Atomic && def.Mode != Batched && def.Mode != External) {
		panic("invalid operation definition")
	}
	return &Queue[P, R]{definition: def, repo: repo, principal: principal}
}

// Enqueue transfers ownership of an optional temporary file to the operation.
// Only atomic jobs consume a file directly: verify its hash before committing.
func (q *Queue[P, R]) Enqueue(ctx context.Context, key string, request Request[P]) (id.ID, error) {
	author, err := tempfile.Owner(ctx)
	if err != nil {
		return id.ID{}, err
	}
	if strings.TrimSpace(request.Key) == "" {
		return id.ID{}, apperror.NewValidation("Нужен ключ очереди")
	}
	if err := q.definition.Authorize(ctx, Start, request.Key); err != nil {
		return id.ID{}, err
	}
	return Submit(ctx, q.repo.Commands(), author, "sdk."+q.definition.Kind, key, request, func(tx context.Context) (id.ID, error) {
		job := Job[P, R]{ID: id.New(), Author: author, Key: request.Key, Options: request.Options}
		if !id.IsNil(request.FileID) {
			if q.definition.Mode != Atomic {
				return id.ID{}, apperror.NewValidation("Для чтения файла нужна атомарная операция")
			}
			file, err := q.repo.LockOwned(tx, request.FileID, author)
			if err != nil {
				return id.ID{}, err
			}
			ok, err := q.repo.HasAllChunks(tx, file)
			if err != nil {
				return id.ID{}, err
			}
			if !ok {
				return id.ID{}, apperror.NewValidation("Загружены не все части файла")
			}
			job.File = file
		}
		return job.ID, q.repo.Enqueue(tx, job)
	})
}

// accessible loads a job for its author or an administrator, who must be able to
// release a queue that someone else's job holds.
func (q *Queue[P, R]) accessible(ctx context.Context, uid id.ID, action Action) (Job[P, R], error) {
	user, err := tempfile.Owner(ctx)
	if err != nil {
		return Job[P, R]{}, err
	}
	job, err := q.repo.Get(ctx, uid, action == Cancel)
	if err != nil {
		return Job[P, R]{}, err
	}
	if user != job.Author && !appctx.GetUser(ctx).IsAdmin {
		return Job[P, R]{}, apperror.NewNotFound("operation", uid)
	}
	return job, q.definition.Authorize(ctx, action, job.Key)
}

func (q *Queue[P, R]) Get(ctx context.Context, uid id.ID) (State[R], error) {
	job, err := q.accessible(ctx, uid, Inspect)
	if err != nil {
		return State[R]{}, err
	}
	return job.State(), nil
}

// Options returns what the operation was submitted with.
func (q *Queue[P, R]) Options(ctx context.Context, uid id.ID) (P, error) {
	job, err := q.accessible(ctx, uid, Inspect)
	if err != nil {
		var zero P
		return zero, err
	}
	return job.Options, nil
}

// Errors pages through the safe error sample for a failed operation.
func (q *Queue[P, R]) Errors(ctx context.Context, uid id.ID, after, limit int) ([]RowError, error) {
	if after < 0 || limit < 1 || limit > 1000 {
		return nil, apperror.NewValidation("Неверные границы страницы ошибок")
	}
	if _, err := q.accessible(ctx, uid, Inspect); err != nil {
		return nil, err
	}
	return q.repo.Errors(ctx, uid, after, limit)
}

func (q *Queue[P, R]) Cancel(ctx context.Context, uid id.ID) error {
	return tenant.ContextTxManager{}.RunInTransaction(ctx, func(tx context.Context) error {
		user, err := tempfile.Owner(tx)
		if err != nil {
			return err
		}
		job, err := q.accessible(tx, uid, Cancel)
		if err != nil {
			return err
		}
		if job.Status != Queued && job.Status != Running {
			return apperror.NewConflict("Операцию уже нельзя отменить")
		}
		return q.repo.Cancel(tx, job, user)
	})
}

// Worker executes the queue. Run and RunOne use it as it is; a test of the
// attempts' life cycle replaces its clock, ticks or storage.
func (q *Queue[P, R]) Worker() *Worker[P, R] {
	return &Worker[P, R]{Attempts: q.repo, Transaction: tenant.ContextTxManager{}.RunInTransaction,
		Execute: q.execute}
}

func (q *Queue[P, R]) Run(ctx context.Context, ready func(bool)) error {
	return q.Worker().Run(ctx, ready)
}

func (q *Queue[P, R]) RunOne(ctx context.Context) (bool, error) { return q.Worker().RunOne(ctx) }

func (q *Queue[P, R]) execute(ctx context.Context, job Job[P, R], p *Attempt[P, R]) error {
	principal, err := q.principal(ctx, job.Author)
	if err != nil {
		return err
	}
	if err := q.definition.Authorize(principal, Start, job.Key); err != nil {
		return err
	}
	run := Run[P]{ID: job.ID, Key: job.Key, Options: job.Options, Checkpoint: job.Checkpoint, Advance: p.Advance, Report: p.Report}
	if q.definition.Mode == Batched {
		run.CommitBatch = p.CommitBatch
	}
	var result R
	execute := func(ctx context.Context) error {
		var err error
		result, err = q.definition.Execute(ctx, run)
		return err
	}
	if q.definition.Mode != Atomic {
		if err := execute(principal); err != nil {
			return err
		}
	}
	return tenant.ContextTxManager{}.RunInTransaction(principal, func(tx context.Context) error {
		if q.definition.Mode == Atomic && !id.IsNil(job.FileID) {
			if err := tempfile.ReadVerified(tx, q.repo, job.File, func(reader io.Reader) error {
				run.File = p.metered(reader)
				return execute(tx)
			}); err != nil {
				return err
			}
		} else if q.definition.Mode == Atomic {
			if err := execute(tx); err != nil {
				return err
			}
		}
		return p.Complete(tx, result)
	})
}
