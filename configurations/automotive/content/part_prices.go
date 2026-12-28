package content

import (
	"context"
	"strconv"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/parts"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/selection"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/parts_repo"
	trade "github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	state "github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/work_order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/supplier_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_prices"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/price_type_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/exchange_rate"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/information"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

type partPrices struct{ next pricing.LinePricer }

func matrix(ctx context.Context, kind id.ID) ([]selection.Rule, error) {
	return selection.Matrix.Records(ctx, information.Filter{"price_type_id": kind}, time.Time{}, time.Time{})
}

// Purchase terms never cross the processing or document boundary. The last
// valid unit price (T08) takes precedence. Without one use a current list.
// Among alternatives the lowest replenishment price is the common floor.
type purchase struct {
	parts_repo.Card
	cost types.MinorUnits
}

func converted(ctx context.Context, date time.Time, currency id.ID, mode vat.Mode, rate types.Quantity, r supplier_prices.Record) (types.MinorUnits, error) {
	snapshot := supplier_order.PriceSnapshot{At: date, CurrencyID: currency, Mode: mode, VATPercent: rate, Offer: r}
	if currency != r.CurrencyID {
		order := supplier_order.SupplierOrder{CurrencyID: currency}
		order.Date = date
		quotes, err := order.Exchanges(ctx, exchange_rate.NewService(registers.NewExchangeRateRepo()), map[id.ID]supplier_prices.Record{r.ItemID: r})
		if err != nil {
			return 0, apperror.NewBusinessRule("PART_RATE", "Не удалось рассчитать цену на дату документа. Проверьте курсы валют")
		}
		snapshot.Exchange = quotes[r.CurrencyID]
	}
	return snapshot.Price()
}

func purchases(ctx context.Context, ids []id.ID, date time.Time, currency id.ID, mode vat.Mode) (map[id.ID]purchase, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	cards, err := parts_repo.Cards(ctx, ids, nil)
	if err != nil {
		return nil, err
	}
	loc, err := postgres.TenantLocation(ctx)
	if err != nil {
		return nil, err
	}
	day := types.DateOf(date, loc)
	costs := make(map[id.ID]purchase, len(cards))
	records, err := supplier_prices.Register.SliceLast(ctx, date, information.Filter{"item_id": ids})
	if err != nil {
		return nil, err
	}
	for _, card := range cards {
		costs[card.ID] = purchase{Card: card}
	}
	add := func(r supplier_prices.Record) error {
		p := costs[r.ItemID]
		amount, err := converted(ctx, date, currency, mode, p.Rate, r)
		if err != nil {
			return err
		}
		if p.cost == 0 || amount < p.cost {
			p.cost = amount
			costs[r.ItemID] = p
		}
		return nil
	}
	for _, r := range records {
		if r.Unit == costs[r.ItemID].Unit && !day.After(r.ValidUntil) {
			if err := add(r); err != nil {
				return nil, err
			}
		}
	}
	missing := make(map[parts.Part]id.ID, len(cards))
	keys := make([]parts.Part, 0, len(cards))
	for _, c := range cards {
		if costs[c.ID].cost == 0 && !id.IsNil(c.BrandID) && c.Article != "" {
			keys = append(keys, c.Part())
			missing[c.Part()] = c.ID
		}
	}
	if len(keys) > 0 {
		offers, err := parts_repo.Offers(ctx, keys)
		if err != nil {
			return nil, err
		}
		for _, o := range offers {
			key := parts.Part{BrandID: o.BrandID, Article: o.Article}
			if err := add(supplier_prices.Record{ItemID: missing[key], CurrencyID: o.CurrencyID, Price: o.Price}); err != nil {
				return nil, err
			}
		}
	}
	return costs, nil
}

func (p partPrices) LinePrices(ctx context.Context, q pricing.Query) (map[id.ID]pricing.LinePrice, error) {
	if q.PriceTypeID == nil {
		return p.next.LinePrices(ctx, q)
	}
	rules, err := matrix(ctx, *q.PriceTypeID)
	if err != nil {
		return nil, err
	}
	if len(rules) == 0 {
		return p.next.LinePrices(ctx, q)
	}
	info, err := (price_type_repo.Reader{ReadOnly: true}).Get(ctx, *q.PriceTypeID)
	if err != nil {
		return nil, err
	}
	mode := vat.Included
	if info.WithoutVAT {
		mode = vat.OnTop
	}
	ids := make([]id.ID, 0, len(q.Lines))
	for _, l := range q.Lines {
		if l.Price == 0 {
			ids = append(ids, l.ItemID)
		}
	}
	costs, err := purchases(ctx, ids, q.Date, q.CurrencyID, mode)
	if err != nil {
		return nil, err
	}
	out := make(map[id.ID]pricing.LinePrice, len(ids))
	fallback := q
	fallback.Lines = make([]pricing.Line, 0, len(q.Lines))
	for _, l := range q.Lines {
		c := costs[l.ItemID]
		// Apply the parts markup matrix strictly to stocked goods; services/works
		// (including workshop labor lines) always fall back to base register/tariff pricing.
		if l.Price != 0 || !c.Active {
			fallback.Lines = append(fallback.Lines, l)
			continue
		}
		price, err := selection.Quote(rules, info.ID, q.CurrencyID, c.BrandID, c.GroupID, c.cost)
		if err != nil {
			return nil, err
		}
		if price > 0 {
			out[l.LineID] = pricing.LinePrice{Price: price}
		} else {
			fallback.Lines = append(fallback.Lines, l)
		}
	}
	base, err := p.next.LinePrices(ctx, fallback)
	if err != nil {
		return nil, err
	}
	for key, value := range base {
		out[key] = value
	}
	return out, nil
}

func checkMargin(ctx context.Context, date time.Time, currency id.ID, mode vat.Mode, lines []pricing.SaleLine, order id.ID, issue bool) error {
	var sources []parts_repo.Bound
	if !id.IsNil(order) {
		var err error
		sources, err = parts_repo.Sources(ctx, order)
		if err != nil {
			return err
		}
	}
	return checkMarginWithSources(ctx, date, currency, mode, lines, sources, issue)
}

func checkMarginWithSources(ctx context.Context, date time.Time, currency id.ID, mode vat.Mode, lines []pricing.SaleLine, sources []parts_repo.Bound, byOrderLine bool) error {
	ids := make([]id.ID, 0, len(lines))
	for _, l := range lines {
		if l.Kind != nil && pricing.Stocked(*l.Kind) {
			ids = append(ids, l.ItemID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	costs, err := purchases(ctx, ids, date, currency, mode)
	if err != nil {
		return err
	}
	byCode := make(map[int]parts_repo.Bound, len(sources))
	byLine := make(map[id.ID]parts_repo.Bound, len(sources))
	for _, s := range sources {
		byCode[s.Code] = s
		byLine[s.Line] = s
	}
	for _, l := range lines {
		if l.Kind == nil || !pricing.Stocked(*l.Kind) {
			continue
		}
		p := costs[l.ItemID]
		source := byLine[l.LineID]
		if byOrderLine && l.OrderLine != nil {
			source = byCode[*l.OrderLine]
		}
		if source.Item == l.ItemID && source.Purchase > 0 {
			selected, err := converted(ctx, date, currency, mode, p.Rate, supplier_prices.Record{ItemID: l.ItemID, CurrencyID: source.Currency, Price: source.Purchase})
			if err != nil {
				return err
			}
			p.cost = max(p.cost, selected)
		}
		if err := selection.CheckMargin(p.cost, *l.Price, *l.Amount, l.Quantity); err != nil {
			return err
		}
	}
	return nil
}

type issueCheck struct{ next trade.IssueValidator }

func (i issueCheck) CheckIssue(ctx context.Context, d *goods_issue.GoodsIssue) error {
	if err := i.next.CheckIssue(ctx, d); err != nil {
		return err
	}
	return checkMargin(ctx, d.Date, d.CurrencyID, d.VATMode, d.SaleLines(), uid(d.CustomerOrderID), true)
}
func checkOrder(ctx context.Context, d *customer_order.CustomerOrder) error {
	if d.WorkOrderID != nil {
		return nil
	}
	return checkMargin(ctx, d.Date, d.CurrencyID, d.VATMode, d.SaleLines(), d.ID, false)
}

func checkWorkOrderMargin(ctx context.Context, d *work_order.WorkOrder) error {
	if d.Status == state.Cancelled || len(d.Goods) == 0 {
		return nil
	}
	sources, err := parts_repo.WorkOrderSources(ctx, d.ID)
	if err != nil {
		return err
	}
	goodsKind := item.Goods
	lines := make([]pricing.SaleLine, len(d.Goods))
	for i := range d.Goods {
		g := &d.Goods[i]
		lines[i] = pricing.SaleLine{
			LineID:   g.LineID,
			ItemID:   g.ItemID,
			Quantity: g.Quantity,
			Kind:     &goodsKind,
			Price:    &g.Price,
			Amount:   &g.Amount,
		}
	}
	return checkMarginWithSources(ctx, d.Date, d.CurrencyID, d.VATMode, lines, sources, false)
}

// visiblePurchases uses the buyer's own projection. Never return the value
// from the unrestricted margin check, even for an otherwise readable item.
func (t terms) visiblePurchases(ctx context.Context, ids []id.ID, cards map[parts.Part]parts_repo.Card, out map[id.ID]pickRow) error {
	const key = "supplier_prices"
	fields := []string{"period", "supplier_id", "item_id", "unit", "currency_id", "valid_until", "price", "without_vat"}
	if t.reads.RequireFields(ctx, key, fields...) != nil {
		return nil
	}
	o := t.order
	prices, err := supplier_prices.Register.SliceLast(ctx, o.Date, information.Filter{"item_id": ids})
	if err != nil {
		return err
	}
	prices, err = readaccess.ReadableRecords(ctx, t.reads, key, prices, fields...)
	if err != nil || len(prices) == 0 {
		return err
	}
	loc, err := postgres.TenantLocation(ctx)
	if err != nil {
		return err
	}
	day := types.DateOf(o.Date, loc)
	byID := make(map[id.ID]parts_repo.Card, len(cards))
	for _, c := range cards {
		byID[c.ID] = c
	}
	suppliers, currencies := make([]id.ID, len(prices)), make([]id.ID, len(prices))
	for i, r := range prices {
		suppliers[i], currencies[i] = r.SupplierID, r.CurrencyID
	}
	visible := func(entity string, keys []id.ID) (map[id.ID]bool, error) {
		rows, err := t.reads.ReadIDs(ctx, entity, keys)
		if err != nil {
			return nil, err
		}
		allowed := make(map[id.ID]bool, len(rows))
		for _, row := range rows {
			allowed[row.ID] = true
		}
		return allowed, nil
	}
	parties, err := visible("counterparty", suppliers)
	if err != nil {
		return err
	}
	money, err := visible("currency", currencies)
	if err != nil {
		return err
	}
	for _, r := range prices {
		c := byID[r.ItemID]
		if day.After(r.ValidUntil) || c.Unit != r.Unit || !parties[r.SupplierID] || !money[r.CurrencyID] {
			continue
		}
		amount, err := converted(ctx, o.Date, o.CurrencyID, o.VATMode, c.Rate, r)
		if err != nil {
			return err
		}
		row := out[r.ItemID]
		if row.cost == 0 || amount < row.cost {
			row.cost = amount
			row.Purchase = strconv.FormatInt(int64(amount), 10)
			out[r.ItemID] = row
		}
	}
	return nil
}
