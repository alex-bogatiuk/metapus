package payments

import (
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/bank_funds"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/cash_funds"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_settlements"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
)

func (h Header) RegisterMovements(out *accumulation.Movements) error {
	if err := h.Validate(); err != nil {
		return err
	}
	org := *h.OrganizationID
	if h.Bank {
		m := bank_funds.Movement{OrganizationID: org, BankAccountID: h.AccountID, CurrencyID: h.CurrencyID, Amount: h.Amount}
		if h.Receipt {
			bank_funds.Register.Receipt(out, m)
		} else {
			bank_funds.Register.Expense(out, m)
		}
	} else {
		m := cash_funds.Movement{OrganizationID: org, CashDeskID: h.AccountID, CurrencyID: h.CurrencyID, Amount: h.Amount}
		if h.Receipt {
			cash_funds.Register.Receipt(out, m)
		} else {
			cash_funds.Register.Expense(out, m)
		}
	}

	// Payments reduce debt. Refunds reduce advances, which are negative debts.
	contract := customer_settlements.ContractOf(h.ContractID)
	switch h.Operation {
	case CustomerPayment, CustomerRefund:
		m := customer_settlements.Movement{OrganizationID: org, CounterpartyID: *h.CounterpartyID, ContractID: contract, CurrencyID: h.CurrencyID, Amount: h.Amount}
		if h.Operation == CustomerPayment {
			customer_settlements.Register.Expense(out, m)
		} else {
			customer_settlements.Register.Receipt(out, m)
		}
	case SupplierPayment, SupplierRefund:
		m := supplier_settlements.Movement{OrganizationID: org, CounterpartyID: *h.CounterpartyID, ContractID: contract, CurrencyID: h.CurrencyID, Amount: h.Amount}
		if h.Operation == SupplierPayment {
			supplier_settlements.Register.Expense(out, m)
		} else {
			supplier_settlements.Register.Receipt(out, m)
		}
	}
	return nil
}
