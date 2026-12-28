package packaging_test

import (
	"context"
	"math"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/packaging"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

type row struct {
	line, item                id.ID
	pack                      *id.ID
	packages, ratio, quantity types.Quantity
}

type document struct{ rows []row }

func (d *document) GetID() id.ID { return id.ID{} }

func (d *document) PackedLines() []packaging.Line {
	lines := make([]packaging.Line, len(d.rows))
	for i := range d.rows {
		r := &d.rows[i]
		lines[i] = packaging.Line{LineID: r.line, ItemID: r.item, PackageID: &r.pack, Packages: &r.packages, Ratio: &r.ratio, Quantity: &r.quantity}
	}
	return lines
}

type catalog map[id.ID]packaging.Package

func (c catalog) Packages(context.Context, []id.ID) (map[id.ID]packaging.Package, error) {
	return c, nil
}

func q(value float64) types.Quantity {
	return types.Quantity(math.Round(value * float64(types.QuantityScale)))
}

func TestFill(t *testing.T) {
	t.Parallel()
	oil, other, box, third, marked := id.New(), id.New(), id.New(), id.New(), id.New()
	packs := catalog{
		box:    {ItemID: oil, Name: "Коробка", Ratio: q(12)},
		third:  {ItemID: oil, Name: "Рулон", Ratio: q(3)},
		marked: {ItemID: oil, Name: "Старая", Ratio: q(6), DeletionMark: true},
	}
	stored := id.New()
	// The line was entered when a box held 10.
	former := map[id.ID]packaging.Snapshot{stored: {ItemID: oil, PackageID: box, Ratio: q(10)}}

	for name, tt := range map[string]struct {
		in   row
		want row
		fail string
	}{
		"quantity from packages":        {in: row{item: oil, pack: &box, packages: q(2)}, want: row{packages: q(2), ratio: q(12), quantity: q(24)}},
		"packages from quantity":        {in: row{item: oil, pack: &box, quantity: q(18)}, want: row{packages: q(1.5), ratio: q(12), quantity: q(18)}},
		"both agree":                    {in: row{item: oil, pack: &box, packages: q(2), quantity: q(24)}, want: row{packages: q(2), ratio: q(12), quantity: q(24)}},
		"rounded packages stay":         {in: row{item: oil, pack: &third, packages: q(3.3333), quantity: q(10)}, want: row{packages: q(3.3333), ratio: q(3), quantity: q(10)}},
		"the client's ratio is ignored": {in: row{item: oil, pack: &box, packages: q(1), ratio: q(500)}, want: row{packages: q(1), ratio: q(12), quantity: q(12)}},
		"a stored line keeps its ratio": {in: row{line: stored, item: oil, pack: &box, packages: q(3)}, want: row{packages: q(3), ratio: q(10), quantity: q(30)}},
		"without a package":             {in: row{item: oil, packages: q(5), ratio: q(5), quantity: q(7)}, want: row{quantity: q(7)}},
		"both disagree":                 {in: row{item: oil, pack: &box, packages: q(2), quantity: q(20)}, fail: "Строка 1: количество не сходится"},
		"a package of another item":     {in: row{item: other, pack: &box, packages: q(1)}, fail: "упаковку этой номенклатуры"},
		"a marked package":              {in: row{item: oil, pack: &marked, packages: q(1)}, fail: "помечена на удаление"},
		"nothing entered":               {in: row{item: oil, pack: &box}, fail: "больше нуля"},
		"negative":                      {in: row{item: oil, pack: &box, packages: q(-1)}, fail: "не может быть отрицательным"},
		"too little for the package":    {in: row{item: oil, pack: &box, quantity: 1}, fail: "слишком мало"},
		"too many":                      {in: row{item: oil, pack: &box, packages: math.MaxInt64}, fail: "превышает"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc := &document{rows: []row{tt.in}}
			err := packaging.Fill(t.Context(), packs, func(context.Context, id.ID) (map[id.ID]packaging.Snapshot, error) { return former, nil }, doc)
			if tt.fail != "" {
				require.ErrorContains(t, err, tt.fail)
				_, ok := apperror.AsAppError(err)
				require.True(t, ok)
				return
			}
			require.NoError(t, err)
			got := doc.rows[0]
			require.Equal(t, [3]types.Quantity{tt.want.packages, tt.want.ratio, tt.want.quantity}, [3]types.Quantity{got.packages, got.ratio, got.quantity})
		})
	}
}
