package money_transfer

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/payments"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/funds"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/posting"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

type stubReader struct {
	accounts map[entity.TypedRef]*payments.Identity
	orgs     map[id.ID]bool
	locked   []entity.TypedRef
}

func (s *stubReader) ActiveAccount(_ context.Context, account id.ID, bank bool) (*payments.Identity, error) {
	kind := payments.CashDesk
	if bank {
		kind = payments.BankAccount
	}
	ref := entity.NewTypedRef(kind, account)
	s.locked = append(s.locked, ref)
	return s.accounts[ref], nil
}

func (s *stubReader) HasActiveOrganization(_ context.Context, org id.ID) (bool, error) {
	return s.orgs[org], nil
}

func (*stubReader) DefaultOrganizations(context.Context) ([]id.ID, error) { return nil, nil }
func (*stubReader) ActiveContract(context.Context, id.ID) (*settlement_parties.Contract, error) {
	return nil, nil
}

func validTransfer(org, cur id.ID, from, to entity.TypedRef, amount types.MinorUnits) *MoneyTransfer {
	doc := &MoneyTransfer{
		Document:       entity.NewDocument(),
		OrganizationID: &org,
		FromAccount:    from,
		ToAccount:      to,
		CurrencyID:     cur,
		Amount:         amount,
	}
	doc.Number = "ПД-1"
	doc.Date = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	return doc
}

func TestValidate(t *testing.T) {
	t.Parallel()
	org, cur := id.New(), id.New()
	cash := entity.NewTypedRef(payments.CashDesk, id.New())
	bank := entity.NewTypedRef(payments.BankAccount, id.New())
	pos := entity.NewTypedRef(payments.PosRegister, id.New())

	tests := []struct {
		name    string
		give    func() *MoneyTransfer
		wantErr string
	}{
		{
			name: "cash to bank valid",
			give: func() *MoneyTransfer { return validTransfer(org, cur, cash, bank, 5000) },
		},
		{
			name: "bank to cash valid",
			give: func() *MoneyTransfer { return validTransfer(org, cur, bank, cash, 5000) },
		},
		{
			name:    "zero amount",
			give:    func() *MoneyTransfer { return validTransfer(org, cur, cash, bank, 0) },
			wantErr: "Сумма должна быть больше нуля",
		},
		{
			name:    "negative amount",
			give:    func() *MoneyTransfer { return validTransfer(org, cur, cash, bank, -100) },
			wantErr: "Сумма должна быть больше нуля",
		},
		{
			name:    "empty from account",
			give:    func() *MoneyTransfer { return validTransfer(org, cur, entity.TypedRef{}, bank, 100) },
			wantErr: "отправителя",
		},
		{
			name:    "empty to account",
			give:    func() *MoneyTransfer { return validTransfer(org, cur, cash, entity.TypedRef{}, 100) },
			wantErr: "получателя",
		},
		{
			name:    "pos register rejected",
			give:    func() *MoneyTransfer { return validTransfer(org, cur, pos, bank, 100) },
			wantErr: "отправителя",
		},
		{
			name:    "same account rejected",
			give:    func() *MoneyTransfer { return validTransfer(org, cur, cash, cash, 100) },
			wantErr: "совпадает с отправителем",
		},
		{
			name:    "missing currency",
			give:    func() *MoneyTransfer { return validTransfer(org, id.Nil(), cash, bank, 100) },
			wantErr: "Укажите валюту",
		},
		{
			name: "missing organization",
			give: func() *MoneyTransfer {
				d := validTransfer(org, cur, cash, bank, 100)
				d.OrganizationID = nil
				return d
			},
			wantErr: "организацию",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := tt.give().Validate(context.Background())
			if tt.wantErr == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tt.wantErr)
			}
		})
	}
}

func TestCheckAndLockOrdering(t *testing.T) {
	t.Parallel()
	org1, org2 := id.New(), id.New()
	rub, usd := id.New(), id.New()
	cash := entity.NewTypedRef(payments.CashDesk, id.New())
	bank := entity.NewTypedRef(payments.BankAccount, id.New())

	t.Run("locks accounts in deterministic order for opposite directions", func(t *testing.T) {
		t.Parallel()
		r1 := &stubReader{
			accounts: map[entity.TypedRef]*payments.Identity{
				cash: {Owner: org1, Currency: rub},
				bank: {Owner: org1, Currency: rub},
			},
			orgs: map[id.ID]bool{org1: true},
		}
		d1 := validTransfer(org1, rub, cash, bank, 1000)
		d1.OrganizationID = nil // resolved from accounts
		require.NoError(t, Check(context.Background(), r1, d1))
		require.NotNil(t, d1.OrganizationID)
		require.Equal(t, org1, *d1.OrganizationID)

		r2 := &stubReader{
			accounts: r1.accounts,
			orgs:     r1.orgs,
		}
		d2 := validTransfer(org1, rub, bank, cash, 1000)
		require.NoError(t, Check(context.Background(), r2, d2))
		require.Equal(t, r1.locked, r2.locked, "opposite transfers must acquire locks in identical order")
		require.Equal(t, []entity.TypedRef{bank, cash}, r1.locked, "BankAccount sorts before CashDesk")
	})

	tests := []struct {
		name     string
		accounts map[entity.TypedRef]*payments.Identity
		orgs     map[id.ID]bool
		doc      func() *MoneyTransfer
		wantErr  string
	}{
		{
			name: "missing from account",
			accounts: map[entity.TypedRef]*payments.Identity{
				bank: {Owner: org1, Currency: rub},
			},
			orgs:    map[id.ID]bool{org1: true},
			doc:     func() *MoneyTransfer { return validTransfer(org1, rub, cash, bank, 100) },
			wantErr: "действующую кассу отправителя",
		},
		{
			name: "missing to account",
			accounts: map[entity.TypedRef]*payments.Identity{
				cash: {Owner: org1, Currency: rub},
			},
			orgs:    map[id.ID]bool{org1: true},
			doc:     func() *MoneyTransfer { return validTransfer(org1, rub, cash, bank, 100) },
			wantErr: "действующий банковский счёт получателя",
		},
		{
			name: "different organizations",
			accounts: map[entity.TypedRef]*payments.Identity{
				cash: {Owner: org1, Currency: rub},
				bank: {Owner: org2, Currency: rub},
			},
			orgs:    map[id.ID]bool{org1: true, org2: true},
			doc:     func() *MoneyTransfer { return validTransfer(org1, rub, cash, bank, 100) },
			wantErr: "разным организациям",
		},
		{
			name: "organization mismatch with header",
			accounts: map[entity.TypedRef]*payments.Identity{
				cash: {Owner: org1, Currency: rub},
				bank: {Owner: org1, Currency: rub},
			},
			orgs:    map[id.ID]bool{org1: true, org2: true},
			doc:     func() *MoneyTransfer { return validTransfer(org2, rub, cash, bank, 100) },
			wantErr: "другой организации",
		},
		{
			name: "from currency mismatch",
			accounts: map[entity.TypedRef]*payments.Identity{
				cash: {Owner: org1, Currency: usd},
				bank: {Owner: org1, Currency: rub},
			},
			orgs:    map[id.ID]bool{org1: true},
			doc:     func() *MoneyTransfer { return validTransfer(org1, rub, cash, bank, 100) },
			wantErr: "валюты кассы отправителя",
		},
		{
			name: "to currency mismatch",
			accounts: map[entity.TypedRef]*payments.Identity{
				cash: {Owner: org1, Currency: rub},
				bank: {Owner: org1, Currency: usd},
			},
			orgs:    map[id.ID]bool{org1: true},
			doc:     func() *MoneyTransfer { return validTransfer(org1, rub, cash, bank, 100) },
			wantErr: "валюты счёта получателя",
		},
		{
			name: "inactive organization",
			accounts: map[entity.TypedRef]*payments.Identity{
				cash: {Owner: org1, Currency: rub},
				bank: {Owner: org1, Currency: rub},
			},
			orgs:    map[id.ID]bool{},
			doc:     func() *MoneyTransfer { return validTransfer(org1, rub, cash, bank, 100) },
			wantErr: "организацию",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := &stubReader{accounts: tt.accounts, orgs: tt.orgs}
			require.ErrorContains(t, Check(context.Background(), r, tt.doc()), tt.wantErr)
		})
	}
}

func TestRegisterMovements(t *testing.T) {
	funds.Register.Schema().BindTypedRefs(func(_ string, _ []string) []string {
		return []string{payments.CashDesk, payments.BankAccount, payments.PosRegister}
	}, nil)
	org, cur := id.New(), id.New()
	cash := entity.NewTypedRef(payments.CashDesk, id.New())
	bank := entity.NewTypedRef(payments.BankAccount, id.New())
	doc := validTransfer(org, cur, cash, bank, 25000)

	movements := &posting.MovementSet{}
	require.NoError(t, (accumulation.Visitor{}).CollectMovements(t.Context(), doc, movements))
	raw, found := movements.Movements(funds.Register.Key())
	require.True(t, found)
	rows, ok := raw.([]funds.Movement)
	require.True(t, ok)
	require.Len(t, rows, 2)
	require.Equal(t, entity.RecordTypeExpense, rows[0].RecordType)
	require.Equal(t, cash, rows[0].Account)
	require.Equal(t, types.MinorUnits(25000), rows[0].Amount)
	require.Equal(t, org, rows[0].OrganizationID)
	require.Equal(t, cur, rows[0].CurrencyID)

	require.Equal(t, entity.RecordTypeReceipt, rows[1].RecordType)
	require.Equal(t, bank, rows[1].Account)
	require.Equal(t, types.MinorUnits(25000), rows[1].Amount)
	require.Equal(t, org, rows[1].OrganizationID)
	require.Equal(t, cur, rows[1].CurrencyID)

	// Determinism: collecting twice produces identical movements.
	repeated := &posting.MovementSet{}
	require.NoError(t, (accumulation.Visitor{}).CollectMovements(t.Context(), doc, repeated))
	raw2, found := repeated.Movements(funds.Register.Key())
	require.True(t, found)
	require.Equal(t, rows, raw2)
}
