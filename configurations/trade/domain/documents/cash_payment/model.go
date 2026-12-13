// Package cash_payment defines the расходный кассовый ордер document.
package cash_payment

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/payments"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

var Definition = entity.Definition{
	Key: "cash_payment", Name: "CashPayment", Route: "cash-payment", Table: "doc_cash_payments",
	Kind: entity.DocumentKind, Number: entity.NumberRule{Prefix: "РКО"},
	RLSDimensions: map[string]string{"organization": "organization_id"},
}

type CashPayment struct {
	entity.Document
	Operation      payments.PaymentOperation `db:"operation" json:"operation" meta:"label:Вид операции" binding:"required"`
	OrganizationID *id.ID                    `db:"organization_id" json:"organizationId,omitempty" meta:"label:Организация,ref:organization"`
	CashDeskID     id.ID                     `db:"cash_desk_id" json:"cashDeskId" meta:"label:Касса,ref:cash_desk" binding:"required"`
	CurrencyID     id.ID                     `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency" binding:"required"`
	CounterpartyID *id.ID                    `db:"counterparty_id" json:"counterpartyId,omitempty" meta:"label:Контрагент,ref:counterparty"`
	ContractID     *id.ID                    `db:"contract_id" json:"contractId,omitempty" meta:"label:Договор,ref:contract"`
	Amount         types.MinorUnits          `db:"amount" json:"amount" meta:"label:Сумма"`
}

func (CashPayment) EntityDefinition() entity.Definition { return Definition }
func (d *CashPayment) GetDocumentType() string          { return Definition.Name }
func (d *CashPayment) GetRLSDimensions() map[string]string {
	return settlement_parties.OrganizationDimensions(d.OrganizationID)
}

func (d *CashPayment) SetOrganizationID(org id.ID)                   { d.OrganizationID = &org }
func (d *CashPayment) SettlementParties() settlement_parties.Parties { return d.Payment().Parties() }
func (d *CashPayment) Payment() payments.Header {
	return payments.Header{
		AccountID: d.CashDeskID, Bank: false, Receipt: false, Operation: string(d.Operation),
		OrganizationID: d.OrganizationID, CurrencyID: d.CurrencyID, CounterpartyID: d.CounterpartyID, ContractID: d.ContractID,
		Amount: d.Amount,
	}
}

func (d *CashPayment) Validate(ctx context.Context) error {
	if err := d.Document.Validate(ctx); err != nil {
		return err
	}
	return d.Payment().Validate()
}

func (d *CashPayment) CanPost(ctx context.Context) error {
	if err := d.Document.CanPost(ctx); err != nil {
		return err
	}
	return d.Validate(ctx)
}

func (d *CashPayment) RegisterMovements(_ context.Context, out *accumulation.Movements) error {
	return d.Payment().RegisterMovements(out)
}
