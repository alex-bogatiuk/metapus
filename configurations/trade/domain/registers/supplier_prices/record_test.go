package supplier_prices

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func TestPriceSelection(t *testing.T) {
	t.Parallel()
	loc := time.FixedZone("local", 3*60*60)
	day := types.NewDate(2026, time.November, 3)
	supplier, product, rub, usd, eur := id.New(), id.New(), id.New(), id.New(), id.New()
	offer := func(currency id.ID) Record {
		r := Record{ItemID: product, Unit: "л", SupplierID: supplier, CurrencyID: currency, Price: 100, ValidUntil: day}
		r.Period = day.Start(loc).UTC()
		return r
	}
	tests := []struct {
		name      string
		give      []Record
		requested *id.ID
		unit      string
		want      id.ID
		invalid   bool
	}{
		{"exact", []Record{offer(usd), offer(eur), offer(rub)}, nil, "л", rub, false},
		{"explicit", []Record{offer(rub), offer(usd)}, &usd, "л", usd, false},
		{"other unit", []Record{offer(rub)}, nil, "шт.", id.Nil(), false},
		{"absent", []Record{offer(usd)}, &eur, "л", id.Nil(), false},
		{"ambiguous", []Record{offer(usd), offer(eur)}, nil, "л", id.Nil(), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Select(tt.give, supplier, map[id.ID]string{product: tt.unit}, day, loc, rub, tt.requested)
			if tt.invalid {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, got[product].CurrencyID)
		})
	}
}
