package domain

import (
	"context"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/core/tx"
)

// runDocumentMutation gives Before and Transaction hooks the same rollback
// boundary, including when a caller catches an error inside an outer command.
func runDocumentMutation(ctx context.Context, manager func(context.Context) (tx.Manager, error), fn func(context.Context) error) error {
	if err := security.GetDataScope(ctx).CanMutate(); err != nil {
		return err
	}
	txm, err := manager(ctx)
	if err != nil {
		return apperror.NewInternal(err).WithDetail("missing", "tx_manager")
	}
	if nested, ok := txm.(tx.SavepointManager); ok {
		return nested.RunInSavepoint(ctx, fn)
	}
	return txm.RunInTransaction(ctx, fn)
}
