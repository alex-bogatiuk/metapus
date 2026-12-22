package postgres

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
)

func TestIsTransient(t *testing.T) {
	t.Parallel()
	for code, want := range map[string]bool{
		"40P01": true, "40001": true, "55P03": true, "57P01": true, "08006": true, "53300": true,
		"57014": false, "23505": false, "25P02": false, "42P01": false,
	} {
		err := fmt.Errorf("save: %w", &pgconn.PgError{Code: code})
		require.Equal(t, want, IsTransient(err), code)
		require.Equal(t, want, IsTransient(apperror.NewInternal(err)), code)
	}
	_, err := pgconn.Connect(t.Context(), "postgres://user@127.0.0.1:1/db?sslmode=disable&connect_timeout=1")
	require.Error(t, err)
	require.True(t, IsTransient(err))
	for _, err := range []error{nil, errors.New("other"), context.Canceled, context.DeadlineExceeded} {
		require.False(t, IsTransient(err))
	}
}
