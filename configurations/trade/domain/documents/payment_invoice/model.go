// Package payment_invoice defines a request for payment. Only the subsequent
// bank receipt records money and changes the customer's settlements.
package payment_invoice

import (
	"context"
	"strings"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/bank_receipt"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/payments"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

var Definition = entity.Definition{
	Key: "payment_invoice", Name: "PaymentInvoice", Route: "payment-invoice", Table: "doc_payment_invoices",
	Kind: entity.DocumentKind, Number: entity.NumberRule{Prefix: "СО"},
	RLSDimensions: map[string]string{"organization": "organization_id"},
}

type Invoice struct {
	entity.Document
	Basis          entity.TypedRef  `db:"basis" json:"basis" meta:"label:Основание,refs:goods_issue|customer_order|work_order,copy:false"`
	OrganizationID *id.ID           `db:"organization_id" json:"organizationId,omitempty" meta:"label:Организация,ref:organization"`
	BankAccountID  id.ID            `db:"bank_account_id" json:"bankAccountId" meta:"label:Банковский счёт,ref:bank_account" binding:"required"`
	CounterpartyID id.ID            `db:"counterparty_id" json:"counterpartyId" meta:"label:Плательщик,ref:counterparty" binding:"required"`
	ContractID     *id.ID           `db:"contract_id" json:"contractId,omitempty" meta:"label:Договор,ref:contract"`
	CurrencyID     id.ID            `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency" binding:"required"`
	Purpose        string           `db:"purpose" json:"purpose" meta:"label:За что выставлен счёт" binding:"required"`
	Amount         types.MinorUnits `db:"amount" json:"amount" meta:"label:К оплате"`
}

func (Invoice) EntityDefinition() entity.Definition { return Definition }
func (*Invoice) GetDocumentType() string            { return Definition.Name }
func (d *Invoice) GetRLSDimensions() map[string]string {
	return settlement_parties.OrganizationDimensions(d.OrganizationID)
}
func (d *Invoice) SetOrganizationID(org id.ID) { d.OrganizationID = &org }
func (d *Invoice) SettlementParties() settlement_parties.Parties {
	return settlement_parties.Parties{OrganizationID: d.OrganizationID, CounterpartyID: d.CounterpartyID, ContractID: d.ContractID, CurrencyID: d.CurrencyID, ContractKind: settlement_parties.Sale}
}
func (d *Invoice) Validate(ctx context.Context) error {
	if err := d.Document.Validate(ctx); err != nil {
		return err
	}
	if d.Amount <= 0 || d.Amount > 999999999999 || id.IsNil(d.BankAccountID) || id.IsNil(d.CurrencyID) || id.IsNil(d.CounterpartyID) || d.OrganizationID == nil || strings.TrimSpace(d.Purpose) == "" || len([]rune(d.Purpose)) > 500 {
		return apperror.NewValidation("Проверьте реквизиты, назначение и положительную сумму счёта")
	}
	if err := d.Basis.Validate(); err != nil {
		return apperror.NewValidation("Проверьте основание")
	}
	switch d.Basis.Type {
	case "", settlements.WorkOrder, settlements.GoodsIssue, settlements.CustomerOrder:
		return nil
	}
	return apperror.NewValidation("Неверный вид основания")
}
func (d *Invoice) CanPost(ctx context.Context) error {
	if err := d.Document.CanPost(ctx); err != nil {
		return err
	}
	return d.Validate(ctx)
}
func (*Invoice) RegisterMovements(context.Context, *accumulation.Movements) error { return nil }

func (d *Invoice) Fill(from *bank_receipt.BankReceipt, purpose string) {
	d.OrganizationID, d.CounterpartyID, d.ContractID, d.CurrencyID = from.OrganizationID, *from.CounterpartyID, from.ContractID, from.CurrencyID
	d.Amount, d.Purpose = from.Amount, purpose
}

// Receipt fixes the target even when other invoices also await payment.
// A direct invoice is an unallocated advance. Work orders choose debt or
// advance under the posting lock in open_items.
func (d *Invoice) Receipt(amount types.MinorUnits) *bank_receipt.BankReceipt {
	p := &bank_receipt.BankReceipt{Document: entity.NewDocument(), Basis: d.Basis, Operation: payments.CustomerPayment, OrganizationID: d.OrganizationID, BankAccountID: d.BankAccountID, CounterpartyID: &d.CounterpartyID, ContractID: d.ContractID, CurrencyID: d.CurrencyID, Amount: amount, AllocationMode: settlements.Auto}
	if d.Basis.Type != settlements.WorkOrder {
		kind := settlements.Advance
		if d.Basis.Type == settlements.GoodsIssue {
			kind = settlements.Debt
		}
		p.SetAllocation(settlements.Manual, []settlements.Line{{LineID: id.New(), LineNo: 1, Kind: kind, SettlementDocument: d.Basis, Amount: amount}})
	}
	return p
}
