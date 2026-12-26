package payments

import (
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/funds"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_settlements"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
)

func (h Header) RegisterMovements(out *accumulation.Movements) error {
	if err := h.Validate(); err != nil {
		return err
	}
	org := *h.OrganizationID
	m := funds.Movement{OrganizationID: org, Account: h.Account(), CurrencyID: h.CurrencyID, Amount: h.Amount}
	if h.Receipt {
		funds.Register.Receipt(out, m)
	} else {
		funds.Register.Expense(out, m)
	}

	// A payment takes from the balance of each position it settles and a
	// refund adds to it: advances are negative.
	contract := customer_settlements.ContractOf(h.ContractID)
	for _, line := range h.Allocation {
		switch h.Operation {
		case CustomerPayment, CustomerRefund:
			m := customer_settlements.Movement{
				OrganizationID: org, CounterpartyID: *h.CounterpartyID, ContractID: contract, CurrencyID: h.CurrencyID,
				Kind: line.Kind, SettlementDocument: line.SettlementDocument, Amount: line.Amount,
			}
			if h.Refund() {
				customer_settlements.Register.Receipt(out, m)
			} else {
				customer_settlements.Register.Expense(out, m)
			}
		case SupplierPayment, SupplierRefund:
			m := supplier_settlements.Movement{
				OrganizationID: org, CounterpartyID: *h.CounterpartyID, ContractID: contract, CurrencyID: h.CurrencyID,
				Kind: line.Kind, SettlementDocument: line.SettlementDocument, Amount: line.Amount,
			}
			if h.Refund() {
				supplier_settlements.Register.Receipt(out, m)
			} else {
				supplier_settlements.Register.Expense(out, m)
			}
		}
	}
	return nil
}
