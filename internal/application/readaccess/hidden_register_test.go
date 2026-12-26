package readaccess

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
)

type storedOptions map[string]bool

func (s storedOptions) Stored(context.Context) (map[string]bool, error)     { return s, nil }
func (s storedOptions) StoredHeld(context.Context) (map[string]bool, error) { return s, nil }
func (storedOptions) WithWriteLock(context.Context, func(context.Context) error) error {
	return nil
}
func (storedOptions) Set(context.Context, string, bool, *id.ID) error { return nil }

// A register of a disabled option is read by nobody, an administrator included.
func TestRequireRefusesRegisterOfDisabledOption(t *testing.T) {
	t.Parallel()

	declared := []options.Declared{{Option: options.NewOption("bins", "Bins"), Layer: options.LayerBase}}
	bindings := []options.Field{{Entity: "bin_stock", Option: "bins"}}
	reads := New(movementRegistry{}, nil, nil)
	for _, enabled := range []bool{false, true} {
		fields := options.NewFields(options.NewService(declared, storedOptions{"bins": enabled}, nil), bindings)
		ctx, err := fields.Bind(appctx.WithUser(t.Context(), &appctx.UserContext{IsAdmin: true}))
		require.NoError(t, err)

		_, err = reads.Require(ctx, "bin_stock")
		require.Equal(t, !enabled, apperror.IsForbidden(err), "%v", err)
		_, err = reads.Require(ctx, "stock")
		require.NoError(t, err)
	}
}
