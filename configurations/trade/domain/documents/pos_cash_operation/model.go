// Package pos_cash_operation defines the операция по кассе ККМ document
// (doc_pos_cash_operations): cash deposits (внесение размена) and withdrawals
// (выемка / инкассация) during an open retail shift.
package pos_cash_operation

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/funds"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/retail"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

var Definition = entity.Definition{
	Key: "pos_cash_operation", Name: "PosCashOperation", Route: "pos-cash-operation", Table: "doc_pos_cash_operations",
	Kind: entity.DocumentKind, Number: entity.NumberRule{Prefix: "ОККМ"},
	RLSDimensions: map[string]string{"organization": "organization_id", "pos_register": "pos_register_id"},
}

// PosCashOperation moves cash into or out of a KKM cash register during an open
// retail shift. When CashDeskID is set, the cash moves atomically between the
// main cash desk and the KKM cash register.
type PosCashOperation struct {
	entity.Document
	Operation      retail.CashOperationKind `db:"operation" json:"operation" meta:"label:Вид операции,default:deposit" binding:"required"`
	ShiftID        id.ID                    `db:"shift_id" json:"shiftId" meta:"label:Кассовая смена,ref:retail_shift" binding:"required"`
	PosRegisterID  id.ID                    `db:"pos_register_id" json:"posRegisterId" meta:"label:Касса ККМ,ref:pos_register,readOnly:true"`
	OrganizationID *id.ID                   `db:"organization_id" json:"organizationId,omitempty" meta:"label:Организация,ref:organization,readOnly:true"`
	CurrencyID     id.ID                    `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency,readOnly:true"`
	CashDeskID     *id.ID                   `db:"cash_desk_id" json:"cashDeskId,omitempty" meta:"label:Основная касса,ref:cash_desk"`
	Amount         types.MinorUnits         `db:"amount" json:"amount" meta:"label:Сумма"`
}

func (PosCashOperation) EntityDefinition() entity.Definition { return Definition }

func (d *PosCashOperation) GetDocumentType() string { return Definition.Name }

func (d *PosCashOperation) GetRLSDimensions() map[string]string {
	dims := settlement_parties.OrganizationDimensions(d.OrganizationID)
	if dims != nil && !id.IsNil(d.PosRegisterID) {
		dims["pos_register"] = d.PosRegisterID.String()
	}
	return dims
}

func (d *PosCashOperation) Validate(ctx context.Context) error {
	if err := d.Document.Validate(ctx); err != nil {
		return err
	}
	if !d.Operation.Valid() {
		return apperror.NewValidation("Выберите вид операции (внесение или выемка)").WithDetail("field", "operation")
	}
	if id.IsNil(d.ShiftID) {
		return apperror.NewValidation("Укажите кассовую смену").WithDetail("field", "shiftId")
	}
	if d.CashDeskID != nil && id.IsNil(*d.CashDeskID) {
		return apperror.NewValidation("Укажите корректную основную кассу").WithDetail("field", "cashDeskId")
	}
	if d.Amount <= 0 {
		return apperror.NewValidation("Сумма должна быть больше нуля").WithDetail("field", "amount")
	}
	return nil
}

func (d *PosCashOperation) CanPost(ctx context.Context) error {
	if err := d.Document.CanPost(ctx); err != nil {
		return err
	}
	return d.Validate(ctx)
}

func (d *PosCashOperation) RegisterMovements(_ context.Context, out *accumulation.Movements) error {
	if err := settlement_parties.ValidateOrganizationReference(d.OrganizationID); err != nil {
		return err
	}
	if id.IsNil(d.PosRegisterID) || id.IsNil(d.CurrencyID) {
		return apperror.NewValidation("У операции не заполнены касса ККМ или валюта")
	}
	org := *d.OrganizationID
	posMove := funds.Movement{
		OrganizationID: org,
		Account:        retail.PosAccount(d.PosRegisterID),
		CurrencyID:     d.CurrencyID,
		Amount:         d.Amount,
	}
	if d.Operation == retail.CashDeposit {
		funds.Register.Receipt(out, posMove)
		if d.CashDeskID != nil {
			funds.Register.Expense(out, funds.Movement{
				OrganizationID: org,
				Account:        retail.CashDeskAccount(*d.CashDeskID),
				CurrencyID:     d.CurrencyID,
				Amount:         d.Amount,
			})
		}
	} else {
		funds.Register.Expense(out, posMove)
		if d.CashDeskID != nil {
			funds.Register.Receipt(out, funds.Movement{
				OrganizationID: org,
				Account:        retail.CashDeskAccount(*d.CashDeskID),
				CurrencyID:     d.CurrencyID,
				Amount:         d.Amount,
			})
		}
	}
	return nil
}

var _ accumulation.Source = (*PosCashOperation)(nil)
