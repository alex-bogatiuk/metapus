package supplier_order

import (
	"context"
	"fmt"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_prices"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accounting"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/exchange_rate"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// PriceSnapshot is private to the stored line. The order exposes its agreed
// price, never the source list or rates through document reads or copies.
type PriceSnapshot struct {
	At         time.Time
	Offer      supplier_prices.Record
	CurrencyID id.ID
	Mode       vat.Mode
	VATPercent types.Quantity
	Exchange   *Exchange
}

type Exchange struct {
	Source, Target, Common exchange_rate.CurrencyRef
	From, To               *exchange_rate.Quote
}

func (s PriceSnapshot) Price() (types.MinorUnits, error) {
	value := s.Offer.Price
	if s.CurrencyID != s.Offer.CurrencyID {
		x := s.Exchange
		if x == nil || x.Source.ID != s.Offer.CurrencyID || x.Target.ID != s.CurrencyID {
			return 0, missingRate()
		}
		converted, err := accounting.ConvertVia(value, x.Source, x.Target, x.Common, x.From, x.To)
		if err != nil {
			return 0, err
		}
		value = converted
	}
	price, err := vat.ConvertPrice(value, s.Offer.WithoutVAT, s.Mode, s.VATPercent)
	if err != nil {
		return 0, err
	}
	if price <= 0 {
		return 0, apperror.NewValidation("После пересчёта цена меньше минимальной единицы валюты")
	}
	return price, nil
}

func missingRate() error {
	return apperror.NewBusinessRule("TRADE_PURCHASE_RATE_REQUIRED", "На дату заказа нет действующего курса для цены поставщика. Проверьте курс или введите цену в валюте заказа")
}

type Offers func(context.Context, *SupplierOrder, []id.ID) (map[id.ID]supplier_prices.Record, error)

// Exchanges resolves the fresh quotes needed to price purchases in the order currency.
func (e *SupplierOrder) Exchanges(ctx context.Context, service *exchange_rate.Service, prices map[id.ID]supplier_prices.Record) (map[id.ID]*Exchange, error) {
	currencies := make([]id.ID, 0, len(prices)+1)
	seen := make(map[id.ID]bool)
	for _, p := range prices {
		if p.CurrencyID != e.CurrencyID && !seen[p.CurrencyID] {
			seen[p.CurrencyID] = true
			currencies = append(currencies, p.CurrencyID)
		}
	}
	if len(currencies) == 0 {
		return nil, nil
	}
	cfg, err := service.Configuration(ctx)
	if err != nil {
		if _, ok := apperror.AsAppError(err); ok {
			return nil, missingRate()
		}
		return nil, err
	}
	keys := append(currencies, e.CurrencyID)
	found, err := service.ResolveBatch(ctx, cfg, keys, e.Date)
	if err != nil {
		return nil, err
	}
	for _, key := range keys {
		r := found[key]
		if r.Currency == nil || (r.Status != exchange_rate.StatusFresh && r.Status != exchange_rate.StatusIdentity) {
			return nil, missingRate()
		}
	}
	result := make(map[id.ID]*Exchange, len(currencies))
	target := found[e.CurrencyID]
	for _, key := range currencies {
		source := found[key]
		result[key] = &Exchange{Source: *source.Currency, Target: *target.Currency, Common: cfg.BaseCurrency, From: source.SelectedQuote, To: target.SelectedQuote}
	}
	return result, nil
}

func sameID(a, b *id.ID) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

// prepare separates explicit edits from stored automatic prices by line ID.
// A changed quantity can change the extended amount without changing the rate.
func (e *SupplierOrder) prepare(l *GoodsLine, old GoodsLine, stored *SupplierOrder) (bool, error) {
	l.PriceSnapshot = nil
	l.PriceOrigin = "Нет цены"
	if l.RefreshPrice {
		return true, nil
	}
	if l.UnitPrice() < 0 || l.Amount < 0 {
		return false, apperror.NewValidation("Цена и сумма не могут быть отрицательными")
	}
	if old.ItemID != l.ItemID && old.Price != nil && old.UnitPrice() == l.UnitPrice() && old.Amount == l.Amount {
		l.Price, l.Amount = nil, 0
	}
	sameLine := stored != nil && old.ItemID == l.ItemID
	changed := !sameLine || stored.SupplierID != e.SupplierID || stored.CurrencyID != e.CurrencyID ||
		!stored.Date.Equal(e.Date) || !sameID(stored.PriceCurrencyID, e.PriceCurrencyID)
	if l.UnitPrice() == 0 {
		if sameLine && old.Price != nil && (l.Amount == 0 || l.Amount == old.Amount) {
			// An omitted price is not a request for a new quote.
			l.Price, l.Amount = old.Price, old.Amount
		} else if l.Amount == 0 {
			l.Price = nil
			return changed, nil
		}
	}
	if sameLine && old.Price != nil {
		if old.Amount == l.Amount && (old.UnitPrice() != l.UnitPrice() || old.Quantity != l.Quantity) {
			l.Amount = 0
		}
		if old.UnitPrice() == l.UnitPrice() {
			expected, err := pricing.LineAmount(l.UnitPrice(), l.Quantity)
			if err != nil {
				return false, apperror.NewValidation("Сумма строки слишком велика")
			}
			if l.Amount != 0 && l.Amount != expected && l.Amount != old.Amount {
				l.Price = nil // The user edited the amount alone.
			} else if len(old.PriceSnapshot) > 0 {
				if changed || stored.VATMode != e.VATMode || !sameID(old.VATRateID, l.VATRateID) {
					return false, apperror.NewValidation("Изменились условия заказа. Отметьте «Обновить цену при записи» или введите новую цену")
				}
				l.PriceSnapshot, l.PriceOrigin = old.PriceSnapshot, old.PriceOrigin
				return false, nil
			}
		}
	}
	l.PriceOrigin = "Вручную"
	return false, nil
}

// PriceGoods runs after package and contract checks and before posting.
// Only new or explicitly refreshed lines need a current list or a live quote.
func (e *SupplierOrder) PriceGoods(ctx context.Context, stored *SupplierOrder, offers Offers, service *exchange_rate.Service, taxes vat.Reader) error {
	rates, err := vat.Fill(ctx, taxes, e.VATTerms())
	if err != nil {
		return err
	}
	former := map[id.ID]GoodsLine{}
	if stored != nil {
		for _, l := range stored.Goods {
			former[l.LineID] = l
		}
	}
	items := make([]id.ID, 0, len(e.Goods))
	pending := make([]bool, len(e.Goods))
	for i := range e.Goods {
		l := &e.Goods[i]
		pending[i], err = e.prepare(l, former[l.LineID], stored)
		if err != nil {
			return err
		}
		if pending[i] {
			items = append(items, l.ItemID)
		}
	}
	var selected map[id.ID]supplier_prices.Record
	if len(items) > 0 {
		selected, err = offers(ctx, e, items)
		if err != nil {
			return err
		}
	}
	fx, err := e.Exchanges(ctx, service, selected)
	if err != nil {
		return err
	}
	lines := make([]pricing.PricedLine, len(e.Goods))
	for i := range e.Goods {
		l := &e.Goods[i]
		if pending[i] {
			p, ok := selected[l.ItemID]
			if !ok {
				if l.RefreshPrice {
					return apperror.NewValidation(fmt.Sprintf("Строка %d: нет доступной цены на дату заказа", i+1))
				}
				continue
			}
			s := PriceSnapshot{At: e.Date, Offer: p, CurrencyID: e.CurrencyID, Mode: e.VATMode, Exchange: fx[p.CurrencyID]}
			if l.VATRateID != nil {
				s.VATPercent = rates[*l.VATRateID]
			}
			value, err := s.Price()
			if err != nil {
				return err
			}
			l.Price, l.Amount, l.RefreshPrice = &value, 0, false
			l.PriceOrigin = "Прайс"
			if s.Exchange != nil {
				l.PriceOrigin = "Прайс · по курсу"
			}
			l.PriceSnapshot, err = json.Marshal(s)
			if err != nil {
				return fmt.Errorf("save price terms: %w", err)
			}
		}
		if l.Price == nil && l.Amount == 0 {
			continue
		}
		if l.Price == nil {
			l.Price = new(types.MinorUnits)
		}
		lines[i] = pricing.PricedLine{Quantity: l.Quantity, Price: l.Price, Amount: &l.Amount}
	}
	if err := pricing.FillAmounts(lines); err != nil {
		return err
	}
	for i, line := range lines {
		if line.Price != nil && *line.Price == 0 {
			return apperror.NewValidation(fmt.Sprintf("Строка %d: цена меньше минимальной единицы валюты", i+1))
		}
	}
	return vat.Calculate(e.VATTerms(), rates)
}
