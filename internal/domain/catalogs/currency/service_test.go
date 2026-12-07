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
	found    *Currency
	findErr  error
	clearErr error
}

func (r *lockingRepo) LockWrites(context.Context) error {
	r.calls = append(r.calls, "LockWrites")
	return r.lockErr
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
		name      string
		repo      lockingRepo
		iso       *string
		base      bool
		wantCalls []string
		wantErr   error
		wantCode  string
	}{
		{name: "base", iso: &iso, base: true, wantCalls: []string{"LockWrites", "FindByISOCode", "ClearBase"}},
		{name: "not_base", iso: &iso, wantCalls: []string{"LockWrites", "FindByISOCode"}},
		{name: "no_iso_code", base: true, wantCalls: []string{"LockWrites", "ClearBase"}},
		{name: "lock_fails", repo: lockingRepo{lockErr: dbErr}, iso: &iso, base: true,
			wantCalls: []string{"LockWrites"}, wantErr: dbErr},
		{name: "iso_check_fails", repo: lockingRepo{findErr: dbErr}, iso: &iso, base: true,
			wantCalls: []string{"LockWrites", "FindByISOCode"}, wantErr: dbErr},
		{name: "iso_taken", repo: lockingRepo{found: other}, iso: &iso, base: true,
			wantCalls: []string{"LockWrites", "FindByISOCode"}, wantCode: apperror.CodeConflict},
	}
	for _, tt := range tests {
		for hook, run := range map[string]func(*Service, context.Context, *Currency) error{
			"create": (*Service).prepareForCreate,
			"update": (*Service).prepareForUpdate,
		} {
			t.Run(tt.name+"/"+hook, func(t *testing.T) {
				repo := tt.repo
				s := &Service{repo: &repo}
				curr := &Currency{Catalog: entity.NewCatalog("", "Доллар"), ISOCode: tt.iso, IsBase: tt.base}
				curr.ID = id.New()
				err := run(s, t.Context(), curr)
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
				require.Equal(t, tt.wantCalls, repo.calls)
			})
		}
	}
}
