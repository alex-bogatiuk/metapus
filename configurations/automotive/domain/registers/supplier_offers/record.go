// Package supplier_offers keeps what suppliers offer now (Предложения
// поставщиков): the price and the terms of a part by its article and brand.
// Loading a price list writes it (processing load_price_list).
package supplier_offers

import (
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/information"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Record is a supplier's offer of one part. The part need not be an item.
type Record struct {
	information.RecordBase

	SupplierID id.ID `db:"supplier_id" json:"supplierId" meta:"label:Поставщик,ref:counterparty" register:"dimension"`
	// Article is normalized as an item's (item_automotive.NormalizeArticle).
	Article    string           `db:"article" json:"article" meta:"label:Артикул" register:"dimension"`
	BrandID    id.ID            `db:"brand_id" json:"brandId" meta:"label:Бренд,ref:part_brand" register:"dimension"`
	Name       string           `db:"name" json:"name" meta:"label:Наименование в прайсе" register:"resource"`
	Price      types.MinorUnits `db:"price" json:"price" meta:"label:Цена" register:"resource,currency=currency_id"`
	CurrencyID id.ID            `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency" register:"resource"`
	// Stock means something only with StockKnown: a price list may not have it.
	Stock        types.Quantity `db:"stock" json:"stock" meta:"label:Остаток" register:"resource"`
	StockKnown   bool           `db:"stock_known" json:"stockKnown" meta:"label:Остаток указан" register:"resource"`
	DeliveryDays types.Quantity `db:"delivery_days" json:"deliveryDays" meta:"label:Срок поставки в днях" register:"resource"`
	Multiplicity types.Quantity `db:"multiplicity" json:"multiplicity" meta:"label:Кратность" register:"resource"`
	// Probability is the supplier's estimate in percent, zero when not given.
	Probability types.Quantity `db:"probability" json:"probability" meta:"label:Вероятность поставки в процентах" register:"resource"`
	ActualOn    types.Date     `db:"actual_on" json:"actualOn" meta:"label:Дата актуальности" register:"resource"`
}

// Register holds the current offers by supplier, article and brand.
var Register = information.New[Record](information.Definition{
	Key: "supplier_offers", Label: "Предложения поставщиков", Table: "reg_supplier_offers",
	Periodicity: information.NonPeriodic, Mode: information.Independent,
})
