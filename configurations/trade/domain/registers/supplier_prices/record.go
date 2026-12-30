// Package supplier_prices stores a supplier's prices for stocked items.
// A newer start supersedes the older price even after the newer one expires.
package supplier_prices

import (
	"time"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/information"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

type Record struct {
	information.RecordBase
	SupplierID id.ID            `db:"supplier_id" json:"supplierId" meta:"label:Поставщик,ref:counterparty" register:"dimension"`
	ItemID     id.ID            `db:"item_id" json:"itemId" meta:"label:Товар,ref:item" register:"dimension"`
	Unit       string           `db:"unit" json:"unit" meta:"label:Единица товара" register:"dimension"`
	CurrencyID id.ID            `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency" register:"dimension"`
	ValidUntil types.Date       `db:"valid_until" json:"validUntil" binding:"required" meta:"label:Действует по" register:"resource"`
	Price      types.MinorUnits `db:"price" json:"price" binding:"required" meta:"label:Цена за единицу" register:"resource,currency=currency_id"`
	WithoutVAT bool             `db:"without_vat" json:"withoutVat" meta:"label:Без НДС" register:"resource"`
}

var Register = information.New[Record](information.Definition{
	Key: "supplier_prices", Label: "Закупочные цены", Table: "reg_supplier_prices", Periodicity: information.Day, Mode: information.Independent, Editable: true,
})

func (r Record) Validate(unit string, loc *time.Location) error {
	if unit == "" || r.Unit != unit {
		return apperror.NewValidation("Укажите единицу из карточки товара")
	}
	if r.Price <= 0 {
		return apperror.NewValidation("Укажите цену больше нуля")
	}
	if r.Period.IsZero() || r.ValidUntil.IsZero() || r.ValidUntil.Before(types.DateOf(r.Period, loc)) {
		return apperror.NewValidation("Проверьте начало и конец срока действия цены")
	}
	return nil
}

// Select takes the last records by dimension. An explicit currency is binding.
// Otherwise prefer the order currency and only convert an unambiguous alternative.
func Select(records []Record, supplier id.ID, units map[id.ID]string, day types.Date, loc *time.Location, currency id.ID, requested *id.ID) (map[id.ID]Record, error) {
	result := make(map[id.ID]Record, len(units))
	multiple := map[id.ID]bool{}
	for _, r := range records {
		if r.SupplierID != supplier || units[r.ItemID] == "" || r.Unit != units[r.ItemID] || day.Before(types.DateOf(r.Period, loc)) || day.After(r.ValidUntil) || requested != nil && r.CurrencyID != *requested {
			continue
		}
		prev, ok := result[r.ItemID]
		if ok && prev.CurrencyID == currency {
			continue
		}
		multiple[r.ItemID] = ok && r.CurrencyID != currency
		result[r.ItemID] = r
	}
	for _, ambiguous := range multiple {
		if ambiguous {
			return nil, apperror.NewValidation("У поставщика цены в нескольких валютах. Выберите валюту прайса")
		}
	}
	return result, nil
}
