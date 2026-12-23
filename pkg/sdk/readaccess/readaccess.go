// Package readaccess projects records through the read policy of the
// request's security profile.
package readaccess

import (
	"context"

	core "github.com/alex-bogatiuk/metapus/internal/application/readaccess"
)

type (
	Definition = core.Definition
	Field      = core.Field
	Projection = core.Projection
	Query      = core.Query
	Record     = core.Record
	Service    = core.Service
)

func FromContext(ctx context.Context) (*core.Service, bool) { return core.FromContext(ctx) }
