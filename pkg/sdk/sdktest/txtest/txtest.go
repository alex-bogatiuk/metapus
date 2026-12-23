// Package txtest puts a transaction manager into the context of a test. It
// depends on no adapter, so tests of domain and application packages use it.
package txtest

import (
	"context"

	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/core/tx"
)

// WithTxManager stores the transaction manager in the context.
func WithTxManager(ctx context.Context, txm tx.Manager) context.Context {
	return tenant.WithTxManager(ctx, txm)
}

// MustGetTxManager returns the context's transaction manager or panics.
func MustGetTxManager(ctx context.Context) tx.Manager { return tenant.MustGetTxManager(ctx) }

// WithCommitScope opens the scope of tx.OnCommit callbacks of a transaction.
func WithCommitScope(ctx context.Context) (context.Context, *tx.CommitScope) {
	return tx.WithCommitScope(ctx)
}
