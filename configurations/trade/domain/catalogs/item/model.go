// Package item is the catalog of items (Номенклатура): goods, services and work
// by their article and manufacturer.
package item

import (
	"context"
	"strings"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/marking"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Definition is shared by persistence, service, registration and wire contracts.
var Definition = entity.Definition{
	Key: "item", Name: "Item", Route: "items", Table: "cat_items",
	Kind: entity.CatalogKind,
	// An empty code is numbered from the catalog's series (IT-000001).
	Code:      entity.CodeRule{Prefix: "IT"},
	Hierarchy: entity.CatalogMeta{Hierarchical: true, HierarchyType: entity.HierarchyGroupsAndItems, FolderAsParentOnly: true},
}

// Item is one position of the catalog. Folders group positions into product
// categories (filters, brakes, suspension, ...).
type Item struct {
	entity.Catalog
	Kind            Kind           `db:"kind" json:"kind" meta:"label:Вид номенклатуры,default:goods"`
	MarkingGroup    string         `db:"marking_group" json:"markingGroup" meta:"label:Группа маркировки (oil или tire),copy:false"`
	GTIN            string         `db:"gtin" json:"gtin" meta:"label:GTIN (14 цифр),copy:false"`
	MarkingCapacity types.Quantity `db:"marking_capacity" json:"markingCapacity" meta:"label:Количество в одной маркированной упаковке,copy:false"`
	UnmarkedRetail  bool           `db:"unmarked_retail" json:"unmarkedRetail" meta:"label:Проверено — товар без обязательной маркировки,copy:false"`
	// UseCharacteristics enables per-characteristic stock, order and cost tracking for this goods item.
	UseCharacteristics bool `db:"use_characteristics" json:"useCharacteristics" meta:"label:Учёт по характеристикам,option:item_characteristics"`
	// UseSeries enables batch/lot (or individual serial number) tracking for this goods item.
	UseSeries bool `db:"use_series" json:"useSeries" meta:"label:Учёт по сериям и партиям,option:item_series"`
	// SerialNumbers restricts each series of this item to a single physical unit (quantity = 1, balance <= 1).
	SerialNumbers bool `db:"serial_numbers" json:"serialNumbers" meta:"label:Уникальные серийные номера,option:item_series"`
	// Article is the manufacturer's part number (OEM article).
	Article      string `db:"article" json:"article" meta:"label:Артикул"`
	Manufacturer string `db:"manufacturer" json:"manufacturer" meta:"label:Производитель"`
	// Unit is the unit sold (шт., л, комплект, услуга, операция). Stock, cost
	// and prices are kept in it; packages (item_package) hold several of them.
	Unit string `db:"unit" json:"unit" meta:"label:Единица измерения"`
	// OKEICode is an optional 3–4 digit OKEI unit code (e.g. 796 for шт., 112 for л)
	// used in formal tax invoices and UPD/UKD XML.
	OKEICode string `db:"okei_code" json:"okeiCode" meta:"label:Код ОКЕИ"`
	// TimeNorm is the standard hours of one work operation. Hourly means
	// that a price of the item is quoted per standard hour.
	TimeNorm types.Quantity `db:"time_norm" json:"timeNorm" meta:"label:Норма времени (ч)"`
	Hourly   bool           `db:"hourly" json:"hourly" meta:"label:Цена за нормо-час"`
	// VATRateID is the item's own rate; without one its lines take the main
	// rate (vat_rate).
	VATRateID *id.ID `db:"vat_rate_id" json:"vatRateId,omitempty" meta:"label:Ставка НДС,ref:vat_rate"`
	// PriceGroupID is what the item is priced with (price_group).
	PriceGroupID *id.ID `db:"price_group_id" json:"priceGroupId,omitempty" meta:"label:Ценовая группа,ref:price_group"`
	// AnalogGroupID is the group of items that replace each other (analog_group).
	AnalogGroupID *id.ID `db:"analog_group_id" json:"analogGroupId,omitempty" meta:"label:Группа аналогов,ref:analog_group"`
}

func (Item) EntityDefinition() entity.Definition { return Definition }

func (e *Item) Validate(ctx context.Context) error {
	e.Article = strings.TrimSpace(e.Article)
	e.Manufacturer = strings.TrimSpace(e.Manufacturer)
	e.Unit = strings.TrimSpace(e.Unit)
	e.OKEICode = strings.TrimSpace(e.OKEICode)
	if err := e.Catalog.Validate(ctx); err != nil {
		return err
	}
	if e.OKEICode != "" {
		if len(e.OKEICode) < 3 || len(e.OKEICode) > 4 {
			return apperror.NewValidation("Код ОКЕИ должен содержать 3 или 4 цифры").WithDetail("field", "okeiCode")
		}
		for _, r := range e.OKEICode {
			if r < '0' || r > '9' {
				return apperror.NewValidation("Код ОКЕИ должен содержать только цифры").WithDetail("field", "okeiCode")
			}
		}
	}
	if e.Kind == "" {
		e.Kind = Goods
	}
	if err := marking.ValidateProduct(e.MarkingGroup, e.GTIN, e.OKEICode, e.MarkingCapacity, e.Kind == Goods && !e.IsFolder && !e.UnmarkedRetail, e.SerialNumbers); err != nil {
		return err
	}
	if e.MarkingGroup != "" {
		unit := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(e.Unit)), ".")
		if e.MarkingGroup == marking.Oil && unit != "л" && unit != "литр" || e.MarkingGroup == marking.Tire && unit != "шт" && unit != "штука" {
			return marking.Invalid("Единица складского учёта должна совпадать с ОКЕИ. Для масел укажите л, для шин — шт")
		}
	}
	switch e.Kind {
	case Goods:
		if e.TimeNorm != 0 || e.Hourly {
			return apperror.NewValidation("Норма времени и тариф за нормо-час доступны только для работы").WithDetail("field", "kind")
		}
		if e.IsFolder && (e.UseCharacteristics || e.UseSeries || e.SerialNumbers) {
			return apperror.NewValidation("Учёт по характеристикам и сериям задаётся только для товара, а не для группы").WithDetail("field", "useCharacteristics")
		}
		if e.SerialNumbers && !e.UseSeries {
			return apperror.NewValidation("Уникальные серийные номера требуют включения учёта по сериям и партиям").WithDetail("field", "serialNumbers")
		}
	case Service:
		if e.TimeNorm != 0 || e.Hourly {
			return apperror.NewValidation("Норма времени и тариф за нормо-час доступны только для работы").WithDetail("field", "kind")
		}
		if e.UseCharacteristics || e.UseSeries || e.SerialNumbers {
			return apperror.NewValidation("Учёт по характеристикам и сериям доступен только для товара").WithDetail("field", "kind")
		}
	case Work:
		if e.UseCharacteristics || e.UseSeries || e.SerialNumbers {
			return apperror.NewValidation("Учёт по характеристикам и сериям доступен только для товара").WithDetail("field", "kind")
		}
		if e.TimeNorm.IsNegative() {
			return apperror.NewValidation("Норма времени не может быть отрицательной").WithDetail("field", "timeNorm")
		}
		if e.Hourly && !e.TimeNorm.IsPositive() {
			return apperror.NewValidation("Укажите норму времени для расчёта по тарифу").WithDetail("field", "timeNorm")
		}
	default:
		return apperror.NewValidation("Выберите товар, услугу или работу").WithDetail("field", "kind")
	}
	return nil
}
