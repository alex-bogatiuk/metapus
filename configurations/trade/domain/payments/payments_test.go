package payments_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/bank_payment"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/bank_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/cash_payment"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/cash_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/payments"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/funds"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/posting"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
)

type document interface {
	payments.Document
	posting.Postable
	Validate(context.Context) error
}

var documentDate = time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC)

func model(h payments.Header) document {
	base := entity.NewDocument()
	base.Date = documentDate
	receipt, payment := payments.ReceiptOperation(h.Operation), payments.PaymentOperation(h.Operation)
	switch {
	case h.Bank && h.Receipt:
		return &bank_receipt.BankReceipt{Document: base, Operation: receipt, BankAccountID: h.AccountID, OrganizationID: h.OrganizationID, CurrencyID: h.CurrencyID, CounterpartyID: h.CounterpartyID, ContractID: h.ContractID, Amount: h.Amount, Allocation: h.Allocation}
	case h.Bank:
		return &bank_payment.BankPayment{Document: base, Operation: payment, BankAccountID: h.AccountID, OrganizationID: h.OrganizationID, CurrencyID: h.CurrencyID, CounterpartyID: h.CounterpartyID, ContractID: h.ContractID, Amount: h.Amount, Allocation: h.Allocation}
	case h.Receipt:
		return &cash_receipt.CashReceipt{Document: base, Operation: receipt, CashDeskID: h.AccountID, OrganizationID: h.OrganizationID, CurrencyID: h.CurrencyID, CounterpartyID: h.CounterpartyID, ContractID: h.ContractID, Amount: h.Amount, Allocation: h.Allocation}
	default:
		return &cash_payment.CashPayment{Document: base, Operation: payment, CashDeskID: h.AccountID, OrganizationID: h.OrganizationID, CurrencyID: h.CurrencyID, CounterpartyID: h.CounterpartyID, ContractID: h.ContractID, Amount: h.Amount, Allocation: h.Allocation}
	}
}

func header(bank, receipt bool) payments.Header {
	op := payments.SupplierPayment
	if receipt {
		op = payments.CustomerPayment
	}
	return payments.Header{
		Bank: bank, Receipt: receipt, AccountID: id.New(), CurrencyID: id.New(), OrganizationID: new(id.New()), CounterpartyID: new(id.New()), ContractID: new(id.New()), Amount: 123, Operation: op,
		Allocation: []settlements.Line{{Kind: settlements.Debt, Amount: 100}, {Kind: settlements.Advance, Amount: 23}},
	}
}

type countingReader struct {
	payments.Reader
	calls int
}

func (r *countingReader) ActiveAccount(context.Context, id.ID, bool) (*payments.Identity, error) {
	r.calls++
	return nil, nil
}

func invalidPayments(t *testing.T, check func(*testing.T, document)) {
	tests := []struct {
		name string
		give func(*payments.Header)
	}{
		{"zero", func(h *payments.Header) { h.Amount = 0 }},
		{"negative", func(h *payments.Header) { h.Amount = -1 }},
		{"account", func(h *payments.Header) { h.AccountID = id.Nil() }},
		{"currency", func(h *payments.Header) { h.CurrencyID = id.Nil() }},
		{"direction", func(h *payments.Header) { h.Receipt = !h.Receipt }},
		{"missing party", func(h *payments.Header) { h.CounterpartyID = nil }},
		{"missing refund party", func(h *payments.Header) {
			h.CounterpartyID = nil
			h.Operation = payments.CustomerRefund
			if h.Receipt {
				h.Operation = payments.SupplierRefund
			}
		}},
		{"zero party", func(h *payments.Header) { h.CounterpartyID = new(id.Nil()) }},
		{"other with contract", func(h *payments.Header) { h.Operation = payments.Other }},
		{"zero contract", func(h *payments.Header) { h.ContractID = new(id.Nil()) }},
	}
	for _, bank := range []bool{false, true} {
		for _, receipt := range []bool{false, true} {
			for _, tt := range tests {
				h := header(bank, receipt)
				tt.give(&h)
				d := model(h)
				t.Run(d.GetDocumentType()+"/"+tt.name, func(t *testing.T) { check(t, d) })
			}
		}
	}
}

func TestValidatePayments(t *testing.T) {
	check := func(t *testing.T, d document) {
		err := d.Validate(t.Context())
		require.Equal(t, 400, apperror.GetHTTPStatus(err))
		require.EqualError(t, d.CanPost(t.Context()), err.Error())
	}
	invalidPayments(t, check)
	for _, bank := range []bool{false, true} {
		for _, receipt := range []bool{false, true} {
			for _, give := range []func(*payments.Header){
				func(h *payments.Header) { h.Operation, h.ContractID = payments.Other, nil },
				func(h *payments.Header) { h.Allocation = h.Allocation[:1] },
				func(h *payments.Header) { h.Allocation = nil },
			} {
				h := header(bank, receipt)
				give(&h)
				check(t, model(h))
			}
			h := header(bank, receipt)
			h.OrganizationID = nil
			d := model(h)
			check(t, d)
			require.Error(t, (accumulation.Visitor{}).CollectMovements(t.Context(), d, &posting.MovementSet{}))
		}
	}
}

func TestCheckValidatesBeforeReading(t *testing.T) {
	invalidPayments(t, func(t *testing.T, d document) {
		r := new(countingReader)
		require.Equal(t, 400, apperror.GetHTTPStatus(payments.Check(t.Context(), r, d)))
		require.Zero(t, r.calls)
	})
}

func TestPaymentMovements(t *testing.T) {
	// The server binds the declared keys to entity names when it installs the
	// register.
	funds.Register.Schema().BindTypedRefs(func(_ string, keys []string) []string {
		require.Equal(t, []string{"cash_desk", "bank_account", "pos_register"}, keys)
		return []string{payments.CashDesk, payments.BankAccount, payments.PosRegister}
	}, nil)
	tests := []struct {
		op         string
		receipt    bool
		settlement string
		refund     bool
	}{
		{"customer_payment", true, "customer_settlements", false}, {"supplier_refund", true, "supplier_settlements", true}, {"other", true, "", false},
		{"supplier_payment", false, "supplier_settlements", false}, {"customer_refund", false, "customer_settlements", true}, {"other", false, "", false},
	}
	for _, bank := range []bool{false, true} {
		for _, tt := range tests {
			h := header(bank, tt.receipt)
			h.Operation = tt.op
			if tt.settlement == "" {
				h.ContractID, h.Allocation = nil, nil
			}
			d := model(h)
			t.Run(d.GetDocumentType()+"/"+tt.op, func(t *testing.T) {
				require.NoError(t, d.CanPost(t.Context()))
				var first, again posting.MovementSet
				for _, set := range []*posting.MovementSet{&first, &again} {
					require.NoError(t, (accumulation.Visitor{}).CollectMovements(t.Context(), d, set))
				}
				require.Equal(t, first.Registers(), again.Registers())
				assertRows := func(key string, want any) {
					t.Helper()
					for _, set := range []*posting.MovementSet{&first, &again} {
						rows, ok := set.Movements(key)
						require.True(t, ok)
						require.Equal(t, want, rows)
					}
				}
				b := entity.MovementBase{RecorderID: d.GetID(), RecorderType: d.GetDocumentType(), RecorderVersion: 1, Period: documentDate, RecordType: entity.RecordTypeExpense}
				if tt.receipt {
					b.RecordType = entity.RecordTypeReceipt
				}
				account := entity.NewTypedRef(payments.CashDesk, h.AccountID)
				if bank {
					account = entity.NewTypedRef(payments.BankAccount, h.AccountID)
				}
				assertRows("funds", []funds.Movement{{MovementBase: b, OrganizationID: *h.OrganizationID, Account: account, CurrencyID: h.CurrencyID, Amount: h.Amount}})
				if tt.settlement == "" {
					require.Len(t, first.Registers(), 1)
					return
				}
				require.Len(t, first.Registers(), 2)
				b.RecordType = entity.RecordTypeExpense
				if tt.refund {
					b.RecordType = entity.RecordTypeReceipt
				}
				if tt.settlement == "customer_settlements" {
					assertRows(tt.settlement, []customer_settlements.Movement{
						{MovementBase: b, OrganizationID: *h.OrganizationID, CounterpartyID: *h.CounterpartyID, ContractID: *h.ContractID, CurrencyID: h.CurrencyID, Kind: settlements.Debt, Amount: 100},
						{MovementBase: b, OrganizationID: *h.OrganizationID, CounterpartyID: *h.CounterpartyID, ContractID: *h.ContractID, CurrencyID: h.CurrencyID, Kind: settlements.Advance, Amount: 23},
					})
				} else {
					assertRows(tt.settlement, []supplier_settlements.Movement{
						{MovementBase: b, OrganizationID: *h.OrganizationID, CounterpartyID: *h.CounterpartyID, ContractID: *h.ContractID, CurrencyID: h.CurrencyID, Kind: settlements.Debt, Amount: 100},
						{MovementBase: b, OrganizationID: *h.OrganizationID, CounterpartyID: *h.CounterpartyID, ContractID: *h.ContractID, CurrencyID: h.CurrencyID, Kind: settlements.Advance, Amount: 23},
					})
				}
			})
		}
	}
}
