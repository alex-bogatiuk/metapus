// Package extensions is the composition root for client entity modules.
// Register each module here once; server and HTTP generation use the same list.
// Modules take the platform only from pkg/sdk, as configurations do.
package extensions

import "github.com/alex-bogatiuk/metapus/pkg/sdk/registry"

// Register adds the client modules to the application.
func Register(reg *registry.Registry) {
	// Example: vehicle.Register(reg)
}
