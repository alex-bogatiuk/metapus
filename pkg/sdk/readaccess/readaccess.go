// Package readaccess projects records through the read policy of the
// request's security profile.
package readaccess

import (
	"context"

	core "github.com/alex-bogatiuk/metapus/internal/application/readaccess"
)

type (
	SearchTarget = core.SearchTarget
	Definition   = core.Definition
	Field        = core.Field
	Projection   = core.Projection
	Query        = core.Query
	Record       = core.Record
	Service      = core.Service
)

// ReadableRecords returns those of records, read from the information register
// key by code, that the user may see; it is refused without the register's
// permission or when the user's profile hides one of columns.
func ReadableRecords[R any](ctx context.Context, s *Service, key string, records []R, columns ...string) ([]R, error) {
	return core.ReadableRecords(ctx, s, key, records, columns...)
}

func FromContext(ctx context.Context) (*core.Service, bool) { return core.FromContext(ctx) }
