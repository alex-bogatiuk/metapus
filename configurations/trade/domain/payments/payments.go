// Package payments holds the rules shared by cash and bank documents.
package payments

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

const (
	CodeInvalidAccount = "TRADE_INVALID_MONEY_ACCOUNT"
	CodeAccountLocked  = "TRADE_MONEY_ACCOUNT_LOCKED"
	CustomerPayment    = "customer_payment"
	CustomerRefund     = "customer_refund"
	SupplierPayment    = "supplier_payment"
	SupplierRefund     = "supplier_refund"
	Other              = "other"
)

// The catalogs money is kept in, by the entity names of their definitions: a
// cash desk or a bank account is the account of the money register.
const (
	CashDesk    = "CashDesk"
	BankAccount = "BankAccount"
	PosRegister = "PosRegister"
)

// Separate enum types let metadata offer only operations of the right direction.
type ReceiptOperation string
type PaymentOperation string

type Identity struct {
	Owner, Currency id.ID
	Number          string
	BIC             *string
}

type Account interface {
	GetID() id.ID
	Identity() Identity
}

func BeforeUpdate[T Account](get func(context.Context, id.ID) (T, error)) func(context.Context, T) error {
	return func(ctx context.Context, edited T) error {
		stored, err := get(ctx, edited.GetID())
		if err != nil {
			return err
		}
		a, b := stored.Identity(), edited.Identity()
		if a.Owner != b.Owner || a.Currency != b.Currency || a.Number != b.Number || (a.BIC == nil) != (b.BIC == nil) || a.BIC != nil && *a.BIC != *b.BIC {
			return apperror.NewBusinessRule(CodeAccountLocked, "Организацию, валюту и реквизиты кассы или счёта нельзя изменить. Заведите новую кассу или счёт")
		}
		return nil
	}
}

type Document interface {
	settlement_parties.DefaultOrganizationDocument
	Payment() Header
	SetAllocation(settlements.Mode, []settlements.Line)
	SetSettlement(Header)
}

type Header struct {
	AccountID, CurrencyID                      id.ID
	OrganizationID, CounterpartyID, ContractID *id.ID
	Bank, Receipt                              bool
	Operation                                  string
	Amount                                     types.MinorUnits
	// Basis, Mode and Allocation tell what the payment settles.
	Basis      entity.TypedRef
	Mode       settlements.Mode
	Allocation []settlements.Line
}

// Side is whose settlements the payment moves; false for one that moves none.
func (h Header) Side() (settlements.Side, bool) {
	switch h.Operation {
	case CustomerPayment, CustomerRefund:
		return settlements.Customers, true
	case SupplierPayment, SupplierRefund:
		return settlements.Suppliers, true
	}
	return 0, false
}

// Refund tells money returned from money paid.
func (h Header) Refund() bool { return h.Operation == CustomerRefund || h.Operation == SupplierRefund }

func (h Header) Parties() settlement_parties.Parties {
	p := settlement_parties.Parties{OrganizationID: h.OrganizationID, CurrencyID: h.CurrencyID, ContractID: h.ContractID}
	if h.CounterpartyID != nil {
		p.CounterpartyID = *h.CounterpartyID
	}
	switch h.Operation {
	case CustomerPayment, CustomerRefund:
		p.ContractKind = settlement_parties.Sale
	case SupplierPayment, SupplierRefund:
		p.ContractKind = settlement_parties.Supply
	}
	return p
}

func (h Header) Validate() error {
	if err := h.validateInput(); err != nil {
		return err
	}
	if err := settlement_parties.ValidateOrganizationReference(h.OrganizationID); err != nil {
		return err
	}
	side, settles := h.Side()
	if settles {
		return settlements.ValidatePayment(side, h.Refund(), h.Amount, h.Allocation)
	}
	if len(h.Allocation) > 0 {
		return apperror.NewValidation("Расшифровка платежа нужна только в расчётах с покупателем или поставщиком").WithDetail("field", "allocation")
	}
	return nil
}

// validateInput runs before resolving the organization from the account.
func (h Header) validateInput() error {
	if h.Amount <= 0 {
		return apperror.NewValidation("Сумма должна быть больше нуля").WithDetail("field", "amount")
	}
	if id.IsNil(h.AccountID) {
		if h.Bank {
			return apperror.NewValidation("Укажите банковский счёт").WithDetail("field", "bankAccountId")
		}
		return apperror.NewValidation("Укажите кассу").WithDetail("field", "cashDeskId")
	}
	if id.IsNil(h.CurrencyID) {
		return apperror.NewValidation("Укажите валюту").WithDetail("field", "currencyId")
	}
	switch {
	case h.Operation == Other:
		if h.ContractID != nil {
			return apperror.NewValidation("Договор указывается только в расчётах с покупателем или поставщиком").WithDetail("field", "contractId")
		}
	case h.Receipt && (h.Operation == CustomerPayment || h.Operation == SupplierRefund),
		!h.Receipt && (h.Operation == SupplierPayment || h.Operation == CustomerRefund):
	default:
		return apperror.NewValidation("Выберите вид операции").WithDetail("field", "operation")
	}
	if h.CounterpartyID == nil && h.Operation != Other || h.CounterpartyID != nil && id.IsNil(*h.CounterpartyID) {
		return apperror.NewValidation("Укажите контрагента").WithDetail("field", "counterpartyId")
	}
	return settlement_parties.ValidateOptionalReferences(nil, h.ContractID)
}

// Account is where the document's money is.
func (h Header) Account() entity.TypedRef {
	if h.Bank {
		return entity.NewTypedRef(BankAccount, h.AccountID)
	}
	return entity.NewTypedRef(CashDesk, h.AccountID)
}

type Reader interface {
	settlement_parties.Reader
	ActiveAccount(ctx context.Context, account id.ID, bank bool) (*Identity, error)
}

// Check locks the account before the organization and contract.
func Check(ctx context.Context, r Reader, d Document) error {
	h := d.Payment()
	if err := h.validateInput(); err != nil {
		return err
	}
	account, err := r.ActiveAccount(ctx, h.AccountID, h.Bank)
	if err != nil {
		return err
	}
	missing, owner, currency := "Выберите действующую кассу", "Касса принадлежит другой организации", "Валюта документа отличается от валюты кассы"
	if h.Bank {
		missing, owner, currency = "Выберите действующий банковский счёт", "Счёт принадлежит другой организации", "Валюта документа отличается от валюты счёта"
	}
	if account == nil {
		return apperror.NewBusinessRule(CodeInvalidAccount, missing)
	}
	if h.OrganizationID == nil || id.IsNil(*h.OrganizationID) {
		d.SetOrganizationID(account.Owner)
	} else if *h.OrganizationID != account.Owner {
		return apperror.NewBusinessRule(CodeInvalidAccount, owner)
	}
	if h.CurrencyID != account.Currency {
		return apperror.NewBusinessRule(CodeInvalidAccount, currency)
	}
	return settlement_parties.Check(ctx, r, d.SettlementParties())
}
