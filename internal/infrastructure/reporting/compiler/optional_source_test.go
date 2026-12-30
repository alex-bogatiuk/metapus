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

// A disabled field option removes only its column from ImplicitAccess and
// FieldMeasure.Access so combined reports still aggregate across visible
// dimensions, while leaving FieldDimension.Access intact so direct access to
// the disabled dimension is still denied.
func TestDisabledOptionColumnStripsImplicitAndMeasureAccessOnly(t *testing.T) {
	t.Parallel()

	_, dataset := combinedFixture()
	ds := dataset()
	ds.ImplicitAccess = []schema.FieldAccess{
		{Entity: "wanted", Fields: []string{"lot", "characteristic_id"}},
		{Entity: "held", Fields: []string{"lot", "characteristic_id"}},
	}
	ds.Fields = append(ds.Fields, schema.Field{
		Name:   "characteristic_id",
		Kind:   schema.FieldDimension,
		Access: []schema.FieldAccess{{Entity: "wanted", Fields: []string{"characteristic_id"}}},
	})
	ds.FindField("want").Access = []schema.FieldAccess{{Entity: "wanted", Fields: []string{"quantity", "characteristic_id"}}}
	ds.FindField("lack").Access = []schema.FieldAccess{
		{Entity: "wanted", Fields: []string{"quantity", "characteristic_id"}},
		{Entity: "held", Fields: []string{"quantity", "characteristic_id"}},
	}

	service := options.NewService(
		[]options.Declared{{Option: options.NewOption("item_characteristics", "Chars"), Layer: options.LayerBase}},
		storedOptions{"item_characteristics": false},
		nil,
	)
	ctx, err := options.NewFields(service, []options.Field{
		{Entity: "wanted", Name: "characteristicId", Column: "characteristic_id", Option: "item_characteristics"},
		{Entity: "held", Name: "characteristicId", Column: "characteristic_id", Option: "item_characteristics"},
	}).Bind(t.Context())
	require.NoError(t, err)

	left := withoutDisabled(ctx, ds)
	require.NotSame(t, ds, left)
	require.Equal(t, []schema.FieldAccess{
		{Entity: "wanted", Fields: []string{"lot"}},
		{Entity: "held", Fields: []string{"lot"}},
	}, left.ImplicitAccess)
	require.Equal(t, []schema.FieldAccess{{Entity: "wanted", Fields: []string{"quantity"}}}, left.FindField("want").Access)
	require.Equal(t, []schema.FieldAccess{
		{Entity: "wanted", Fields: []string{"quantity"}},
		{Entity: "held", Fields: []string{"quantity"}},
	}, left.FindField("lack").Access)
	// Dimension keeps its access untouched so selecting/filtering by it is still denied.
	require.Equal(t, []schema.FieldAccess{{Entity: "wanted", Fields: []string{"characteristic_id"}}}, left.FindField("characteristic_id").Access)
	// Shared original dataset is untouched.
	require.Equal(t, []string{"lot", "characteristic_id"}, ds.ImplicitAccess[0].Fields)
}
