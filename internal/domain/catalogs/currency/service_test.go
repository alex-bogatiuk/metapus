package currency

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

// lockingRepo records the calls of the write hooks.
type lockingRepo struct {
	Repository
	calls    []string
	lockErr  error
	stored   *Currency
	getErr   error
	found    *Currency
	findErr  error
	clearErr error
}

func (r *lockingRepo) LockWrites(context.Context) error {
	r.calls = append(r.calls, "LockWrites")
	return r.lockErr
}

func (r *lockingRepo) GetByID(_ context.Context, uid id.ID) (*Currency, error) {
	r.calls = append(r.calls, "GetByID")
	if r.getErr != nil {
		return nil, r.getErr
	}
	if r.stored != nil {
		return r.stored, nil
	}
	stored := &Currency{Catalog: entity.NewCatalog("USD", "Доллар"), DecimalPlaces: 2}
	stored.ID = uid
	return stored, nil
}

func (r *lockingRepo) FindByISOCode(_ context.Context, isoCode string) (*Currency, error) {
	r.calls = append(r.calls, "FindByISOCode")
	if r.findErr != nil {
		return nil, r.findErr
	}
	if r.found == nil {
		return nil, apperror.NewNotFound("currency", isoCode)
	}
	return r.found, nil
}

func (r *lockingRepo) ClearBase(context.Context) error {
	r.calls = append(r.calls, "ClearBase")
	return r.clearErr
}

// Both write hooks lock the catalog before reading other currencies and
// clearing the base flag, and pass database errors of the ISO check on.
func TestCurrencyWriteHooksLockTheCatalogFirst(t *testing.T) {
	iso := "USD"
	other := &Currency{Catalog: entity.NewCatalog("EUR", "Евро")}
	dbErr := errors.New("canceling statement due to statement timeout")
	tests := []struct {
		name            string
		repo            lockingRepo
		iso             *string
		base            bool
		wantCreateCalls []string
		wantUpdateCalls []string
		wantErr         error
		wantCode        string
	}{
		{name: "base", iso: &iso, base: true,
			wantCreateCalls: []string{"LockWrites", "FindByISOCode", "ClearBase"},
			wantUpdateCalls: []string{"LockWrites", "GetByID", "FindByISOCode", "ClearBase"}},
		{name: "not_base", iso: &iso,
			wantCreateCalls: []string{"LockWrites", "FindByISOCode"},
			wantUpdateCalls: []string{"LockWrites", "GetByID", "FindByISOCode"}},
		{name: "no_iso_code", base: true,
			wantCreateCalls: []string{"LockWrites", "ClearBase"},
			wantUpdateCalls: []string{"LockWrites", "GetByID", "ClearBase"}},
		{name: "lock_fails", repo: lockingRepo{lockErr: dbErr}, iso: &iso, base: true,
			wantCreateCalls: []string{"LockWrites"},
			wantUpdateCalls: []string{"LockWrites"}, wantErr: dbErr},
		{name: "iso_check_fails", repo: lockingRepo{findErr: dbErr}, iso: &iso, base: true,
			wantCreateCalls: []string{"LockWrites", "FindByISOCode"},
			wantUpdateCalls: []string{"LockWrites", "GetByID", "FindByISOCode"}, wantErr: dbErr},
		{name: "iso_taken", repo: lockingRepo{found: other}, iso: &iso, base: true,
			wantCreateCalls: []string{"LockWrites", "FindByISOCode"},
			wantUpdateCalls: []string{"LockWrites", "GetByID", "FindByISOCode"}, wantCode: apperror.CodeConflict},
	}
	for _, tt := range tests {
		for hook, spec := range map[string]struct {
			run       func(*Service, context.Context, *Currency) error
			wantCalls []string
		}{
			"create": {(*Service).prepareForCreate, tt.wantCreateCalls},
			"update": {(*Service).prepareForUpdate, tt.wantUpdateCalls},
		} {
			t.Run(tt.name+"/"+hook, func(t *testing.T) {
				repo := tt.repo
				s := &Service{repo: &repo}
				curr := &Currency{Catalog: entity.NewCatalog("", "Доллар"), ISOCode: tt.iso, IsBase: tt.base, DecimalPlaces: 2}
				curr.ID = id.New()
				err := spec.run(s, t.Context(), curr)
				switch {
				case tt.wantErr != nil:
					require.ErrorIs(t, err, tt.wantErr)
				case tt.wantCode != "":
					appErr, ok := apperror.AsAppError(err)
					require.True(t, ok)
					require.Equal(t, tt.wantCode, appErr.Code)
				default:
					require.NoError(t, err)
				}
				require.Equal(t, spec.wantCalls, repo.calls)
			})
		}
	}
}

func TestCurrencyDecimalPlacesImmutableOnUpdate(t *testing.T) {
	iso := "KWD"
	uid := id.New()
	stored := &Currency{Catalog: entity.NewCatalog("KWD", "Кувейтский динар"), ISOCode: &iso, DecimalPlaces: 3}
	stored.ID = uid

	t.Run("rejects precision change", func(t *testing.T) {
		repo := &lockingRepo{stored: stored}
		s := &Service{repo: repo}
		updated := &Currency{Catalog: entity.NewCatalog("KWD", "Кувейтский динар"), ISOCode: &iso, DecimalPlaces: 2}
		updated.ID = uid

		err := s.prepareForUpdate(t.Context(), updated)
		appErr, ok := apperror.AsAppError(err)
		require.True(t, ok)
		require.Equal(t, apperror.CodeValidation, appErr.Code)
		require.Equal(t, "decimalPlaces", appErr.Details["field"])
		require.Equal(t, []string{"LockWrites", "GetByID"}, repo.calls)
	})

	t.Run("allows unchanged precision", func(t *testing.T) {
		repo := &lockingRepo{stored: stored}
		s := &Service{repo: repo}
		updated := &Currency{Catalog: entity.NewCatalog("KWD", "Кувейтский динар (обн.)"), ISOCode: &iso, DecimalPlaces: 3}
		updated.ID = uid

		require.NoError(t, s.prepareForUpdate(t.Context(), updated))
		require.Equal(t, []string{"LockWrites", "GetByID", "FindByISOCode"}, repo.calls)
	})
}
