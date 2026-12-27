package item_test

import (
	"cmp"
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

func TestItemPricingRules(t *testing.T) {
	halfHour := types.Quantity(types.QuantityScale / 2)
	for _, tt := range []struct {
		name      string
		kind      item.Kind
		hourly    bool
		norm      types.Quantity
		wantError bool
	}{
		{name: "default"},
		{name: "goods", kind: item.Goods},
		{name: "service", kind: item.Service},
		{name: "work_fixed", kind: item.Work},
		{name: "work_fixed_with_duration", kind: item.Work, norm: halfHour},
		{name: "work_hourly", kind: item.Work, norm: halfHour, hourly: true},
		{name: "goods_with_duration", kind: item.Goods, norm: halfHour, wantError: true},
		{name: "service_with_rate", kind: item.Service, hourly: true, wantError: true},
		{name: "negative_duration", kind: item.Work, norm: -halfHour, wantError: true},
		{name: "hourly_without_duration", kind: item.Work, hourly: true, wantError: true},
		{name: "unknown", kind: "other", wantError: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := &item.Item{Catalog: entity.NewCatalog("X", "Позиция"), Kind: tt.kind, Unit: " шт. ", TimeNorm: tt.norm, Hourly: tt.hourly}
			err := e.Validate(t.Context())
			if tt.wantError {
				require.Equal(t, 400, apperror.GetHTTPStatus(err))
				return
			}
			require.NoError(t, err)
			require.Equal(t, "шт.", e.Unit)
			require.Equal(t, cmp.Or(tt.kind, item.Goods), e.Kind)
		})
	}
}

type reader struct {
	lookups [][]id.ID
	classes map[id.ID]item.Classification
}

func (r *reader) Items(_ context.Context, ids []id.ID) (map[id.ID]item.Classification, error) {
	r.lookups = append(r.lookups, ids)
	return r.classes, nil
}

func TestCheckGoodsReadsEachPositionOnce(t *testing.T) {
	oil, wash := id.New(), id.New()
	r := &reader{classes: map[id.ID]item.Classification{oil: {Kind: item.Goods}, wash: {Kind: item.Work}}}
	ctx := t.Context()
	require.NoError(t, item.CheckGoods(ctx, r, nil))
	require.Empty(t, r.lookups)
	err := item.CheckGoods(ctx, r, []id.ID{oil, oil, wash})
	require.ErrorContains(t, err, "Строка 3")
	require.Equal(t, 422, apperror.GetHTTPStatus(err))
	require.Equal(t, [][]id.ID{{oil, wash}}, r.lookups)
	require.NoError(t, item.CheckGoods(ctx, r, []id.ID{oil, oil}))
	require.ErrorContains(t, item.CheckGoods(ctx, r, []id.ID{oil, id.New()}), "Строка 2")
}
