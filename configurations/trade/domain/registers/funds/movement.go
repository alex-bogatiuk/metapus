// Package funds is the money register (Деньги): how much an organization has
// at each cash desk and bank account, by currency. Cash and bank documents
// move it; no place goes below zero.
package funds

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

	OrganizationID id.ID `db:"organization_id" json:"organizationId" meta:"label:Организация,ref:organization" register:"dimension"`
	// Account is where the money is: a cash desk, a bank account or a KKM cash register.
	Account    entity.TypedRef  `db:"account" json:"account" meta:"label:Касса или счёт,refs:cash_desk|bank_account|pos_register" register:"dimension"`
	CurrencyID id.ID            `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency" register:"dimension"`
	Amount     types.MinorUnits `db:"amount" json:"amount" meta:"label:Сумма" register:"resource,currency=currency_id"`
}

// Register is the money register (reg_funds_movements, reg_funds_balances).
var Register = accumulation.New[Movement](accumulation.Definition{
	Key: "funds", Label: "Деньги", Table: "reg_funds", Kind: accumulation.Balances, NonNegative: true,
	RLSDimensions: map[string]string{settlement_parties.OrganizationDimension: "organization_id"},
})
