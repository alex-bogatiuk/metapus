package goods_receipt

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_settlements"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/posting"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
)

func TestValidateSettlementReferences(t *testing.T) {
	tests := []struct {
		name string
		give GoodsReceipt
		want string
	}{
		{name: "missing organization", want: "Укажите организацию"},
		{name: "zero organization", give: GoodsReceipt{OrganizationID: new(id.Nil())}, want: "Укажите организацию"},
		{name: "zero contract", give: GoodsReceipt{OrganizationID: new(id.New()), ContractID: new(id.Nil())}, want: "Укажите договор"},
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

func TestRegisterMovementsForSettlements(t *testing.T) {
	organization, counterparty, contract, currency := id.New(), id.New(), id.New(), id.New()
	doc := &GoodsReceipt{
		Document: entity.NewDocument(), OrganizationID: &organization, SupplierID: counterparty, ContractID: &contract,
		CurrencyID: currency, WarehouseID: id.New(),
		Goods: []GoodsLine{{ItemID: id.New(), Quantity: 1000, Amount: 123}, {ItemID: id.New(), Quantity: 1000, Amount: 456}},
	}
	movements := &posting.MovementSet{}
	err := (accumulation.Visitor{}).CollectMovements(t.Context(), doc, movements)
	require.NoError(t, err)
	raw, found := movements.Movements(supplier_settlements.Register.Key())
	require.True(t, found)
	want := []supplier_settlements.Movement{{
		MovementBase: entity.MovementBase{
			RecorderID: doc.ID, RecorderType: doc.GetDocumentType(), RecorderVersion: 1, Period: doc.Date, RecordType: entity.RecordTypeReceipt,
		},
		OrganizationID: organization, CounterpartyID: counterparty, ContractID: contract, CurrencyID: currency, Amount: 579,
	}}
	require.Equal(t, want, raw)

	repeated := &posting.MovementSet{}
	err = (accumulation.Visitor{}).CollectMovements(t.Context(), doc, repeated)
	require.NoError(t, err)
	require.Equal(t, movements.Registers(), repeated.Registers())
	for _, key := range movements.Registers() {
		want, _ := movements.Movements(key)
		got, found := repeated.Movements(key)
		require.True(t, found)
		require.Equal(t, want, got, key)
	}

	doc.Goods[0].Amount, doc.Goods[1].Amount = 0, 0
	empty := &posting.MovementSet{}
	err = (accumulation.Visitor{}).CollectMovements(t.Context(), doc, empty)
	require.NoError(t, err)
	_, found = empty.Movements(supplier_settlements.Register.Key())
	require.False(t, found)
}

func TestRegisterMovementsRequiresOrganization(t *testing.T) {
	tests := []struct {
		name string
		give *id.ID
	}{
		{name: "missing organization"},
		{name: "zero organization", give: new(id.Nil())},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := &GoodsReceipt{
				Document: entity.NewDocument(), OrganizationID: tt.give,
				Goods: []GoodsLine{{ItemID: id.New(), Quantity: 1000, Amount: 123}},
			}
			err := (accumulation.Visitor{}).CollectMovements(t.Context(), doc, &posting.MovementSet{})
			require.ErrorContains(t, err, "Укажите организацию")
			require.Equal(t, 400, apperror.GetHTTPStatus(err))
		})
	}
}
