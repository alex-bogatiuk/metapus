package extension_repo

import (
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

func TestWriteErrorForeignKeyViolation(t *testing.T) {
	t.Parallel()
	type fields struct {
		BrandID *id.ID `db:"brand_id" json:"brandId,omitempty"`
	}
	table := NewTable("item", "cat_items__shop", reflect.TypeFor[fields](), nil, reflect.TypeFor[fields]())
	tests := []struct {
		name string
		give error
		want map[string]any
	}{
		{
			name: "named constraint uses detail",
			give: &pgconn.PgError{Code: "23503", ConstraintName: "shop_brand", Detail: "Key (brand_id)=(missing) is not present in table."},
			want: map[string]any{"field": "brandId"},
		},
		{
			name: "default constraint without detail",
			give: &pgconn.PgError{Code: "23503", ConstraintName: "cat_items__shop_brand_id_fkey"},
			want: map[string]any{"field": "brandId"},
		},
		{
			name: "wrapped non-Postgres error",
			give: fmt.Errorf("driver: %w", errors.New("foreign key violation (SQLSTATE 23503)")),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := table.writeError(tt.give)
			require.ErrorIs(t, err, tt.give)
			appErr, ok := apperror.AsAppError(err)
			require.True(t, ok)
			require.Equal(t, "INVALID_REFERENCE", appErr.Code)
			require.Equal(t, tt.want, appErr.Details)
		})
	}
}

func TestNewTableRejectsTypedRefSearch(t *testing.T) {
	t.Parallel()
	type fields struct {
		Code string          `db:"code" json:"code"`
		Link entity.TypedRef `db:"link" json:"link" meta:"refs:item"`
	}

	require.NotPanics(t, func() {
		NewTable("item", "cat_items__shop", reflect.TypeFor[fields](), &Search{Column: "code"}, reflect.TypeFor[fields]())
	})

	for _, column := range []string{"link", "link_type", "link_id", "missing"} {
		t.Run(column, func(t *testing.T) {
			t.Parallel()
			require.Panics(t, func() {
				NewTable("item", "cat_items__shop", reflect.TypeFor[fields](), &Search{Column: column}, reflect.TypeFor[fields]())
			})
		})
	}
}
