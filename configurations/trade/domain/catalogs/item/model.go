// Package item is the catalog of items (Номенклатура): goods, services and work
// by their article and manufacturer.
package item

import (
	"context"
	"strings"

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
	Kind Kind `db:"kind" json:"kind" meta:"label:Вид номенклатуры,default:goods"`
	// Article is the manufacturer's part number (OEM article).
	Article      string `db:"article" json:"article" meta:"label:Артикул"`
	Manufacturer string `db:"manufacturer" json:"manufacturer" meta:"label:Производитель"`
	// Unit is the unit sold (шт., л, комплект, услуга, операция). Stock, cost
	// and prices are kept in it; packages (item_package) hold several of them.
	Unit string `db:"unit" json:"unit" meta:"label:Единица измерения"`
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
	if err := e.Catalog.Validate(ctx); err != nil {
		return err
	}
	if e.Kind == "" {
		e.Kind = Goods
	}
	switch e.Kind {
	case Goods, Service:
		if e.TimeNorm != 0 || e.Hourly {
			return apperror.NewValidation("Норма времени и тариф за нормо-час доступны только для работы").WithDetail("field", "kind")
		}
	case Work:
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
