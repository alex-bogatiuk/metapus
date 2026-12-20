package registry

import "github.com/alex-bogatiuk/metapus/internal/application/processing"

// Processing declares a scenario with typed parameters and one or more commands.
type Processing[P any] = processing.Definition[P]
