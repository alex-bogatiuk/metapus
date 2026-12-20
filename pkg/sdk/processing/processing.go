// Package processing provides commands for registry.Processing[P].
package processing

import core "github.com/alex-bogatiuk/metapus/internal/application/processing"

type Command[P any] = core.Command[P]
type Result = core.Result

// Output attaches a typed JSON payload to the user-facing result message.
func Output[T any](message string, data T) (Result, error) { return core.Output(message, data) }
