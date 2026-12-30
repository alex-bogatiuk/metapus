// Package money_transfer defines the перемещение денег document
// (doc_money_transfers): moving money between cash desks and bank accounts of
// one organization in one currency (e.g. depositing cash revenue to a bank
// account, withdrawing cash from a bank account, or moving funds between two
// cash desks or two bank accounts).
package money_transfer

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/payments"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/funds"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Definition is shared by persistence, service, registration and wire contracts.
var Definition = entity.Definition{
	Key: "money_transfer", Name: "MoneyTransfer", Route: "money-transfer", Table: "doc_money_transfers",
	Kind: entity.DocumentKind, Number: entity.NumberRule{Prefix: "ПД"},
	RLSDimensions: map[string]string{settlement_parties.OrganizationDimension: "organization_id"},
}

// MoneyTransfer moves funds from one cash desk or bank account to another
// within the same organization and currency.
type MoneyTransfer struct {
	entity.Document
	OrganizationID *id.ID           `db:"organization_id" json:"organizationId,omitempty" meta:"label:Организация,ref:organization"`
	FromAccount    entity.TypedRef  `db:"from_account" json:"fromAccount" meta:"label:Откуда,refs:cash_desk|bank_account" binding:"required"`
	ToAccount      entity.TypedRef  `db:"to_account" json:"toAccount" meta:"label:Куда,refs:cash_desk|bank_account" binding:"required"`
	CurrencyID     id.ID            `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency" binding:"required"`
	Amount         types.MinorUnits `db:"amount" json:"amount" meta:"label:Сумма"`
}

func (MoneyTransfer) EntityDefinition() entity.Definition { return Definition }

func (d *MoneyTransfer) GetDocumentType() string { return Definition.Name }

func (d *MoneyTransfer) GetRLSDimensions() map[string]string {
	return settlement_parties.OrganizationDimensions(d.OrganizationID)
}

// SettlementParties returns the organization checked at save and posting.
func (d *MoneyTransfer) SettlementParties() settlement_parties.Parties {
	return settlement_parties.Parties{OrganizationID: d.OrganizationID, CurrencyID: d.CurrencyID}
}

// SetOrganizationID sets the organization resolved from the accounts.
func (d *MoneyTransfer) SetOrganizationID(org id.ID) { d.OrganizationID = &org }

func (d *MoneyTransfer) validateInput() error {
	if d.Amount <= 0 {
		return apperror.NewValidation("Сумма должна быть больше нуля").WithDetail("field", "amount")
	}
	if !validAccount(d.FromAccount) {
		return apperror.NewValidation("Укажите кассу или счёт отправителя").WithDetail("field", "fromAccount")
	}
	if !validAccount(d.ToAccount) {
		return apperror.NewValidation("Укажите кассу или счёт получателя").WithDetail("field", "toAccount")
	}
	if d.FromAccount == d.ToAccount {
		return apperror.NewValidation("Касса или счёт получателя совпадает с отправителем").WithDetail("field", "toAccount")
	}
	if id.IsNil(d.CurrencyID) {
		return apperror.NewValidation("Укажите валюту").WithDetail("field", "currencyId")
	}
	return nil
}

func validAccount(ref entity.TypedRef) bool {
	if id.IsNil(ref.ID) {
		return false
	}
	return ref.Type == payments.CashDesk || ref.Type == payments.BankAccount
}

func isBank(ref entity.TypedRef) bool { return ref.Type == payments.BankAccount }

// Validate checks pure invariants without database access.
func (d *MoneyTransfer) Validate(ctx context.Context) error {
	if err := d.Document.Validate(ctx); err != nil {
		return err
	}
	if err := d.validateInput(); err != nil {
		return err
	}
	return settlement_parties.ValidateOrganizationReference(d.OrganizationID)
}

// CanPost validates the document before posting; balance sufficiency is
// enforced by the non-negative funds register.
func (d *MoneyTransfer) CanPost(ctx context.Context) error {
	if err := d.Document.CanPost(ctx); err != nil {
		return err
	}
	return d.Validate(ctx)
}

// RegisterMovements debits FromAccount and credits ToAccount in funds.
func (d *MoneyTransfer) RegisterMovements(ctx context.Context, out *accumulation.Movements) error {
	if err := d.Validate(ctx); err != nil {
		return err
	}
	org := *d.OrganizationID
	funds.Register.Expense(out, funds.Movement{
		OrganizationID: org, Account: d.FromAccount, CurrencyID: d.CurrencyID, Amount: d.Amount,
	})
	funds.Register.Receipt(out, funds.Movement{
		OrganizationID: org, Account: d.ToAccount, CurrencyID: d.CurrencyID, Amount: d.Amount,
	})
	return nil
}

// Check locks both accounts in deterministic sorted order to prevent deadlocks
// on concurrent opposite-direction transfers, verifies they are active, belong
// to the same organization and match the document's currency, and verifies the
// organization itself.
func Check(ctx context.Context, r payments.Reader, d *MoneyTransfer) error {
	if err := d.validateInput(); err != nil {
		return err
	}
	if d.OrganizationID != nil && id.IsNil(*d.OrganizationID) {
		return apperror.NewValidation("Укажите организацию").WithDetail("field", "organizationId")
	}

	// Sort accounts deterministically before taking FOR SHARE locks.
	first, second := d.FromAccount, d.ToAccount
	swapped := accountLess(second, first)
	if swapped {
		first, second = second, first
	}
	firstInfo, err := r.ActiveAccount(ctx, first.ID, isBank(first))
	if err != nil {
		return err
	}
	secondInfo, err := r.ActiveAccount(ctx, second.ID, isBank(second))
	if err != nil {
		return err
	}
	fromInfo, toInfo := firstInfo, secondInfo
	if swapped {
		fromInfo, toInfo = secondInfo, firstInfo
	}

	if fromInfo == nil {
		return apperror.NewBusinessRule(payments.CodeInvalidAccount, missingMessage(d.FromAccount, true))
	}
	if toInfo == nil {
		return apperror.NewBusinessRule(payments.CodeInvalidAccount, missingMessage(d.ToAccount, false))
	}
	if fromInfo.Owner != toInfo.Owner {
		return apperror.NewBusinessRule(payments.CodeInvalidAccount, "Кассы или счета отправителя и получателя принадлежат разным организациям")
	}
	if d.OrganizationID == nil {
		d.SetOrganizationID(fromInfo.Owner)
	} else if *d.OrganizationID != fromInfo.Owner {
		return apperror.NewBusinessRule(payments.CodeInvalidAccount, "Кассы или счета принадлежат другой организации")
	}
	if d.CurrencyID != fromInfo.Currency {
		return apperror.NewBusinessRule(payments.CodeInvalidAccount, currencyMessage(d.FromAccount, true))
	}
	if d.CurrencyID != toInfo.Currency {
		return apperror.NewBusinessRule(payments.CodeInvalidAccount, currencyMessage(d.ToAccount, false))
	}
	return settlement_parties.Check(ctx, r, d.SettlementParties())
}

func accountLess(a, b entity.TypedRef) bool {
	if a.Type != b.Type {
		return a.Type < b.Type
	}
	return a.ID.String() < b.ID.String()
}

func missingMessage(ref entity.TypedRef, from bool) string {
	role := "получателя"
	if from {
		role = "отправителя"
	}
	if isBank(ref) {
		return "Выберите действующий банковский счёт " + role
	}
	return "Выберите действующую кассу " + role
}

func currencyMessage(ref entity.TypedRef, from bool) string {
	role := "получателя"
	if from {
		role = "отправителя"
	}
	if isBank(ref) {
		return "Валюта документа отличается от валюты счёта " + role
	}
	return "Валюта документа отличается от валюты кассы " + role
}

var (
	_ accumulation.Source                            = (*MoneyTransfer)(nil)
	_ settlement_parties.DefaultOrganizationDocument = (*MoneyTransfer)(nil)
)
