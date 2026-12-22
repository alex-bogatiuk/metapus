package customer_order

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/price_type"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

func TestValidateSettlementReferences(t *testing.T) {
	tests := []struct {
		name string
		give CustomerOrder
		want string
	}{
		{name: "missing organization", want: "Укажите организацию"},
		{name: "zero organization", give: CustomerOrder{OrganizationID: new(id.Nil())}, want: "Укажите организацию"},
		{name: "zero contract", give: CustomerOrder{OrganizationID: new(id.New()), ContractID: new(id.Nil())}, want: "Укажите договор"},
		{name: "zero payer", give: CustomerOrder{OrganizationID: new(id.New()), PayerID: new(id.Nil())}, want: "Укажите плательщика"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := tt.give
			doc.Document = entity.NewDocument()
			err := doc.Validate(t.Context())
			require.ErrorContains(t, err, tt.want)
			require.Equal(t, 400, apperror.GetHTTPStatus(err))
		})
	}
}

func TestEffectivePayerID(t *testing.T) {
	customer, payer := id.New(), id.New()
	tests := []struct {
		name string
		give *id.ID
		want id.ID
	}{
		{name: "missing payer", want: customer},
		{name: "zero payer", give: new(id.Nil()), want: customer},
		{name: "separate payer", give: &payer, want: payer},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := CustomerOrder{CustomerID: customer, PayerID: tt.give}
			require.Equal(t, tt.want, doc.EffectivePayerID())
		})
	}
}

type orderContractPrices struct {
	priceType *id.ID
	err       error
	ids       []id.ID
}

func (r *orderContractPrices) ContractPriceType(_ context.Context, contractID id.ID) (*id.ID, error) {
	r.ids = append(r.ids, contractID)
	return r.priceType, r.err
}

func TestApplyContractPriceType(t *testing.T) {
	contractID, assigned, explicit := id.New(), id.New(), id.New()
	readErr := errors.New("read contract price type")
	lookup := []id.ID{contractID}
	tests := []struct {
		name                            string
		giveContract, givePrice, stored *id.ID
		giveCreating                    bool
		giveErr                         error
		want                            *id.ID
		wantReads                       []id.ID
	}{
		{name: "from_contract", giveCreating: true, giveContract: &contractID, stored: &assigned, want: &assigned, wantReads: lookup},
		{name: "contract_without_price", giveCreating: true, giveContract: &contractID, wantReads: lookup},
		{name: "no_contract", giveCreating: true},
		{name: "explicit", giveCreating: true, giveContract: &contractID, givePrice: &explicit, stored: &assigned, want: &explicit},
		{name: "update", giveContract: &contractID, stored: &assigned},
		{name: "port_error", giveCreating: true, giveContract: &contractID, giveErr: readErr, wantReads: lookup},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			order := &CustomerOrder{ContractID: tt.giveContract, PriceTypeID: tt.givePrice}
			reader := &orderContractPrices{priceType: tt.stored, err: tt.giveErr}
			require.ErrorIs(t, ApplyContractPriceType(t.Context(), reader, order, tt.giveCreating), tt.giveErr)
			require.Equal(t, tt.want, order.PriceTypeID)
			require.Equal(t, tt.wantReads, reader.ids)
		})
	}
}

type orderPriceTypes struct {
	main       price_type.Info
	mainFound  bool
	info       price_type.Info
	getError   error
	currencies []id.ID
	selected   []id.ID
}

func (*orderPriceTypes) LockReads(context.Context) error {
	panic("document reads must not lock the price type catalog")
}

func (r *orderPriceTypes) Main(_ context.Context, currency id.ID) (price_type.Info, bool, error) {
	r.currencies = append(r.currencies, currency)
	return r.main, r.mainFound, nil
}

func (r *orderPriceTypes) Get(_ context.Context, priceType id.ID) (price_type.Info, error) {
	r.selected = append(r.selected, priceType)
	return r.info, r.getError
}

func TestApplyPriceType(t *testing.T) {
	currency, main, explicit := id.New(), id.New(), id.New()
	tests := []struct {
		name                 string
		give, givePrevious   *id.ID
		giveCreating         bool
		giveMain, giveMarked bool
		giveWrongCurrency    bool
		giveError            error
		want                 *id.ID
		wantMainLookup       bool
		wantCode             string
	}{
		{name: "main_on_create", giveCreating: true, giveMain: true, want: &main, wantMainLookup: true},
		{name: "no_main", giveCreating: true, wantMainLookup: true},
		{name: "explicit_on_create", give: &explicit, giveCreating: true, giveMain: true, want: &explicit},
		{name: "empty_on_update", giveMain: true},
		{name: "unknown", give: &explicit, want: &explicit,
			giveError: apperror.NewBusinessRule(price_type.CodeUnknown, "Вид цен не найден"), wantCode: price_type.CodeUnknown},
		{name: "currency_mismatch", give: &explicit, giveWrongCurrency: true, want: &explicit, wantCode: price_type.CodeCurrencyMismatch},
		{name: "marked_new", give: &explicit, giveCreating: true, giveMarked: true, want: &explicit, wantCode: price_type.CodeInvalid},
		{name: "marked_changed", give: &explicit, givePrevious: &main, giveMarked: true, want: &explicit, wantCode: price_type.CodeInvalid},
		{name: "marked_unchanged", give: &explicit, givePrevious: &explicit, giveMarked: true, want: &explicit},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			order := &CustomerOrder{CurrencyID: currency, PriceTypeID: tt.give}
			r := &orderPriceTypes{
				main: price_type.Info{ID: main, CurrencyID: currency}, mainFound: tt.giveMain,
				info: price_type.Info{CurrencyID: currency, DeletionMark: tt.giveMarked}, getError: tt.giveError,
			}
			if tt.giveWrongCurrency {
				r.info.CurrencyID = id.New()
			}
			_, err := ApplyPriceType(t.Context(), r, order, tt.giveCreating, tt.givePrevious)
			if tt.wantCode == "" {
				require.NoError(t, err)
			} else {
				appErr, ok := apperror.AsAppError(err)
				require.True(t, ok)
				require.Equal(t, tt.wantCode, appErr.Code)
				require.Equal(t, 422, apperror.GetHTTPStatus(err))
			}
			require.Equal(t, tt.want, order.PriceTypeID)
			if tt.wantMainLookup {
				require.Equal(t, []id.ID{currency}, r.currencies)
			} else {
				require.Empty(t, r.currencies)
			}
			if tt.want == nil {
				require.Empty(t, r.selected)
			} else {
				require.Equal(t, []id.ID{*tt.want}, r.selected)
			}
		})
	}
}

func TestValidateRejectsNilPriceType(t *testing.T) {
	order := &CustomerOrder{Document: entity.NewDocument(), OrganizationID: new(id.New()), PriceTypeID: new(id.Nil())}
	_, applied := ApplyPriceType(t.Context(), nil, order, true, nil)
	for _, err := range []error{order.Validate(t.Context()), applied} {
		require.Equal(t, 400, apperror.GetHTTPStatus(err))
		appErr, ok := apperror.AsAppError(err)
		require.True(t, ok)
		require.Equal(t, "price_type_id", appErr.Details["field"])
	}
}
