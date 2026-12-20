package postgres

import (
	"github.com/alex-bogatiuk/metapus/internal/application/operation"
	"github.com/alex-bogatiuk/metapus/internal/application/tempfile"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/operation_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/tempfile_repo"
)

// NewOperationQueue binds a typed executor to durable tenant operations.
func NewOperationQueue[P, R any](def operation.Definition[P, R]) *operation.Queue[P, R] {
	return operation_repo.NewQueue(def)
}

// NewTemporaryFiles resolves the tenant and owner from each call's context.
func NewTemporaryFiles() *tempfile.Service { return tempfile.New(tempfile_repo.Store{}) }
