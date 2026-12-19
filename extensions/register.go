// Package extensions is the composition root for client entity modules.
// Register each module here once; server and HTTP generation use the same list.
package extensions

import (
	v1 "github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1"
)

func Register(reg *v1.FactoryRegistry) {
	// Example: vehicle.Register(reg)
}
