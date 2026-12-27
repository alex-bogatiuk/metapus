package compiler

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
)

type storedOptions map[string]bool

func (s storedOptions) Stored(context.Context) (map[string]bool, error)     { return s, nil }
func (s storedOptions) StoredHeld(context.Context) (map[string]bool, error) { return s, nil }
func (storedOptions) WithWriteLock(context.Context, func(context.Context) error) error {
	return nil
}
func (storedOptions) Set(context.Context, string, bool, *id.ID) error { return nil }

// A disabled option takes an optional source and the fields it feeds out of
// the report. A source that is not optional stays, and the report refuses.
func TestOptionalSourceOfADisabledOption(t *testing.T) {
	t.Parallel()

	for _, enabled := range []bool{false, true} {
		for _, optional := range []bool{false, true} {
			_, dataset := combinedFixture()
			ds := dataset()
			ds.Sources[1].Optional = optional
			ds.ImplicitAccess = []schema.FieldAccess{{Entity: "wanted", Fields: []string{"lot"}}, {Entity: "held", Fields: []string{"lot"}}}
			ds.FindField("lot").Access = []schema.FieldAccess{{Entity: "wanted", Fields: []string{"lot"}}}
			ds.FindField("want").Access = []schema.FieldAccess{{Entity: "wanted", Fields: []string{"quantity"}}}
			ds.FindField("lack").Access = []schema.FieldAccess{{Entity: "wanted", Fields: []string{"quantity"}}, {Entity: "held", Fields: []string{"quantity"}}}

			service := options.NewService([]options.Declared{{Option: options.NewOption("shelves", "Shelves"), Layer: options.LayerBase}}, storedOptions{"shelves": enabled}, nil)
			ctx, err := options.NewFields(service, []options.Field{{Entity: "held", Option: "shelves"}}).Bind(t.Context())
			require.NoError(t, err)

			left := withoutDisabled(ctx, ds)
			if enabled || !optional {
				require.Same(t, ds, left)
				continue
			}
			require.Len(t, left.Sources, 1)
			require.Equal(t, "wanted", left.Sources[0].Entity)
			require.Len(t, left.ImplicitAccess, 1)
			require.NotNil(t, left.FindField("want"))
			require.Nil(t, left.FindField("lack"))
			require.Len(t, ds.Sources, 2, "the registered dataset is shared and stays whole")
			require.NotNil(t, ds.FindField("lack"))
		}
	}
}
