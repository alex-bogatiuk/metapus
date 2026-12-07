package contract_trade

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/price_type"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/catalogs/contract"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

type priceTypesStub struct {
	price_type.Reader
	info  price_type.Info
	err   error
	ids   []id.ID
	calls []string
}

func (s *priceTypesStub) LockReads(context.Context) error {
	s.calls = append(s.calls, "LockReads")
	return nil
}

func (s *priceTypesStub) Get(_ context.Context, priceTypeID id.ID) (price_type.Info, error) {
	s.calls = append(s.calls, "Get")
	s.ids = append(s.ids, priceTypeID)
	return s.info, s.err
}

type contractsStub struct {
	stored *id.ID
	err    error
	ids    []id.ID
}

func (s *contractsStub) ContractPriceType(_ context.Context, contractID id.ID) (*id.ID, error) {
	s.ids = append(s.ids, contractID)
	return s.stored, s.err
}

func TestBeforeWrite(t *testing.T) {
	priceID, currencyID, contractID := id.New(), id.New(), id.New()
	priceLookup := []id.ID{priceID}
	contractLookup := []id.ID{contractID}
	readErr := errors.New("read contract price type")
	tests := []struct {
		name                string
		giveType            contract.ContractType
		givePrice, giveCurr *id.ID
		giveMarked          bool
		giveStored          *id.ID
		givePriceErr        error
		giveContractErr     error
		wantPriceReads      []id.ID
		wantContractReads   []id.ID
		wantCode            string
		wantErr             error
	}{
		{name: "empty", giveType: contract.TypeSupply},
		{name: "supply", giveType: contract.TypeSupply, givePrice: &priceID, wantCode: CodePriceTypeForSupply},
		{name: "sale", giveType: contract.TypeSale, givePrice: &priceID, giveCurr: &currencyID, wantPriceReads: priceLookup},
		{name: "other", giveType: contract.TypeOther, givePrice: &priceID, giveCurr: &currencyID, wantPriceReads: priceLookup},
		{name: "unknown", giveType: contract.TypeSale, givePrice: &priceID, wantPriceReads: priceLookup,
			givePriceErr: apperror.NewBusinessRule(price_type.CodeUnknown, "Вид цен не найден"), wantCode: price_type.CodeUnknown},
		{name: "marked_new", giveType: contract.TypeSale, givePrice: &priceID, giveMarked: true,
			wantPriceReads: priceLookup, wantContractReads: contractLookup, wantCode: price_type.CodeInvalid},
		{name: "marked_changed", giveType: contract.TypeSale, givePrice: &priceID, giveMarked: true, giveStored: new(id.New()),
			wantPriceReads: priceLookup, wantContractReads: contractLookup, wantCode: price_type.CodeInvalid},
		{name: "marked_unchanged", giveType: contract.TypeSale, givePrice: &priceID, giveMarked: true, giveStored: &priceID,
			wantPriceReads: priceLookup, wantContractReads: contractLookup},
		{name: "stored_read_error", giveType: contract.TypeSale, givePrice: &priceID, giveMarked: true, giveContractErr: readErr,
			wantPriceReads: priceLookup, wantContractReads: contractLookup, wantErr: readErr},
		{name: "currency_mismatch", giveType: contract.TypeSale, givePrice: &priceID, giveCurr: new(id.New()),
			wantPriceReads: priceLookup, wantCode: price_type.CodeCurrencyMismatch},
		{name: "no_contract_currency", giveType: contract.TypeSale, givePrice: &priceID, wantPriceReads: priceLookup},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			item := &contract.Contract{Type: tt.giveType, CurrencyID: tt.giveCurr}
			item.ID = contractID
			prices := &priceTypesStub{info: price_type.Info{ID: priceID, CurrencyID: currencyID, DeletionMark: tt.giveMarked}, err: tt.givePriceErr}
			contracts := &contractsStub{stored: tt.giveStored, err: tt.giveContractErr}
			err := BeforeWrite(prices, contracts)(t.Context(), item, &ContractTrade{PriceTypeID: tt.givePrice})
			if tt.wantCode != "" {
				appErr, ok := apperror.AsAppError(err)
				require.True(t, ok)
				require.Equal(t, tt.wantCode, appErr.Code)
				require.Equal(t, 422, appErr.HTTPStatus)
			} else {
				require.ErrorIs(t, err, tt.wantErr)
			}
			require.Equal(t, tt.wantPriceReads, prices.ids)
			if len(tt.wantPriceReads) == 0 {
				require.Empty(t, prices.calls)
			} else {
				require.Equal(t, []string{"LockReads", "Get"}, prices.calls)
			}
			require.Equal(t, tt.wantContractReads, contracts.ids)
		})
	}
}

func TestValidate(t *testing.T) {
	require.NoError(t, (&ContractTrade{}).Validate(t.Context()))
	require.NoError(t, (&ContractTrade{PriceTypeID: new(id.New())}).Validate(t.Context()))
	err := (&ContractTrade{PriceTypeID: new(id.Nil())}).Validate(t.Context())
	appErr, ok := apperror.AsAppError(err)
	require.True(t, ok)
	require.Equal(t, 400, appErr.HTTPStatus)
	require.Equal(t, "price_type_id", appErr.Details["field"])
}
