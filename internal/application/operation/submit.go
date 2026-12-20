package operation

import (
	"context"
	"errors"
	"strings"

	"github.com/alex-bogatiuk/metapus/internal/application/command"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

// Submit scopes a durable command to the initiating user. A replay returns the
// original operation ID without consuming the file or re-enqueueing work.
func Submit[P any](ctx context.Context, commands *command.Executor, author id.ID, kind, key string, request P, enqueue func(context.Context) (id.ID, error)) (id.ID, error) {
	if strings.TrimSpace(key) == "" || len(key) > 200 {
		return id.ID{}, apperror.NewValidation("Нужен ключ идемпотентности")
	}
	fingerprint, err := command.Fingerprint(request)
	if err != nil {
		return id.ID{}, err
	}
	execution, err := commands.Execute(ctx, command.Metadata{
		ScopeType: "user", ScopeID: author.String(), Operation: "operation." + kind,
		IdempotencyKey: key, RequestFingerprint: fingerprint,
	}, func(tx context.Context) (command.Result, error) {
		uid, err := enqueue(tx)
		if err != nil {
			return command.Result{}, err
		}
		return command.Result{Outcome: "queued", ResourceType: "operation", ResourceID: uid.String()}, nil
	})
	if errors.Is(err, command.ErrKeyReused) || errors.Is(err, command.ErrInProgress) {
		return id.ID{}, apperror.NewConflict("Ключ запуска уже используется")
	}
	if err != nil {
		return id.ID{}, err
	}
	return id.Parse(execution.Result.ResourceID)
}
