// Package customer_settlements keeps balances by organization, counterparty,
// contract, document currency and the document settled. The goods issue records the payer's debt.
package customer_settlements

import (
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Movement is one change in the balance of a settlement.
type Movement struct {
	entity.MovementBase

	OrganizationID id.ID `db:"organization_id" json:"organizationId" meta:"label:Организация,ref:organization" register:"dimension"`
	CounterpartyID id.ID `db:"counterparty_id" json:"counterpartyId" meta:"label:Плательщик,ref:counterparty" register:"dimension"`
	ContractID     id.ID `db:"contract_id" json:"contractId" meta:"label:Договор,ref:contract" register:"dimension,optional"`
	CurrencyID     id.ID `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency" register:"dimension"`
	// Kind and SettlementDocument are the position (settlements.Position).
	Kind               settlements.Kind `db:"kind" json:"kind" meta:"label:Тип расчётов" register:"dimension"`
	SettlementDocument entity.TypedRef  `db:"settlement_document" json:"settlementDocument" meta:"label:Документ расчётов,refs:goods_issue|customer_order|work_order" register:"dimension,optional"`
	Amount             types.MinorUnits `db:"amount" json:"amount" meta:"label:Сумма" register:"resource,currency=currency_id"`
}

// Register holds debts as positive balances and advances as negative balances;
// open_items keeps a paid debt and a spent advance from crossing zero.
var Register = accumulation.New[Movement](accumulation.Definition{
	Key: "customer_settlements", Label: "Расчёты с покупателями", Table: "reg_customer_settlements", Kind: accumulation.Balances,
	RLSDimensions: map[string]string{settlement_parties.OrganizationDimension: "organization_id"},
})

// ContractOf is the contract a reference names, none for settlements without one.
func ContractOf(contract *id.ID) id.ID {
	if contract == nil {
		return id.Nil()
	}
	return *contract
}
