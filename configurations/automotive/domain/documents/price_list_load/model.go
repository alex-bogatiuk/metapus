// Package price_list_load is the document of a loaded price list (Загрузка
// прайс-листа): who loaded what, when and at which rate. The processing
// load_price_list writes it with the offers in one transaction, under the ID
// of its run; users only read it.
package price_list_load

import (
	"context"

	"github.com/shopspring/decimal"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

// Definition is shared by persistence, service, registration and wire contracts.
var Definition = entity.Definition{
	Key: "price_list_load", Name: "PriceListLoad", Route: "price-list-loads", Table: "doc_price_list_loads",
	Kind: entity.DocumentKind, Number: entity.NumberRule{Prefix: "ПЛ"},
}

// Mode is what a load does with the supplier's other offers.
type Mode string

const (
	// Replace deletes the offers the price list does not name.
	Replace Mode = "replace"
	// Update keeps them.
	Update Mode = "update"
)

// PriceListLoad is one loaded price list.
type PriceListLoad struct {
	entity.Document
	SupplierID id.ID `db:"supplier_id" json:"supplierId" meta:"label:Поставщик,ref:counterparty" binding:"required"`
	CurrencyID id.ID `db:"currency_id" json:"currencyId" meta:"label:Валюта прайса,ref:currency" binding:"required"`
	// Rate is the price of one unit of the currency in the accounting currency.
	Rate     decimal.Decimal `db:"rate" json:"rate" meta:"label:Курс"`
	Author   string          `db:"author" json:"author" meta:"label:Загрузил"`
	FileName string          `db:"file_name" json:"fileName" meta:"label:Файл"`
	Mode     Mode            `db:"mode" json:"mode" meta:"label:Режим" binding:"required,oneof=replace update"`
	Lines    int             `db:"lines" json:"lines" meta:"label:Строк в файле"`
	Added    int             `db:"added" json:"added" meta:"label:Новых предложений"`
	Changed  int             `db:"changed" json:"changed" meta:"label:Изменено"`
	Same     int             `db:"same" json:"same" meta:"label:Без изменений"`
	Held     int             `db:"held" json:"held" meta:"label:Оставлено прежних"`
	Removed  int             `db:"removed" json:"removed" meta:"label:Удалено"`
	Skipped  int             `db:"skipped" json:"skipped" meta:"label:Пропущено строк"`
}

func (PriceListLoad) EntityDefinition() entity.Definition { return Definition }

func (d *PriceListLoad) GetDocumentType() string { return Definition.Name }

func (d *PriceListLoad) Validate(ctx context.Context) error {
	if err := d.Document.Validate(ctx); err != nil {
		return err
	}
	if id.IsNil(d.SupplierID) || id.IsNil(d.CurrencyID) || !d.Rate.IsPositive() {
		return apperror.NewValidation("Загрузке прайса нужны поставщик, валюта и курс больше нуля")
	}
	return nil
}
