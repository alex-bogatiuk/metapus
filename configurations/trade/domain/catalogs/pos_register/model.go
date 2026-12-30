// Package pos_register defines the касса ККМ catalog (cat_pos_registers).
package pos_register

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/payments"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

// Option is the key of the functional option «Розничные продажи».
const Option = "retail"

var Definition = entity.Definition{
	Key: "pos_register", Name: payments.PosRegister, Route: "pos-registers", Table: "cat_pos_registers",
	Kind: entity.CatalogKind, Owner: "organization", Code: entity.CodeRule{Prefix: "ККМ"},
	RLSDimensions: map[string]string{"organization": "owner_id", "pos_register": "id"},
}

// PosRegister is a retail cash register (Касса ККМ) belonging to an organization.
type PosRegister struct {
	entity.Catalog
	entity.Owned
	CurrencyID         id.ID  `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency" binding:"required"`
	WarehouseID        id.ID  `db:"warehouse_id" json:"warehouseId" meta:"label:Склад,ref:warehouse" binding:"required"`
	CashDeskID         *id.ID `db:"cash_desk_id" json:"cashDeskId,omitempty" meta:"label:Основная касса,ref:cash_desk"`
	PriceTypeID        *id.ID `db:"price_type_id" json:"priceTypeId,omitempty" meta:"label:Вид цен,ref:price_type"`
	RetailCustomerID   *id.ID `db:"retail_customer_id" json:"retailCustomerId,omitempty" meta:"label:Розничный покупатель,ref:counterparty"`
	FiscalAccountID    *id.ID `db:"fiscal_account_id" json:"fiscalAccountId,omitempty" meta:"label:CloudKassir,ref:integration_account,copy:false"`
	AcquiringAccountID *id.ID `db:"acquiring_account_id" json:"acquiringAccountId,omitempty" meta:"label:ЮKassa,ref:integration_account,copy:false"`
	FiscalDrive        string `db:"fiscal_drive" json:"fiscalDrive" meta:"label:Номер ФН,copy:false"`
	FiscalINN          string `db:"fiscal_inn" json:"fiscalInn" meta:"label:ИНН пользователя ККТ,copy:false"`
	TaxSystem          string `db:"tax_system" json:"taxSystem" meta:"label:Код СНО CloudKassir"`
	Active             bool   `db:"active" json:"active" meta:"label:Действует,default:true"`
}

func (PosRegister) EntityDefinition() entity.Definition { return Definition }

func (r *PosRegister) GetRLSDimensions() map[string]string {
	return map[string]string{"organization": r.OwnerID.String(), "pos_register": r.ID.String()}
}

func (r *PosRegister) Identity() payments.Identity {
	return payments.Identity{Owner: r.OwnerID, Currency: r.CurrencyID}
}

func (r *PosRegister) Validate(ctx context.Context) error {
	if err := r.Catalog.Validate(ctx); err != nil {
		return err
	}
	if id.IsNil(r.CurrencyID) {
		return apperror.NewValidation("Укажите валюту").WithDetail("field", "currencyId")
	}
	if id.IsNil(r.WarehouseID) {
		return apperror.NewValidation("Укажите склад").WithDetail("field", "warehouseId")
	}
	if r.CashDeskID != nil && id.IsNil(*r.CashDeskID) {
		return apperror.NewValidation("Укажите корректную основную кассу").WithDetail("field", "cashDeskId")
	}
	if r.PriceTypeID != nil && id.IsNil(*r.PriceTypeID) {
		return apperror.NewValidation("Укажите корректный вид цен").WithDetail("field", "priceTypeId")
	}
	if r.RetailCustomerID != nil && id.IsNil(*r.RetailCustomerID) {
		return apperror.NewValidation("Укажите корректного розничного покупателя").WithDetail("field", "retailCustomerId")
	}
	return nil
}
