package content

import (
	"context"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
)

// references are the records a document names, by their entity.
type references map[string]map[id.ID]bool

func (r references) add(key string, value *id.ID) {
	if value == nil || id.IsNil(*value) {
		return
	}
	if r[key] == nil {
		r[key] = map[id.ID]bool{}
	}
	r[key][*value] = true
}

// check refuses a document that names a record its author may not read.
func (r references) check(ctx context.Context, message string) error {
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return apperror.NewForbidden("Недоступны справочники автосервиса")
	}
	for key, ids := range r {
		values := make([]id.ID, 0, len(ids))
		for k := range ids {
			values = append(values, k)
		}
		rows, err := reads.ReadIDs(ctx, key, values)
		if err != nil {
			return err
		}
		if len(rows) != len(ids) {
			return apperror.NewValidation(message).WithDetail("entity", key)
		}
	}
	return nil
}
