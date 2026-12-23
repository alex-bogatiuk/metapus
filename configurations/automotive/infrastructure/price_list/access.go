package price_list

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/shopspring/decimal"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/part_brand"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/part_brand_synonym"
	core "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/price_list"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres/catalog_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/exchange_rate"
)

// Validate checks the parameters of check and load, what they refer to as the
// user may read it, and the user's rights to save the decisions on brands.
func Validate(ctx context.Context, p core.Params) error {
	if err := p.CheckLoad(ctx); err != nil {
		return err
	}
	if err := readable(ctx, "counterparty", "supplierId", "Поставщик не найден. Выберите другого", p.SupplierID); err != nil {
		return err
	}
	if err := readable(ctx, "currency", "currencyId", "Валюта не найдена. Выберите другую", p.CurrencyID); err != nil {
		return err
	}
	var brands []id.ID
	if p.BrandID != nil {
		brands = append(brands, *p.BrandID)
	}
	create := false
	for _, decision := range p.Brands {
		create = create || decision.Create
		if decision.BrandID != nil && !slices.Contains(brands, *decision.BrandID) {
			brands = append(brands, *decision.BrandID)
		}
	}
	if len(brands) > 0 {
		if err := readable(ctx, part_brand.Definition.Key, "brands", "Бренд не найден. Выберите другой", brands...); err != nil {
			return err
		}
	}
	if create && !granted(ctx, part_brand.Definition.Permission()+":create") {
		return apperror.NewForbidden("Нет прав на создание брендов. Выберите существующий бренд или пропустите строки")
	}
	if slices.ContainsFunc(p.Brands, func(d core.BrandDecision) bool { return !d.Create }) &&
		!granted(ctx, part_brand_synonym.Definition.Permission()+":create") {
		return apperror.NewForbidden("Нет прав на создание синонимов брендов")
	}
	_, err := rate(ctx, p)
	return err
}

func granted(ctx context.Context, permission string) bool {
	user := appctx.GetUser(ctx)
	return user != nil && (user.IsAdmin || slices.Contains(user.Permissions, permission))
}

// readable requires every item to be an unmarked one, not a group, that the
// user may read.
func readable(ctx context.Context, catalog, field, message string, ids ...id.ID) error {
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return apperror.NewForbidden("authorized reference reader is unavailable")
	}
	rows, err := reads.ReadIDs(ctx, catalog, ids)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if folder, _ := row.Fields["isFolder"].(bool); folder {
			return apperror.NewValidation(message).WithDetail("field", field)
		}
	}
	if len(rows) != len(ids) {
		return apperror.NewValidation(message).WithDetail("field", field)
	}
	return nil
}

// rate is the price of one unit of the price list's currency in the
// accounting currency: one for itself, the user's, or the platform's present.
func rate(ctx context.Context, p core.Params) (decimal.Decimal, error) {
	accounting, err := catalog_repo.AccountingCurrency(ctx)
	if err != nil {
		return decimal.Decimal{}, err
	}
	if accounting.ID == p.CurrencyID {
		return decimal.New(1, 0), nil
	}
	if p.Rate != nil {
		return *p.Rate, nil
	}
	missing := apperror.NewValidation("Нет действующего курса валюты прайса. Укажите курс вручную").WithDetail("field", "rate")
	rates := exchange_rate.NewService(registers.NewExchangeRateRepo())
	cfg, err := rates.Configuration(ctx)
	if _, unconfigured := apperror.AsAppError(err); unconfigured {
		return decimal.Decimal{}, missing
	}
	if err != nil {
		return decimal.Decimal{}, fmt.Errorf("read the exchange rate settings: %w", err)
	}
	found, err := rates.ResolveBatch(ctx, cfg, []id.ID{p.CurrencyID, accounting.ID}, time.Now())
	if err != nil {
		return decimal.Decimal{}, fmt.Errorf("resolve the rate of the price list: %w", err)
	}
	value, ok := cross(found[p.CurrencyID], found[accounting.ID])
	if !ok {
		return decimal.Decimal{}, missing
	}
	return value, nil
}

// cross is the price of a currency in the accounting one: the platform keeps
// the rates of both to a third.
func cross(currency, accounting exchange_rate.Resolution) (decimal.Decimal, bool) {
	from, known := quoted(currency)
	to, accountingKnown := quoted(accounting)
	if !known || !accountingKnown {
		return decimal.Decimal{}, false
	}
	return from.DivRound(to, 10), true
}

func quoted(r exchange_rate.Resolution) (decimal.Decimal, bool) {
	if r.Status == exchange_rate.StatusIdentity {
		return decimal.New(1, 0), true
	}
	if r.Status != exchange_rate.StatusFresh || r.SelectedQuote == nil {
		return decimal.Decimal{}, false
	}
	return r.SelectedQuote.Rate.DivRound(decimal.New(int64(r.SelectedQuote.Multiplier), 0), 18), true
}
