package price_type

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

type saveReader struct {
	Reader
	calls       []string
	currency    id.ID
	found, used bool
	// read is what Currency returns when it differs from the locked row.
	read      *id.ID
	locked    id.ID
	main      []id.ID
	cleared   [2]id.ID
	reference id.ID
}

func (r *saveReader) Currency(_ context.Context, priceType id.ID) (id.ID, bool, error) {
	r.calls = append(r.calls, "Currency")
	r.locked = priceType
	if r.read != nil {
		return *r.read, !id.IsNil(*r.read), nil
	}
	return r.currency, r.found, nil
}

func (r *saveReader) LockMain(_ context.Context, currency id.ID) error {
	r.calls = append(r.calls, "LockMain")
	r.main = append(r.main, currency)
	return nil
}

func (r *saveReader) Lock(_ context.Context, priceType id.ID) (id.ID, bool, error) {
	r.calls = append(r.calls, "Lock")
	r.locked = priceType
	return r.currency, r.found, nil
}

func (r *saveReader) Referenced(_ context.Context, priceType id.ID) (bool, error) {
	r.calls = append(r.calls, "Referenced")
	r.reference = priceType
	return r.used, nil
}

func (r *saveReader) ClearMain(_ context.Context, currency, except id.ID) error {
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
		{name: "main_locks_currency_first", giveMain: true, want: []string{"Currency", "LockMain", "Lock", "ClearMain"}, wantMain: true},
		{name: "main_keeps_currency", giveStored: currency, giveMain: true,
			want: []string{"Currency", "LockMain", "Lock", "ClearMain"}, wantMain: true},
		{name: "used_currency_locked", giveStored: other, giveMain: true, giveUsed: true,
			want: []string{"Currency", "LockMain", "LockMain", "Lock", "Referenced"}, wantMain: true, wantCode: CodeCurrencyLocked},
		{name: "main_moves_currency", giveStored: other, giveMain: true,
			want: []string{"Currency", "LockMain", "LockMain", "Lock", "Referenced", "ClearMain"}, wantMain: true},
		{name: "unused_currency_can_change", giveStored: other, want: []string{"Lock", "Referenced"}},
		{name: "non_main_leaves_main_unchanged", giveStored: currency, want: []string{"Lock"}},
		{name: "marked_cannot_be_main", giveStored: currency, giveMain: true, giveMarked: true, want: []string{"Lock"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := &PriceType{Catalog: entity.NewCatalog("PT", "Розничная"), CurrencyID: currency, IsMain: tt.giveMain}
			e.DeletionMark = tt.giveMarked
			r := &saveReader{currency: tt.giveStored, found: !id.IsNil(tt.giveStored), used: tt.giveUsed}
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
			if tt.wantMain {
				// Both currencies of a move, in byte order, so two mains that
				// swap currencies lock them alike.
				want := []id.ID{currency}
				if r.found && tt.giveStored != currency {
					want = append(want, tt.giveStored)
					if bytes.Compare(tt.giveStored[:], currency[:]) < 0 {
						want = []id.ID{tt.giveStored, currency}
					}
				}
				require.Equal(t, want, r.main)
			} else {
				require.Empty(t, r.main)
			}
			if tt.wantMain && tt.wantCode == "" {
				require.Equal(t, [2]id.ID{currency, e.ID}, r.cleared)
			}
			if r.found && tt.giveStored != currency {
				require.Equal(t, e.ID, r.reference)
			}
		})
	}
	t.Run("swapping_mains_lock_currencies_alike", func(t *testing.T) {
		low, high := id.New(), id.New()
		if bytes.Compare(low[:], high[:]) > 0 {
			low, high = high, low
		}
		var order [][]id.ID
		for _, move := range [][2]id.ID{{low, high}, {high, low}} {
			e := &PriceType{Catalog: entity.NewCatalog("PT", "Основная"), CurrencyID: move[1], IsMain: true}
			r := &saveReader{currency: move[0], found: true}
			require.NoError(t, BeforeSave(r)(t.Context(), e))
			order = append(order, r.main)
		}
		require.Equal(t, [][]id.ID{{low, high}, {low, high}}, order)
	})
	t.Run("currency_changed_before_row_lock", func(t *testing.T) {
		e := &PriceType{Catalog: entity.NewCatalog("PT", "Основная"), CurrencyID: currency, IsMain: true}
		r := &saveReader{currency: other, found: true, read: &currency}
		err := BeforeSave(r)(t.Context(), e)
		require.Equal(t, 409, apperror.GetHTTPStatus(err))
		require.Equal(t, []string{"Currency", "LockMain", "Lock"}, r.calls)
	})
	t.Run("zero_currency", func(t *testing.T) {
		e := PriceType{Catalog: entity.NewCatalog("PT", "Розничная"), CurrencyID: id.Nil()}
		require.Equal(t, 400, apperror.GetHTTPStatus(e.Validate(t.Context())))
	})
}
