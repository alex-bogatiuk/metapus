package goods_issue

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/sales"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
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
		give GoodsIssue
		want string
	}{
		{name: "missing organization", want: "Укажите организацию"},
		{name: "zero organization", give: GoodsIssue{OrganizationID: new(id.Nil())}, want: "Укажите организацию"},
		{name: "zero contract", give: GoodsIssue{OrganizationID: new(id.New()), ContractID: new(id.Nil())}, want: "Укажите договор"},
		{name: "zero payer", give: GoodsIssue{OrganizationID: new(id.New()), PayerID: new(id.Nil())}, want: "Укажите плательщика"},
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
			doc := GoodsIssue{CustomerID: customer, PayerID: tt.give}
			require.Equal(t, tt.want, doc.EffectivePayerID())
		})
	}
}

// bindSettlementDocuments names the settlement documents as the server does
// when it installs the register.
func bindSettlementDocuments() {
	customer_settlements.Register.Schema().BindTypedRefs(func(string, []string) []string {
		return []string{settlements.GoodsIssue, settlements.CustomerOrder}
	}, nil)
}

func TestRegisterMovementsForSettlements(t *testing.T) {
	bindSettlementDocuments()
	organization, counterparty, contract, currency := id.New(), id.New(), id.New(), id.New()
	doc := &GoodsIssue{
		Document: entity.NewDocument(), OrganizationID: &organization, CustomerID: id.New(), PayerID: &counterparty, ContractID: &contract,
		CurrencyID: currency, WarehouseID: new(id.New()),
		Goods:      []GoodsLine{{ItemID: id.New(), Quantity: 1000, Amount: 123, Total: 123}, {ItemID: id.New(), Quantity: 1000, Amount: 456, Total: 456}},
		Prepayment: []PrepaymentLine{{CustomerOrderID: new(id.New()), Amount: 100}, {Amount: 50}},
	}
	movements := &posting.MovementSet{}
	err := (accumulation.Visitor{}).CollectMovements(t.Context(), doc, movements)
	require.NoError(t, err)
	raw, found := movements.Movements(customer_settlements.Register.Key())
	require.True(t, found)
	movement := func(record entity.RecordType, kind settlements.Kind, document entity.TypedRef, amount types.MinorUnits) customer_settlements.Movement {
		return customer_settlements.Movement{
			MovementBase: entity.MovementBase{
				RecorderID: doc.ID, RecorderType: doc.GetDocumentType(), RecorderVersion: 1, Period: doc.Date, RecordType: record,
			},
			OrganizationID: organization, CounterpartyID: counterparty, ContractID: contract, CurrencyID: currency,
			Kind: kind, SettlementDocument: document, Amount: amount,
		}
	}
	issue, order := entity.NewTypedRef(settlements.GoodsIssue, doc.ID), entity.NewTypedRef(settlements.CustomerOrder, *doc.Prepayment[0].CustomerOrderID)
	want := []customer_settlements.Movement{
		movement(entity.RecordTypeReceipt, settlements.Debt, issue, 579),
		movement(entity.RecordTypeExpense, settlements.Debt, issue, 100), movement(entity.RecordTypeReceipt, settlements.Advance, order, 100),
		movement(entity.RecordTypeExpense, settlements.Debt, issue, 50), movement(entity.RecordTypeReceipt, settlements.Advance, entity.TypedRef{}, 50),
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
	_, found = empty.Movements(customer_settlements.Register.Key())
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
			doc := &GoodsIssue{
				Document: entity.NewDocument(), OrganizationID: tt.give,
				Goods: []GoodsLine{{ItemID: id.New(), Quantity: 1000, Amount: 123}},
			}
			err := (accumulation.Visitor{}).CollectMovements(t.Context(), doc, &posting.MovementSet{})
			require.ErrorContains(t, err, "Укажите организацию")
			require.Equal(t, 400, apperror.GetHTTPStatus(err))
		})
	}
}

// The customer owes the total, the revenue is without the tax.
func TestRegisterMovementsKeepVATApart(t *testing.T) {
	bindSettlementDocuments()
	doc := &GoodsIssue{
		Document: entity.NewDocument(), OrganizationID: new(id.New()), CustomerID: id.New(), CurrencyID: id.New(), WarehouseID: new(id.New()),
		Goods: []GoodsLine{{ItemID: id.New(), Quantity: 1000, Amount: 1220, VATAmount: 220, Total: 1220}},
	}
	movements := &posting.MovementSet{}
	require.NoError(t, (accumulation.Visitor{}).CollectMovements(t.Context(), doc, movements))
	raw, _ := movements.Movements(sales.Register.Key())
	require.EqualValues(t, 1000, raw.([]sales.Movement)[0].Revenue)
	require.EqualValues(t, 220, raw.([]sales.Movement)[0].VATAmount)
	require.Equal(t, *doc.OrganizationID, raw.([]sales.Movement)[0].OrganizationID)
	debts, _ := movements.Movements(customer_settlements.Register.Key())
	require.EqualValues(t, 1220, debts.([]customer_settlements.Movement)[0].Amount)
}
