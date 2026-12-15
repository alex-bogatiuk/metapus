// Package bank_funds tracks деньги на счетах.
package bank_funds

import (
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Movement is one change in the balance of funds.
type Movement struct {
	entity.MovementBase

	OrganizationID id.ID            `db:"organization_id" json:"organizationId" meta:"label:Организация,ref:organization" register:"dimension"`
	BankAccountID  id.ID            `db:"bank_account_id" json:"bankAccountId" meta:"label:Банковский счёт,ref:bank_account" register:"dimension"`
	CurrencyID     id.ID            `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency" register:"dimension"`
	Amount         types.MinorUnits `db:"amount" json:"amount" meta:"label:Сумма" register:"resource,currency=currency_id"`
}

var Register = accumulation.New[Movement](accumulation.Definition{Key: "bank_funds", Table: "reg_bank_funds", Label: "Деньги на счетах", Kind: accumulation.Balances, NonNegative: true,
	RLSDimensions: map[string]string{settlement_parties.OrganizationDimension: "organization_id"},
})
