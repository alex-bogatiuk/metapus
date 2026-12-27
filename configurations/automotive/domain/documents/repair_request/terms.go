package repair_request

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	m "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/maintenance"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/price_type"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

type Rules interface {
	Conditions(context.Context, *RepairRequest, []id.ID) (Conditions, error)
	Names(context.Context, string, []id.ID) (map[id.ID]string, error)
	Components(context.Context, []entity.TypedRef) ([]m.Component, error)
	Packages(context.Context, id.ID) ([]id.ID, error)
}

type Sources struct {
	Items  item.Reader
	Prices price_type.Reader
	Taxes  vat.Reader
	Pricer pricing.LinePricer
	Rules  Rules
}

const _one = types.Quantity(types.QuantityScale)

func value(key *id.ID) id.ID {
	if key == nil {
		return id.Nil()
	}
	return *key
}

func (r *RepairRequest) sameTerms(old *RepairRequest) bool {
	return old != nil && r.Date.Equal(old.Date) && r.CurrencyID == old.CurrencyID &&
		value(r.OrganizationID) == value(old.OrganizationID) && value(r.ModelID) == value(old.ModelID) && value(r.TrimID) == value(old.TrimID) &&
		value(r.WorkshopID) == value(old.WorkshopID) && value(r.RepairKindID) == value(old.RepairKindID) && value(r.PriceTypeID) == value(old.PriceTypeID)
}

// Match is ordered from the common rule to the exact trim. Zero means
// incompatible, including a trim belonging to a different model.
func (r *RepairRequest) match(model, trim id.ID) int {
	if !id.IsNil(model) && model != value(r.ModelID) {
		return 0
	}
	if !id.IsNil(trim) {
		if trim != value(r.TrimID) {
			return 0
		}
		return 3
	}
	if !id.IsNil(model) {
		return 2
	}
	return 1
}

func (r *RepairRequest) norm(base types.Quantity, rows []m.Norm) (types.Quantity, string) {
	best := 1
	for _, row := range rows {
		if rank := r.match(row.ModelID, row.TrimID); rank > best {
			best, base = rank, row.Hours
		}
	}
	return base, [...]string{"", "Карточка работы", "Модель", "Комплектация"}[best]
}

const _catalogRate = "Прайс номенклатуры"

type Rate struct {
	Basis  string
	Tariff types.MinorUnits
	Price  types.MinorUnits
}

// SliceLast already selected the effective day independently for each set
// of dimensions. Dates of different scopes never resolve a tie.
func (r *RepairRequest) rates(class id.ID, rows []m.Tariff, loc *time.Location) []Rate {
	best := -1
	var rates []Rate
	for _, t := range rows {
		if t.OrganizationID != value(r.OrganizationID) || t.CurrencyID != r.CurrencyID || t.WorkClassID != class || t.Period.After(r.Date) {
			continue
		}
		labels := make([]string, 0, 3)
		matches := func(key id.ID, want *id.ID, label string) bool {
			if id.IsNil(key) {
				return true
			}
			labels = append(labels, label)
			return key == value(want)
		}
		if !matches(t.RepairKindID, r.RepairKindID, "Вид ремонта") || !matches(t.WorkshopID, r.WorkshopID, "Цех") || !matches(t.PriceTypeID, r.PriceTypeID, "Вид цен") {
			continue
		}
		if len(labels) < best {
			continue
		}
		if len(labels) > best {
			best = len(labels)
			rates = nil
		}
		scope := strings.Join(labels, " + ")
		if scope == "" {
			scope = "Общий"
		}
		rates = append(rates, Rate{Basis: scope + " от " + t.Period.In(loc).Format("02.01.2006"), Tariff: t.Rate})
	}
	return rates
}

// Round once per operation, including the coefficient, before multiplying by quantity.
func product(a int64, b, c types.Quantity) (int64, error) {
	scale := decimal.NewFromInt(types.QuantityScale)
	result := decimal.NewFromInt(a).Mul(decimal.NewFromInt(b.Int64Scaled())).Mul(decimal.NewFromInt(c.Int64Scaled())).DivRound(scale.Mul(scale), 0).BigInt()
	if !result.IsInt64() || result.Sign() <= 0 {
		return 0, apperror.NewValidation("Проверьте норму, тариф, коэффициент и количество")
	}
	return result.Int64(), nil
}

type Conditions struct {
	Classes  map[id.ID]id.ID
	Norms    map[id.ID][]m.Norm
	Tariffs  []m.Tariff
	Location *time.Location
}

func (r *RepairRequest) applyTerms(ctx context.Context, s Sources, o *customer_order.CustomerOrder, pt price_type.Info, old *RepairRequest, previous map[id.ID]Line, preview map[int][]Rate) error {
	same := r.sameTerms(old)
	var lookup []id.ID
	keep := make([]bool, len(r.Lines))
	for i, v := range o.Goods {
		l := &r.Lines[i]
		prev := previous[l.LineID]
		if prev.answered() && l.answered() && (!same || prev.TariffChoice != l.TariffChoice || prev.Coefficient != l.Coefficient || value(prev.PackageID) != value(l.PackageID)) {
			return apperror.NewValidation(fmt.Sprintf("Строка %d. Условия расчёта изменились, поэтому прежнее решение клиента не действует. Запишите смету без решения и согласуйте её заново", i+1))
		}
		if v.ItemKind != item.Work {
			if l.TariffChoice != "" {
				return apperror.NewValidation("Тариф применяется только к работе")
			}
			l.Coefficient = 0
			continue
		}
		if l.Coefficient == 0 {
			l.Coefficient = _one
		}
		if l.Coefficient < 0 {
			return apperror.NewValidation("Укажите положительный коэффициент")
		}
		keep[i] = same && prev.ItemID == l.ItemID && prev.TariffChoice == l.TariffChoice
		if !keep[i] {
			lookup = append(lookup, l.ItemID)
		}
	}
	var rules Conditions
	if len(lookup) > 0 {
		var err error
		rules, err = s.Rules.Conditions(ctx, r, lookup)
		if err != nil {
			return err
		}
	}
	rates := map[id.ID][]Rate{}
	for _, class := range rules.Classes {
		if _, ok := rates[class]; !ok {
			rates[class] = r.rates(class, rules.Tariffs, rules.Location)
		}
	}
	// A rate from the ordinary price list was converted to the VAT terms of
	// the estimate in preview. Resolve it again on save, never trust the UI.
	fallback := r.SaleHeader()
	for i, v := range o.Goods {
		if !keep[i] && r.Lines[i].TariffChoice == _catalogRate && v.TimeNorm > 0 && len(rates[rules.Classes[v.ItemID]]) == 0 {
			v.Price, v.TimeNorm = 0, _one
			fallback.Goods = append(fallback.Goods, v)
		}
	}
	fromList := map[id.ID]types.MinorUnits{}
	if len(fallback.Goods) > 0 {
		if err := customer_order.CalculateSale(ctx, fallback, pt, s.Taxes, s.Pricer); err != nil {
			return err
		}
		for _, v := range fallback.Goods {
			fromList[v.LineID] = v.Tariff
		}
	}
	for i := range o.Goods {
		v, l := &o.Goods[i], &r.Lines[i]
		if v.ItemKind != item.Work {
			continue
		}
		prev := previous[l.LineID]
		if keep[i] {
			l.WorkClassID, l.NormSource, l.TimeNorm, l.Tariff = prev.WorkClassID, prev.NormSource, prev.TimeNorm, prev.Tariff
			if l.TariffChoice == "" && v.Price != prev.Price {
				l.Tariff = 0
			}
		} else {
			l.TimeNorm, l.NormSource = r.norm(l.TimeNorm, rules.Norms[l.ItemID])
			class := rules.Classes[l.ItemID]
			if !id.IsNil(class) {
				l.WorkClassID = &class
			}
			if v.TimeNorm > 0 {
				choices := slices.Clone(rates[class])
				if tariff := fromList[v.LineID]; tariff > 0 {
					choices = []Rate{{Basis: _catalogRate, Tariff: tariff}}
				}
				for j := range choices {
					price, err := product(int64(choices[j].Tariff), l.TimeNorm, l.Coefficient)
					if err != nil {
						return err
					}
					choices[j].Price = types.MinorUnits(price)
				}
				if preview != nil {
					preview[i] = choices
				}
				if len(choices) == 1 && l.TariffChoice == "" {
					l.TariffChoice = choices[0].Basis
				}
				if len(choices) > 1 && l.TariffChoice == "" && preview == nil {
					return apperror.NewValidation(fmt.Sprintf("Строка %d. Выберите тариф в подборе работ", i+1))
				}
				for _, rate := range choices {
					if l.TariffChoice == rate.Basis {
						l.Tariff = rate.Tariff
						break
					}
				}
			}
			if l.TariffChoice != "" && l.Tariff == 0 {
				return apperror.NewValidation("Условия тарифа изменились. Повторите подбор")
			}
		}
		if v.TimeNorm > 0 {
			v.TimeNorm = l.TimeNorm
		}
		if l.TariffChoice != "" {
			price, err := product(int64(l.Tariff), l.TimeNorm, l.Coefficient)
			if err != nil {
				return err
			}
			if v.Price != 0 && int64(v.Price) != price && (!keep[i] || l.Coefficient == prev.Coefficient) {
				return apperror.NewValidation("Цена отличается от расчёта по тарифу. Повторите подбор или измените коэффициент")
			}
			v.Price = types.MinorUnits(price)
		} else if l.Coefficient != _one {
			return apperror.NewValidation("Для коэффициента выберите тариф нормо-часа")
		}
	}
	return nil
}
