package goods_receipt

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/purchases"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/posting"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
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

// bindSettlementDocuments names the settlement documents as the server does
// when it installs the register.
func bindSettlementDocuments() {
	supplier_settlements.Register.Schema().BindTypedRefs(func(string, []string) []string { return []string{settlements.GoodsReceipt, settlements.SupplierOrder} }, nil)
}

func TestRegisterMovementsForSettlements(t *testing.T) {
	bindSettlementDocuments()
	organization, counterparty, contract, currency, order := id.New(), id.New(), id.New(), id.New(), id.New()
	doc := &GoodsReceipt{
		Document: entity.NewDocument(), OrganizationID: &organization, SupplierID: counterparty, ContractID: &contract,
		CurrencyID: currency, WarehouseID: id.New(), Prepayment: []PrepaymentLine{{SupplierOrderID: &order, Amount: 70}, {Amount: 30}},
		Goods: []GoodsLine{{ItemID: id.New(), Quantity: 1000, Amount: 123, Total: 123}, {ItemID: id.New(), Quantity: 1000, Amount: 456, Total: 456}},
	}
	movements := &posting.MovementSet{}
	err := (accumulation.Visitor{}).CollectMovements(t.Context(), doc, movements)
	require.NoError(t, err)
	raw, found := movements.Movements(supplier_settlements.Register.Key())
	require.True(t, found)
	movement := func(record entity.RecordType, kind settlements.Kind, document entity.TypedRef, amount types.MinorUnits) supplier_settlements.Movement {
		return supplier_settlements.Movement{
			MovementBase: entity.MovementBase{
				RecorderID: doc.ID, RecorderType: doc.GetDocumentType(), RecorderVersion: 1, Period: doc.Date, RecordType: record,
			},
			OrganizationID: organization, CounterpartyID: counterparty, ContractID: contract, CurrencyID: currency,
			Kind: kind, SettlementDocument: document, Amount: amount,
		}
	}
	receipt := entity.NewTypedRef(settlements.GoodsReceipt, doc.ID)
	want := []supplier_settlements.Movement{
		movement(entity.RecordTypeReceipt, settlements.Debt, receipt, 579),
		movement(entity.RecordTypeExpense, settlements.Debt, receipt, 70), movement(entity.RecordTypeReceipt, settlements.Advance, entity.NewTypedRef(settlements.SupplierOrder, order), 70),
		movement(entity.RecordTypeExpense, settlements.Debt, receipt, 30), movement(entity.RecordTypeReceipt, settlements.Advance, entity.TypedRef{}, 30),
	}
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

	doc.Goods[0].Total, doc.Goods[1].Total = 0, 0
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

// The supplier is owed the total. A tax that is deducted is no part of the
// cost, one that is not is.
func TestRegisterMovementsCostTheGoodsByTheInputVAT(t *testing.T) {
	bindSettlementDocuments()
	for _, tt := range []struct {
		input              vat.Input
		wantCost, wantLess int
	}{{vat.Deduct, 1000, 220}, {vat.Cost, 1220, 0}} {
		t.Run(string(tt.input), func(t *testing.T) {
			doc := &GoodsReceipt{
				Document: entity.NewDocument(), OrganizationID: new(id.New()), SupplierID: id.New(), CurrencyID: id.New(), WarehouseID: id.New(), InputVAT: tt.input,
				Goods: []GoodsLine{{ItemID: id.New(), Quantity: 1000, Amount: 1220, VATAmount: 220, Total: 1220}},
			}
			movements := &posting.MovementSet{}
			require.NoError(t, (accumulation.Visitor{}).CollectMovements(t.Context(), doc, movements))
			raw, _ := movements.Movements(purchases.Register.Key())
			require.EqualValues(t, tt.wantCost, raw.([]purchases.Movement)[0].Amount)
			require.EqualValues(t, tt.wantLess, raw.([]purchases.Movement)[0].VATAmount)
			debts, _ := movements.Movements(supplier_settlements.Register.Key())
			require.EqualValues(t, 1220, debts.([]supplier_settlements.Movement)[0].Amount)
		})
	}
}
