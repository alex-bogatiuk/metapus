// Package selection quotes parts and checks the terms accepted by a seller.
package selection

import (
	"strings"
	"unicode/utf8"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/price_type"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/information"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// The text band names a range in the register editor. Its bounds are money
// resources: changing either one is an optimistic edit of the same record.
type Rule struct {
	information.RecordBase
	PriceTypeID  id.ID            `db:"price_type_id" json:"priceTypeId" meta:"label:Вид цен,ref:price_type" register:"dimension"`
	PriceGroupID id.ID            `db:"price_group_id" json:"priceGroupId" meta:"label:Ценовая группа,ref:price_group" register:"dimension,optional"`
	BrandID      id.ID            `db:"brand_id" json:"brandId" meta:"label:Бренд,ref:part_brand" register:"dimension,optional"`
	Band         string           `db:"band" json:"band" meta:"label:Название диапазона" register:"dimension"`
	CurrencyID   id.ID            `db:"currency_id" json:"currencyId" meta:"label:Валюта вида цен,ref:currency" register:"resource"`
	Lower        types.MinorUnits `db:"lower_price" json:"lowerPrice" meta:"label:От включительно" register:"resource,currency=currency_id"`
	Upper        types.MinorUnits `db:"upper_price" json:"upperPrice" meta:"label:До исключительно (0 — без ограничения)" register:"resource,currency=currency_id"`
	Markup       types.Quantity   `db:"markup" json:"markup" meta:"label:Наценка (%)" register:"resource"`
	Step         types.MinorUnits `db:"rounding_step" json:"roundingStep" meta:"label:Шаг округления" register:"resource,currency=currency_id"`
}

var Matrix = information.New[Rule](information.Definition{Key: "part_markups", Label: "Матрица наценок на запчасти", Table: "reg_part_markups", Periodicity: information.NonPeriodic, Mode: information.Independent, Editable: true})

func (r Rule) Validate(currency id.ID) error {
	if r.CurrencyID != currency || id.IsNil(currency) {
		return apperror.NewValidation("Выберите валюту вида цен")
	}
	if strings.TrimSpace(r.Band) == "" || utf8.RuneCountInString(r.Band) > 80 || r.Lower < 0 || r.Upper != 0 && r.Upper <= r.Lower || r.Markup < 0 || r.Step < 0 {
		return apperror.NewValidation("Проверьте название и границы диапазона, наценку и шаг округления")
	}
	return nil
}
func (r Rule) Overlaps(s Rule) bool {
	return r.PriceTypeID == s.PriceTypeID && r.BrandID == s.BrandID && r.PriceGroupID == s.PriceGroupID && (s.Upper == 0 || r.Lower < s.Upper) && (r.Upper == 0 || s.Lower < r.Upper)
}
func Ambiguous() error {
	return apperror.NewValidation("Диапазоны наценок пересекаются")
}

// Quote chooses both dimensions, brand, group, then the general band.
// A band on the selected type replaces its normal formula, never compounds it.
func Quote(rules []Rule, kind, currency, brand, group id.ID, cost types.MinorUnits) (types.MinorUnits, error) {
	if cost <= 0 {
		return 0, nil
	}
	var chosen Rule
	best := 0
	for _, r := range rules {
		if r.PriceTypeID != kind || r.CurrencyID != currency || cost < r.Lower || r.Upper != 0 && cost >= r.Upper {
			continue
		}
		rank := 1
		if !id.IsNil(r.BrandID) {
			if r.BrandID != brand {
				continue
			}
			rank += 2
		}
		if !id.IsNil(r.PriceGroupID) {
			if r.PriceGroupID != group {
				continue
			}
			rank++
		}
		if rank == best {
			return 0, Ambiguous()
		}
		if rank > best {
			chosen, best = r, rank
		}
	}
	if best == 0 {
		return 0, nil
	}
	if err := chosen.Validate(currency); err != nil {
		return 0, err
	}
	return price_type.ApplyMarkup(cost, chosen.Markup, chosen.Step)
}
func CheckMargin(cost, price, amount types.MinorUnits, quantity types.Quantity) error {
	if cost <= 0 {
		return nil
	}
	floor, err := pricing.LineAmount(cost, quantity)
	if err != nil || price < cost || amount < floor {
		return apperror.NewBusinessRule("PART_MARGIN", "Цена или сумма строки ниже допустимой. Проверьте условия продажи")
	}
	return nil
}
