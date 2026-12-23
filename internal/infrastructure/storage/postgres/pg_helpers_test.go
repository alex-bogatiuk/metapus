package postgres

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"
)

func TestUniqueViolationColumns(t *testing.T) {
	t.Parallel()
	columns := []string{"text", "code", "bic", "account_number", "owner_id"}
	for _, tt := range []struct {
		name, code, detail string
		want               []string
	}{
		{"one column", "23505", "Key (code)=(A)=(B) already exists.", []string{"code"}},
		{"expressions and casts", "23505", "Key (owner_id, COALESCE(bic, ''::text), account_number)=(1, , 2) already exists.", []string{"owner_id", "bic", "account_number"}},
		{"an expression alone", "23505", "Key (lower(code::text))=(a) already exists.", []string{"code"}},
		{"columns of another table", "23505", "Key (barcode, account)=(1, 2) already exists.", nil},
		{"values are not columns", "23505", "Key (barcode)=(code) already exists.", nil},
		{"no detail", "23505", "", nil},
		{"another violation", "23503", "Key (code)=(A) is not present in table.", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := fmt.Errorf("insert: %w", &pgconn.PgError{Code: tt.code, Detail: tt.detail})
			require.Equal(t, tt.want, UniqueViolationColumns(err, columns))
			require.Equal(t, len(tt.want) > 0 && tt.want[0] == "code", UniqueViolationOn(err, "code"))
		})
	}
	require.Nil(t, UniqueViolationColumns(errors.New("23505"), columns))
}
