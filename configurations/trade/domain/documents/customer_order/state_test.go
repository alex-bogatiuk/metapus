package customer_order_test

import (
	"context"
	"errors"
	"math"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/price_type"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

type linePricerFunc func(context.Context, pricing.Query) (map[id.ID]pricing.LinePrice, error)

func (fn linePricerFunc) LinePrices(ctx context.Context, q pricing.Query) (map[id.ID]pricing.LinePrice, error) {
	return fn(ctx, q)
}

func TestFillPricesAsksThePricer(t *testing.T) {
	t.Parallel()
	first, manual, item := id.New(), id.New(), id.New()
	date := time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)

	for _, tt := range []struct {
		name        string
		priceTypeID *id.ID
		payerID     *id.ID
	}{
		{"with price type and payer", new(id.New()), new(id.New())},
		{"without price type and payer", nil, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			manualLine := customer_order.GoodsLine{
				LineID: manual, ItemID: item, Quantity: types.Quantity(types.QuantityScale), Price: 900, Amount: 887,
			}
			order := &customer_order.CustomerOrder{
				Document: entity.NewDocument(), PriceTypeID: tt.priceTypeID, PayerID: tt.payerID,
				OrganizationID: new(id.New()), ContractID: new(id.New()),
				WarehouseID: new(id.New()), CurrencyID: id.New(), CustomerID: id.New(),
				Goods: []customer_order.GoodsLine{
					{LineID: first, ItemID: item, Quantity: types.Quantity(types.QuantityScale / 2)},
					{ItemID: item, Quantity: types.Quantity(2 * types.QuantityScale)},
					manualLine,
				},
			}
			order.Date = date
			ctx := t.Context()
			calls := 0
			pricer := linePricerFunc(func(gotCtx context.Context, q pricing.Query) (map[id.ID]pricing.LinePrice, error) {
				calls++
				require.Equal(t, ctx, gotCtx)
				require.Len(t, q.Lines, 3)
				second := q.Lines[1].LineID
				require.False(t, id.IsNil(second))
				require.NotEqual(t, first, second)
				require.NotEqual(t, manual, second)
				require.Equal(t, second, order.Goods[1].LineID)
				require.Equal(t, pricing.Query{
					Date: date, PriceTypeID: tt.priceTypeID, CurrencyID: order.CurrencyID,
					OrganizationID: order.OrganizationID, WarehouseID: order.Warehouse(),
					CustomerID: order.CustomerID, PayerID: tt.payerID, ContractID: order.ContractID,
					Lines: []pricing.Line{
						{LineID: first, ItemID: item, Quantity: types.Quantity(types.QuantityScale / 2)},
						{LineID: second, ItemID: item, Quantity: types.Quantity(2 * types.QuantityScale)},
						{LineID: manual, ItemID: item, Quantity: manualLine.Quantity, Price: manualLine.Price},
					},
				}, q)
				return map[id.ID]pricing.LinePrice{first: {Price: 101}, second: {Price: 300}}, nil
			})
			require.NoError(t, customer_order.FillPrices(ctx, pricer, order, price_type.Info{}, nil))
			require.Equal(t, 1, calls)
			require.Equal(t, types.MinorUnits(101), order.Goods[0].Price)
			require.Equal(t, types.MinorUnits(51), order.Goods[0].Amount)
			require.Equal(t, types.MinorUnits(300), order.Goods[1].Price)
			require.Equal(t, types.MinorUnits(600), order.Goods[1].Amount)
			require.Equal(t, manualLine, order.Goods[2])

			require.NoError(t, customer_order.FillPrices(ctx, pricer, order, price_type.Info{}, nil))
			require.Equal(t, 1, calls, "all lines already have prices")
		})
	}

	t.Run("pricer error", func(t *testing.T) {
		want := errors.New("pricing failed")
		pricer := linePricerFunc(func(context.Context, pricing.Query) (map[id.ID]pricing.LinePrice, error) {
			return nil, want
		})
		order := &customer_order.CustomerOrder{Goods: []customer_order.GoodsLine{{LineID: first, ItemID: item}}}
		require.ErrorIs(t, customer_order.FillPrices(t.Context(), pricer, order, price_type.Info{}, nil), want)
		require.Zero(t, order.Goods[0].Price)
	})

	t.Run("duplicate line ID", func(t *testing.T) {
		want := []customer_order.GoodsLine{
			{ItemID: item, Quantity: types.Quantity(types.QuantityScale)},
			{LineID: first, ItemID: item, Quantity: types.Quantity(types.QuantityScale)},
			{LineID: first, ItemID: item, Price: 99, Amount: 99},
		}
		order := &customer_order.CustomerOrder{Goods: slices.Clone(want)}
		calls := 0
		pricer := linePricerFunc(func(context.Context, pricing.Query) (map[id.ID]pricing.LinePrice, error) {
			calls++
			return nil, nil
		})
		err := customer_order.FillPrices(t.Context(), pricer, order, price_type.Info{}, nil)
		var internal *apperror.AppError
		require.ErrorAs(t, err, &internal)
		require.Equal(t, apperror.CodeInternal, internal.Code)
		require.ErrorContains(t, err, "line_prices: duplicate line "+first.String())
		require.Zero(t, calls)
		require.Equal(t, want, order.Goods)
	})

	foreign, other := id.New(), id.New()
	const manualPrice types.MinorUnits = 6512321
	for _, tt := range []struct {
		name      string
		lineID    id.ID
		give      types.MinorUnits
		wantError string
	}{
		{"unknown line", foreign, 6512322, "unknown line"},
		{"already priced line", manual, 6512323, "already priced"},
		{"negative price", first, -6512324, "negative price"},
		{"zero price", first, 0, ""},
		{"amount overflow", first, math.MaxInt64, "outside int64 range"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			manualLine := customer_order.GoodsLine{LineID: manual, ItemID: item, Price: manualPrice, Amount: 6512321}
			unpricedLine := customer_order.GoodsLine{LineID: first, ItemID: item, Quantity: types.Quantity(2 * types.QuantityScale), Amount: 7}
			otherUnpricedLine := customer_order.GoodsLine{LineID: other, ItemID: item, Quantity: types.Quantity(3 * types.QuantityScale)}
			original := []customer_order.GoodsLine{unpricedLine, otherUnpricedLine, manualLine}
			order := &customer_order.CustomerOrder{Goods: slices.Clone(original)}
			pricer := linePricerFunc(func(context.Context, pricing.Query) (map[id.ID]pricing.LinePrice, error) {
				return map[id.ID]pricing.LinePrice{other: {Price: 85}, tt.lineID: {Price: tt.give}}, nil
			})
			if tt.wantError == "" {
				require.NoError(t, customer_order.FillPrices(t.Context(), pricer, order, price_type.Info{}, nil))
				otherUnpricedLine.Price, otherUnpricedLine.Amount = 85, 255
				require.Equal(t, []customer_order.GoodsLine{unpricedLine, otherUnpricedLine, manualLine}, order.Goods)
				return
			}
			// Exercise varying map iteration orders so an early error cannot
			// mask the application of a valid price before full validation.
			for range 64 {
				err := customer_order.FillPrices(t.Context(), pricer, order, price_type.Info{}, nil)
				var internal *apperror.AppError
				require.ErrorAs(t, err, &internal)
				require.Equal(t, apperror.CodeInternal, internal.Code)
				require.Equal(t, http.StatusInternalServerError, internal.HTTPStatus)
				require.ErrorContains(t, err, "line_prices")
				require.ErrorContains(t, err, tt.lineID.String())
				require.ErrorContains(t, err, tt.wantError)
				require.NotContains(t, err.Error(), tt.give.ToDecimal(0).String())
				require.NotContains(t, err.Error(), manualPrice.ToDecimal(0).String())
				require.Equal(t, original, order.Goods)
			}
		})
	}
}

// A price list with VAT gives an order counted without it the price less the
// tax, and the other way round.
func TestFillPricesFollowsTheOrdersVAT(t *testing.T) {
	t.Parallel()
	rate := id.New()
	for _, tt := range []struct {
		name       string
		withoutVAT bool
		mode       vat.Mode
		want       types.MinorUnits
	}{
		{"with VAT into an order with VAT", false, vat.Included, 12200},
		{"with VAT into an order with VAT on top", false, vat.OnTop, 10000},
		{"without VAT into an order with VAT", true, vat.Included, 14884},
		{"without VAT into an order with VAT on top", true, vat.OnTop, 12200},
		{"an order without VAT", false, vat.None, 12200},
	} {
		t.Run(tt.name, func(t *testing.T) {
			line := customer_order.GoodsLine{LineID: id.New(), ItemID: id.New(), Quantity: types.Quantity(2 * types.QuantityScale), VATRateID: &rate}
			if tt.mode == vat.None {
				line.VATRateID = nil
			}
			order := &customer_order.CustomerOrder{PriceTypeID: new(id.New()), VATMode: tt.mode, Goods: []customer_order.GoodsLine{line}}
			pricer := linePricerFunc(func(_ context.Context, q pricing.Query) (map[id.ID]pricing.LinePrice, error) {
				return map[id.ID]pricing.LinePrice{q.Lines[0].LineID: {Price: 12200}}, nil
			})
			require.NoError(t, customer_order.FillPrices(t.Context(), pricer, order, price_type.Info{WithoutVAT: tt.withoutVAT}, vat.Rates{rate: types.Quantity(22 * types.QuantityScale)}))
			require.Equal(t, tt.want, order.Goods[0].Price)
			require.Equal(t, 2*tt.want, order.Goods[0].Amount)
		})
	}
}

// The status history stops counting at the statuses that close the order.
func TestStatusModelClosesTheOrdersClosedStatuses(t *testing.T) {
	t.Parallel()
	var closed []order_state.Status
	for _, value := range customer_order.Definition.Statuses.Values {
		status := order_state.Status(value.Value)
		require.Equal(t, status.Closed(), customer_order.Definition.Statuses.Closed(value.Value), value.Value)
		if value.Closed {
			closed = append(closed, status)
		}
	}
	require.Equal(t, []order_state.Status{order_state.Completed, order_state.Cancelled}, closed)
}
