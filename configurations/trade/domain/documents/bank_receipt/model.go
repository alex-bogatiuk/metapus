// Package bank_receipt defines the поступление на счёт document.
package bank_receipt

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
	Key: "bank_receipt", Name: "BankReceipt", Route: "bank-receipt", Table: "doc_bank_receipts",
	Kind: entity.DocumentKind, Number: entity.NumberRule{Prefix: "ПС"},
	RLSDimensions: map[string]string{"organization": "organization_id"},
}

type BankReceipt struct {
	entity.Document
	Operation      payments.ReceiptOperation `db:"operation" json:"operation" meta:"label:Вид операции" binding:"required"`
	OrganizationID *id.ID                    `db:"organization_id" json:"organizationId,omitempty" meta:"label:Организация,ref:organization"`
	BankAccountID  id.ID                     `db:"bank_account_id" json:"bankAccountId" meta:"label:Банковский счёт,ref:bank_account" binding:"required"`
	CurrencyID     id.ID                     `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency" binding:"required"`
	CounterpartyID *id.ID                    `db:"counterparty_id" json:"counterpartyId,omitempty" meta:"label:Контрагент,ref:counterparty"`
	ContractID     *id.ID                    `db:"contract_id" json:"contractId,omitempty" meta:"label:Договор,ref:contract"`
	Amount         types.MinorUnits          `db:"amount" json:"amount" meta:"label:Сумма"`
}

func (BankReceipt) EntityDefinition() entity.Definition { return Definition }
func (d *BankReceipt) GetDocumentType() string          { return Definition.Name }
func (d *BankReceipt) GetRLSDimensions() map[string]string {
	return settlement_parties.OrganizationDimensions(d.OrganizationID)
}

func (d *BankReceipt) SetOrganizationID(org id.ID)                   { d.OrganizationID = &org }
func (d *BankReceipt) SettlementParties() settlement_parties.Parties { return d.Payment().Parties() }
func (d *BankReceipt) Payment() payments.Header {
	return payments.Header{
		AccountID: d.BankAccountID, Bank: true, Receipt: true, Operation: string(d.Operation),
		OrganizationID: d.OrganizationID, CurrencyID: d.CurrencyID, CounterpartyID: d.CounterpartyID, ContractID: d.ContractID,
		Amount: d.Amount,
	}
}

func (d *BankReceipt) Validate(ctx context.Context) error {
	if err := d.Document.Validate(ctx); err != nil {
		return err
	}
	return d.Payment().Validate()
}

func (d *BankReceipt) CanPost(ctx context.Context) error {
	if err := d.Document.CanPost(ctx); err != nil {
		return err
	}
	return d.Validate(ctx)
}

func (d *BankReceipt) RegisterMovements(_ context.Context, out *accumulation.Movements) error {
	return d.Payment().RegisterMovements(out)
}
