package item_series_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item_series"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

func TestItemSeriesValidateBatchNumber(t *testing.T) {
	t.Parallel()
	owner := id.New()
	tests := []struct {
		name      string
		give      string
		wantBatch string
		wantErr   string
	}{
		{
			name:      "empty batch number is allowed",
			give:      "",
			wantBatch: "",
		},
		{
			name:      "batch number is trimmed",
			give:      "  LOT-2026-10-A  ",
			wantBatch: "LOT-2026-10-A",
		},
		{
			name:      "100 Cyrillic runes are accepted",
			give:      strings.Repeat("П", 100),
			wantBatch: strings.Repeat("П", 100),
		},
		{
			name:    "more than 100 runes rejected",
			give:    strings.Repeat("П", 101),
			wantErr: "Номер партии не может быть длиннее 100 символов",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := &item_series.ItemSeries{
				Catalog:     entity.Catalog{Name: "Партия октября"},
				Owned:       entity.Owned{OwnerID: owner},
				BatchNumber: tt.give,
			}
			err := s.Validate(context.Background())
			if tt.wantErr != "" {
				require.Error(t, err)
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.wantBatch, s.BatchNumber)
		})
	}
}
