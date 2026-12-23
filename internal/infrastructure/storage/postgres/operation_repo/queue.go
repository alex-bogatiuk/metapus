package operation_repo

import (
	"github.com/alex-bogatiuk/metapus/internal/application/operation"
	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/auth_repo"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/security_repo"
)

// _sdkKind is the namespace of configuration-defined kinds.
const _sdkKind = "sdk."

// NewQueue reserves the sdk namespace for configuration-defined kinds.
func NewQueue[P, R any](def operation.Definition[P, R]) *operation.Queue[P, R] {
	jobs := &Jobs[P, R]{Kind: _sdkKind + def.Kind, KeepFile: def.KeepFile, Terminal: def.Terminal}
	loader := readaccess.NewPrincipalLoader(auth_repo.NewUserRepo(), security_repo.NewProfileRepo())
	return operation.NewQueue(def, jobs, loader.ContextFor)
}
