package price_type

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

type saveWriter struct {
	calls       []string
	currency    id.ID
	withoutVAT  bool
	found, used bool
	lockErr     error
	locked      id.ID
	cleared     [2]id.ID
	reference   id.ID
}

func (r *saveWriter) Get(context.Context, id.ID) (Info, error) {
	return Info{}, errors.New("unexpected lookup")
}
func (r *saveWriter) HasSettings(context.Context, id.ID) (bool, error) { return r.used, nil }

func (r *saveWriter) LockWrites(context.Context) error {
	r.calls = append(r.calls, "LockWrites")
	return r.lockErr
}

func (r *saveWriter) Lock(_ context.Context, priceType id.ID) (Info, bool, error) {
	r.calls = append(r.calls, "Lock")
	r.locked = priceType
	return Info{CurrencyID: r.currency, WithoutVAT: r.withoutVAT}, r.found, nil
}

func (r *saveWriter) Referenced(_ context.Context, priceType id.ID) (bool, error) {
	r.calls = append(r.calls, "Referenced")
	r.reference = priceType
	return r.used, nil
}

func (r *saveWriter) ClearMain(_ context.Context, currency, except id.ID) error {
	r.calls = append(r.calls, "ClearMain")
	r.cleared = [2]id.ID{currency, except}
	return nil
}

func TestBeforeSave(t *testing.T) {
	currency, other := id.New(), id.New()
	tests := []struct {
		name                 string
		giveStored           id.ID
		giveMain, giveMarked bool
		giveUsed             bool
		want                 []string
		wantMain             bool
		wantCode             string
	}{
		{name: "new_main_locks_catalog_first", giveMain: true, want: []string{"LockWrites", "Lock", "ClearMain"}, wantMain: true},
		{name: "main_keeps_currency", giveStored: currency, giveMain: true,
			want: []string{"LockWrites", "Lock", "ClearMain"}, wantMain: true},
		{name: "used_currency_locked", giveStored: other, giveMain: true, giveUsed: true,
			want: []string{"LockWrites", "Lock", "Referenced"}, wantMain: true, wantCode: CodeCurrencyLocked},
		{name: "main_moves_currency", giveStored: other, giveMain: true,
			want: []string{"LockWrites", "Lock", "Referenced", "ClearMain"}, wantMain: true},
		{name: "unused_currency_can_change", giveStored: other, want: []string{"LockWrites", "Lock", "Referenced"}},
		{name: "non_main_leaves_main_unchanged", giveStored: currency, want: []string{"LockWrites", "Lock"}},
		{name: "marked_cannot_be_main", giveStored: currency, giveMain: true, giveMarked: true, want: []string{"LockWrites", "Lock"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := &PriceType{Catalog: entity.NewCatalog("PT", "Розничная"), CurrencyID: currency, IsMain: tt.giveMain}
			e.DeletionMark = tt.giveMarked
			r := &saveWriter{currency: tt.giveStored, found: !id.IsNil(tt.giveStored), used: tt.giveUsed}
			err := BeforeSave(r)(t.Context(), e)
			if tt.wantCode == "" {
				require.NoError(t, err)
			} else {
				appErr, ok := apperror.AsAppError(err)
				require.True(t, ok)
				require.Equal(t, tt.wantCode, appErr.Code)
				require.Equal(t, 422, apperror.GetHTTPStatus(err))
			}
			require.Equal(t, tt.want, r.calls)
			require.Equal(t, tt.wantMain, e.IsMain)
			require.Equal(t, e.ID, r.locked)
			if tt.wantMain && tt.wantCode == "" {
				require.Equal(t, [2]id.ID{currency, e.ID}, r.cleared)
			} else {
				require.Zero(t, r.cleared)
			}
			if r.found && tt.giveStored != currency {
				require.Equal(t, e.ID, r.reference)
			}
		})
	}
	t.Run("catalog_lock_failure_stops_the_write", func(t *testing.T) {
		lockErr := errors.New("catalog lock failed")
		r := &saveWriter{lockErr: lockErr}
		e := &PriceType{Catalog: entity.NewCatalog("PT", "Основная"), CurrencyID: currency, IsMain: true}
		require.ErrorIs(t, BeforeSave(r)(t.Context(), e), lockErr)
		require.Equal(t, []string{"LockWrites"}, r.calls)
	})
	t.Run("used_prices_keep_their_VAT", func(t *testing.T) {
		r := &saveWriter{currency: currency, withoutVAT: true, found: true, used: true}
		err := BeforeSave(r)(t.Context(), &PriceType{Catalog: entity.NewCatalog("PT", "Оптовая"), CurrencyID: currency})
		appErr, ok := apperror.AsAppError(err)
		require.True(t, ok)
		require.Equal(t, CodeVATLocked, appErr.Code)
		r.used = false
		require.NoError(t, BeforeSave(r)(t.Context(), &PriceType{Catalog: entity.NewCatalog("PT", "Оптовая"), CurrencyID: currency}))
	})
	t.Run("zero_currency", func(t *testing.T) {
		e := PriceType{Catalog: entity.NewCatalog("PT", "Розничная"), CurrencyID: id.Nil()}
		require.Equal(t, 400, apperror.GetHTTPStatus(e.Validate(t.Context())))
	})
}
