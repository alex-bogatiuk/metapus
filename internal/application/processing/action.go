package processing

import (
	"context"
	"strings"

	"github.com/alex-bogatiuk/metapus/internal/application/command"
	"github.com/alex-bogatiuk/metapus/internal/application/operation"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
)

type Queue = operation.Queue[json.RawMessage, Result]

type prepared struct {
	recheck func(context.Context, Result) error
	input   json.RawMessage
	queue   string
	file    id.ID
	call    func(context.Context) (Result, error)
}

type currentAction struct{}
type actionScope struct {
	action  *Action
	running bool
}

// MayWrite confines writing a document to a live, authorized command
// transaction. Preview calls never acquire this capability.
func MayWrite(ctx context.Context, key, permission string) bool {
	scope, _ := ctx.Value(currentAction{}).(actionScope)
	return scope.running && Executing(ctx, key) && allowed(ctx, permission)
}

// Executing identifies a command after its authorization. A
// processing can read a document for a narrowly scoped output, such as a
// shop task, without also granting access to the document routes.
func Executing(ctx context.Context, key string) bool {
	scope, ok := ctx.Value(currentAction{}).(actionScope)
	return ok && scope.action.owner.Key == key && scope.action.Authorize(ctx) == nil
}

type Action struct {
	Info    CommandInfo
	owner   Summary
	prepare func(context.Context, json.RawMessage, bool) (prepared, error)
	execute func(context.Context, operation.Run[json.RawMessage]) (Result, error)
}

func (a *Action) Code() string        { return "processing." + a.owner.Key + "." + a.Info.Key }
func (a *Action) Processing() Summary { return a.owner }
func (a *Action) Background() bool    { return a.execute != nil }
func (a *Action) Authorize(ctx context.Context) error {
	if !allowed(ctx, a.owner.Permission) || (a.Info.Permission != "" && !allowed(ctx, a.Info.Permission)) {
		return denied()
	}
	return nil
}

// Operation is used for both submission and worker construction. The worker
// checks both permissions after 034 reloads the principal on each attempt.
func (a *Action) Operation(bind func(context.Context) (context.Context, error), outcomes Outcomes) operation.Definition[json.RawMessage, Result] {
	return operation.Definition[json.RawMessage, Result]{
		Kind: a.Code(), Mode: operation.Mode(a.Info.Mode), KeepFile: true,
		Authorize: func(ctx context.Context, _ operation.Action, _ string) error { return a.Authorize(ctx) },
		Execute: func(ctx context.Context, run operation.Run[json.RawMessage]) (Result, error) {
			bound, err := bind(ctx)
			if err != nil {
				return Result{}, err
			}
			return a.execute(bound, run)
		},
		Terminal: func(ctx context.Context, state operation.State[Result]) error { return outcomes.record(ctx, a, state) },
	}
}

func (a *Action) Preview(ctx context.Context, raw json.RawMessage) (Result, error) {
	if err := a.Authorize(ctx); err != nil {
		return Result{}, err
	}
	if !a.Info.Preview {
		return Result{}, apperror.NewNotFound("preview", a.Info.Key)
	}
	p, err := a.prepare(ctx, raw, true)
	if err != nil {
		return Result{}, err
	}
	return p.call(context.WithValue(ctx, currentAction{}, actionScope{action: a}))
}

type Response struct {
	JobID  *id.ID  `json:"jobId,omitzero"`
	Result *Result `json:"result,omitzero"`
}

func (a *Action) Invoke(ctx context.Context, raw json.RawMessage, key string, commands *command.Executor, queue *Queue) (Response, error) {
	if err := a.Authorize(ctx); err != nil {
		return Response{}, err
	}
	if a.Info.Mode == ModeView {
		return Response{}, apperror.NewNotFound("run", a.Info.Key)
	}
	if strings.TrimSpace(key) == "" || len(key) > 200 {
		return Response{}, apperror.NewValidation("Нужен корректный Idempotency-Key")
	}
	p, err := a.prepare(ctx, raw, false)
	if err != nil {
		return Response{}, err
	}
	if a.Background() {
		uid, err := queue.Enqueue(ctx, key, operation.Request[json.RawMessage]{Key: p.queue, Options: p.input, FileID: p.file})
		if err != nil {
			return Response{}, err
		}
		return Response{JobID: &uid}, nil
	}
	fingerprint, err := command.Fingerprint(p.input)
	if err != nil {
		return Response{}, err
	}
	execution, err := commands.Execute(ctx, command.Metadata{
		ScopeType: "user", ScopeID: appctx.GetUserID(ctx), Operation: a.Code(), IdempotencyKey: key, RequestFingerprint: fingerprint,
	}, func(tx context.Context) (command.Result, error) {
		result, err := p.call(context.WithValue(tx, currentAction{}, actionScope{action: a, running: true}))
		if err != nil {
			return command.Result{}, err
		}
		data, err := json.Marshal(result)
		return command.Result{Outcome: "completed", Payload: data}, err
	})
	if err != nil {
		return Response{}, command.ClientError(key, err)
	}
	var result Result
	if err := json.Unmarshal(execution.Result.Payload, &result); err != nil {
		return Response{}, err
	}
	if execution.Replayed && p.recheck != nil {
		if err := p.recheck(ctx, result); err != nil {
			return Response{}, err
		}
	}
	return Response{Result: &result}, nil
}

// JobView omits the principal and queue routing fields.
type Job struct {
	ID           id.ID              `json:"id"`
	Status       operation.Status   `json:"status"`
	Progress     operation.Progress `json:"progress"`
	Checkpoint   int64              `json:"checkpoint"`
	FileName     string             `json:"fileName"`
	FileSize     int64              `json:"fileSize"`
	Result       Result             `json:"result"`
	ErrorCode    string             `json:"errorCode"`
	ErrorMessage string             `json:"errorMessage"`
}

func JobView(s operation.State[Result]) Job {
	return Job{ID: s.ID, Status: s.Status, Progress: s.Progress, Checkpoint: s.Checkpoint, FileName: s.FileName, FileSize: s.FileSize,
		Result: s.Result, ErrorCode: s.ErrorCode, ErrorMessage: s.ErrorMessage}
}
