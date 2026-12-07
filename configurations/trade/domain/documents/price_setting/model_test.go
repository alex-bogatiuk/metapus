package price_setting

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/price_type"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/item_prices"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/posting"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
)

type settingPriceTypes struct {
	price_type.Reader
	info price_type.Info
	err  error
	got  id.ID
}

func (*settingPriceTypes) LockReads(context.Context) error {
	panic("document reads must not lock the price type catalog")
}

func (r *settingPriceTypes) Get(_ context.Context, priceType id.ID) (price_type.Info, error) {
	r.got = priceType
	return r.info, r.err
}

func TestBeforeSave(t *testing.T) {
	selected, currency := id.New(), id.New()
	tests := []struct {
		name         string
		giveCurrency id.ID
		givePrevious id.ID
		giveMarked   bool
		giveError    error
		want         string
	}{
		{name: "unknown", giveError: apperror.NewBusinessRule(price_type.CodeUnknown, "Вид цен не найден"), want: price_type.CodeUnknown},
		{name: "marked_new", giveCurrency: currency, giveMarked: true, want: price_type.CodeInvalid},
		{name: "marked_changed", giveCurrency: currency, givePrevious: id.New(), giveMarked: true, want: price_type.CodeInvalid},
		{name: "marked_unchanged", giveCurrency: currency, givePrevious: selected, giveMarked: true},
		{name: "currency_mismatch", giveCurrency: id.New(), want: price_type.CodeCurrencyMismatch},
		{name: "matching_currency", giveCurrency: currency},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := &PriceSetting{PriceTypeID: selected, CurrencyID: currency}
			r := &settingPriceTypes{info: price_type.Info{CurrencyID: tt.giveCurrency, DeletionMark: tt.giveMarked}, err: tt.giveError}
			err := BeforeSave(r)(t.Context(), doc, tt.givePrevious)
			require.Equal(t, selected, r.got)
			if tt.want == "" {
				require.NoError(t, err)
				return
			}
			appErr, ok := apperror.AsAppError(err)
			require.True(t, ok)
			require.Equal(t, tt.want, appErr.Code)
			require.Equal(t, 422, apperror.GetHTTPStatus(err))
		})
	}
}

func TestValidateRejectsNilReferences(t *testing.T) {
	tests := []struct {
		givePriceType id.ID
		giveCurrency  id.ID
		want          string
	}{
		{givePriceType: id.Nil(), giveCurrency: id.New(), want: "price_type_id"},
		{givePriceType: id.New(), giveCurrency: id.Nil(), want: "currency_id"},
	}
	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			doc := &PriceSetting{Document: entity.NewDocument(), PriceTypeID: tt.givePriceType, CurrencyID: tt.giveCurrency,
				Prices: []PriceLine{{ItemID: id.New(), Price: 100}}}
			for _, err := range []error{doc.Validate(t.Context()), doc.CanPost(t.Context()), BeforeSave(nil)(t.Context(), doc, id.Nil())} {
				require.Equal(t, 400, apperror.GetHTTPStatus(err))
				appErr, ok := apperror.AsAppError(err)
				require.True(t, ok)
				require.Equal(t, tt.want, appErr.Details["field"])
			}
		})
	}
}

func TestRegisterMovementsRecordThePriceType(t *testing.T) {
	doc := &PriceSetting{Document: entity.NewDocument(), PriceTypeID: id.New(), CurrencyID: id.New(),
		Prices: []PriceLine{{ItemID: id.New(), Price: 100}, {ItemID: id.New(), Price: 200}}}
	var movements posting.MovementSet
	require.NoError(t, (accumulation.Visitor{}).CollectMovements(t.Context(), doc, &movements))
	value, ok := movements.Movements(item_prices.Register.Key())
	require.True(t, ok)
	records := value.([]item_prices.Record)
	require.Len(t, records, len(doc.Prices))
	for i, line := range doc.Prices {
		require.Equal(t, doc.PriceTypeID, records[i].PriceTypeID)
		require.Equal(t, doc.CurrencyID, records[i].CurrencyID)
		require.Equal(t, line.ItemID, records[i].ItemID)
		require.Equal(t, line.Price, records[i].Price)
	}
}
