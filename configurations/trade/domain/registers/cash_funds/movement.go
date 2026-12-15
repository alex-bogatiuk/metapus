// Package cash_funds tracks деньги в кассах.
package cash_funds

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
	CashDeskID     id.ID            `db:"cash_desk_id" json:"cashDeskId" meta:"label:Касса,ref:cash_desk" register:"dimension"`
	CurrencyID     id.ID            `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency" register:"dimension"`
	Amount         types.MinorUnits `db:"amount" json:"amount" meta:"label:Сумма" register:"resource,currency=currency_id"`
}

var Register = accumulation.New[Movement](accumulation.Definition{Key: "cash_funds", Table: "reg_cash_funds", Label: "Деньги в кассах", Kind: accumulation.Balances, NonNegative: true,
	RLSDimensions: map[string]string{settlement_parties.OrganizationDimension: "organization_id"},
})
