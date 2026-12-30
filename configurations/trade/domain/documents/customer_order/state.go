package customer_order

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/contract_trade"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/price_type"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/line_codes"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/pricing"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/order_state_history"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlement_parties"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/information"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// BeforeSave is the order service's before-create and before-update hook:
// a new order without a price type takes the main one of its currency and a
// selected price type is checked (ApplyPriceType; creating tells a new order
// from a stored one, previousPriceType is the stored order's price type),
// new lines get their codes (AssignCodes), a line with only a price or only
// an amount gets the other (pricing.FillAmounts), VAT takes its defaults,
// lines without a price use the line pricer (FillPrices), VAT and totals are
// calculated, the state sets the status and what a closed order gives up
// (ApplyState), and a changed state is written to the order state history
// (RecordState).
func BeforeSave(statuses order_state.Statuses, priceTypes price_type.Reader, taxes vat.Reader, pricer pricing.LinePricer, codes line_codes.Source) func(context.Context, *CustomerOrder, bool, *id.ID) error {
	return func(ctx context.Context, order *CustomerOrder, creating bool, previousPriceType *id.ID) error {
		priceType, err := ApplyPriceType(ctx, priceTypes, order, creating, previousPriceType)
		if err != nil {
			return err
		}
		if err := AssignCodes(ctx, codes, order); err != nil {
			return err
		}
		if err := CalculateSale(ctx, order, priceType, taxes, pricer); err != nil {
			return err
		}
		if err := ApplyState(ctx, statuses, order); err != nil {
			return err
		}
		return RecordState(ctx, order, time.Now())
	}
}

// ApplyContractPriceType fills the price type of a new order from its contract.
func ApplyContractPriceType(ctx context.Context, contracts contract_trade.Reader, order *CustomerOrder, creating bool) error {
	if !creating || order.PriceTypeID != nil || order.ContractID == nil {
		return nil
	}
	priceTypeID, err := contracts.ContractPriceType(ctx, *order.ContractID)
	if err != nil {
		return err
	}
	order.PriceTypeID = priceTypeID
	return nil
}

// ApplyPriceType defaults a new order and checks its selected price type.
// An existing order can keep a marked price type it already references.
// The result is the order's price type, zero without one.
func ApplyPriceType(ctx context.Context, priceTypes price_type.Reader, order *CustomerOrder, creating bool, previousPriceType *id.ID) (price_type.Info, error) {
	if err := order.validatePriceType(); err != nil {
		return price_type.Info{}, err
	}
	if creating && order.PriceTypeID == nil {
		main, found, err := priceTypes.Main(ctx, order.CurrencyID)
		if err != nil {
			return price_type.Info{}, err
		}
		if found {
			order.PriceTypeID = &main.ID
		}
	}
	if order.PriceTypeID == nil {
		return price_type.Info{}, nil
	}
	info, err := priceTypes.Get(ctx, *order.PriceTypeID)
	if err != nil {
		return price_type.Info{}, err
	}
	if info.DeletionMark && (creating || previousPriceType == nil || *previousPriceType != *order.PriceTypeID) {
		return price_type.Info{}, apperror.NewBusinessRule(price_type.CodeInvalid, "Выберите действующий вид цен")
	}
	if info.CurrencyID != order.CurrencyID {
		return price_type.Info{}, apperror.NewBusinessRule(price_type.CodeCurrencyMismatch, "Валюта вида цен не совпадает с валютой заказа")
	}
	return info, nil
}

// RecordState writes the order's state to the history at the moment at,
// unless the history already has it as the order's latest state.
func RecordState(ctx context.Context, order *CustomerOrder, at time.Time) error {
	if order.StateID == nil {
		return nil
	}
	last, err := order_state_history.Register.SliceLast(ctx, at, information.Filter{"customer_order_id": order.ID})
	if err != nil {
		return err
	}
	if len(last) > 0 && last[0].StateID == *order.StateID {
		return nil
	}
	author, err := id.Parse(appctx.GetUserID(ctx))
	if err != nil {
		author = id.Nil()
	}
	return order_state_history.Register.Set(ctx, order_state_history.Record{
		RecordBase:      information.RecordBase{Period: at},
		CustomerOrderID: order.ID, StateID: *order.StateID, Status: order.Status, AuthorID: author,
	})
}

// AssignCodes gives every line without a code the next one (line_codes).
func AssignCodes(ctx context.Context, codes line_codes.Source, order *CustomerOrder) error {
	lines := make([]*int, len(order.Goods))
	for i := range order.Goods {
		lines[i] = &order.Goods[i].Code
	}
	return line_codes.Assign(ctx, codes, lines)
}

// FillPrices prices lines with a zero price through the configured pricer
// and calculates the corresponding line amounts. The pricer's prices are
// those of the order's price type, with VAT or without it; the order takes
// them as its own amounts are counted (vat.ConvertPrice).
func FillPrices(ctx context.Context, pricer pricing.LinePricer, order *CustomerOrder, priceType price_type.Info, rates vat.Rates) error {
	if !slices.ContainsFunc(order.Goods, func(line GoodsLine) bool { return line.Price.IsZero() }) {
		return nil
	}

	query := pricing.Query{
		Workshop: order.WorkOrderID != nil,
		Date:     order.Date, CurrencyID: order.CurrencyID, WarehouseID: order.Warehouse(), CustomerID: order.CustomerID,
		PriceTypeID: copyID(order.PriceTypeID), OrganizationID: copyID(order.OrganizationID),
		PayerID: copyID(order.PayerID), ContractID: copyID(order.ContractID),
		Lines: make([]pricing.Line, len(order.Goods)),
	}
	byID := make(map[id.ID]*GoodsLine, len(order.Goods))
	for i := range order.Goods {
		line := &order.Goods[i]
		lineID := line.LineID
		if id.IsNil(lineID) {
			lineID = id.New()
		}
		if _, exists := byID[lineID]; exists {
			return apperror.NewInternal(fmt.Errorf("line_prices: duplicate line %s", lineID))
		}
		query.Lines[i] = pricing.Line{LineID: lineID, ItemID: line.ItemID, Quantity: line.Quantity, Price: line.Price}
		byID[lineID] = line
	}
	for i, line := range query.Lines {
		order.Goods[i].LineID = line.LineID
	}
	prices, err := pricer.LinePrices(ctx, query)
	if err != nil {
		return err
	}
	type pricedLine struct {
		line          *GoodsLine
		price, tariff types.MinorUnits
		amount        types.MinorUnits
	}
	calculated := make([]pricedLine, 0, len(prices))
	for lineID, result := range prices {
		line, ok := byID[lineID]
		switch {
		case !ok:
			return apperror.NewInternal(fmt.Errorf("line_prices: unknown line %s", lineID))
		case !line.Price.IsZero():
			return apperror.NewInternal(fmt.Errorf("line_prices: line %s is already priced", lineID))
		case result.Price.IsNegative():
			return apperror.NewInternal(fmt.Errorf("line_prices: negative price for line %s", lineID))
		case result.Price.IsZero():
			continue
		}
		price := result.Price
		if order.PriceTypeID != nil && line.VATRateID != nil {
			price, err = vat.ConvertPrice(price, priceType.WithoutVAT, order.VATMode, rates[*line.VATRateID])
			if err != nil {
				return apperror.NewInternal(fmt.Errorf("line_prices: line %s: %w", lineID, err))
			}
		}
		var tariff types.MinorUnits
		if line.TimeNorm.IsPositive() {
			tariff = price
			price, err = pricing.LineAmount(tariff, line.TimeNorm)
			if err != nil {
				return apperror.NewValidation(fmt.Sprintf("Строка %d: цена работы превышает допустимое значение", line.LineNo))
			}
		}
		amount, err := pricing.LineAmount(price, line.Quantity)
		if err != nil {
			return apperror.NewInternal(fmt.Errorf("line_prices: line %s: %w", lineID, err))
		}
		calculated = append(calculated, pricedLine{line: line, price: price, tariff: tariff, amount: amount})
	}
	for _, result := range calculated {
		result.line.Tariff = result.tariff
		result.line.Price, result.line.Amount = result.price, result.amount
	}
	return nil
}

func copyID(value *id.ID) *id.ID {
	if value == nil {
		return nil
	}
	return new(*value)
}

// ApplyState runs before the order is saved, in its transaction: it gives a
// new order the state of the settings, takes the status of the order's state and,
// for a closed order, works out from the registers how much of each line is
// cancelled and how much reserve is released, so that after the order's
// posting it awaits nothing more and holds no reserve. RegisterMovements
// then stays a function of the document. An order that is not closed
// cancels and releases nothing, so reopening one restores it.
func ApplyState(ctx context.Context, statuses order_state.Statuses, order *CustomerOrder) error {
	if order.StateID == nil {
		values, err := Settings.Get(ctx)
		if err != nil {
			return err
		}
		order.StateID = &values.NewOrderStateID
	}
	status, err := statuses.StatusOf(ctx, *order.StateID)
	if err != nil {
		return err
	}
	order.Status = status
	order.ReleasedReserves = nil
	for i := range order.Goods {
		order.Goods[i].Cancelled, order.Goods[i].Released = 0, 0
	}
	if !status.Closed() {
		return nil
	}
	if err := settlement_parties.ValidateOrganizationReference(order.OrganizationID); err != nil {
		return err
	}

	// What the order's current posting adds: awaited per line, and the
	// order's own reserve less what it released per (item, characteristic, series).
	ownAwaited, ownReserve, err := order.ownMovements(ctx)
	if err != nil {
		return err
	}
	awaited, err := customer_orders.Register.Balances(ctx, accumulation.Filter{"customer_order_id": order.ID})
	if err != nil {
		return err
	}
	reserved, err := stock.Register.Balances(ctx, accumulation.Filter{"organization_id": *order.OrganizationID, "warehouse_id": order.Warehouse(), "customer_order_id": order.ID})
	if err != nil {
		return err
	}
	// Left over once the order is reposted with nothing cancelled or
	// released: the balance now, less the current posting, plus the new one.
	cancel := map[orderLine]types.Quantity{}
	release := map[stockTuple]types.Quantity{}
	for _, b := range awaited {
		cancel[orderLine{b.OrderLine, b.ItemID, b.CharacteristicID}] += b.Quantity
	}
	for _, b := range reserved {
		release[stockTuple{b.ItemID, b.CharacteristicID, b.SeriesID}] += b.Quantity
	}
	for line, q := range ownAwaited {
		cancel[line] -= q
	}
	for key, q := range ownReserve {
		release[key] -= q
	}
	for _, line := range order.Goods {
		cancel[lineOf(line)] += line.Quantity
		release[stockTuple{line.ItemID, analytics.RefOf(line.CharacteristicID), analytics.RefOf(line.SeriesID)}] += line.Reserve
	}

	// Persist exact per-(item, char, series) released reserves deterministically,
	// and roll up the total released per (item, char) onto line.Released for display.
	type itemChar struct {
		item id.ID
		char id.ID
	}
	releasedByLine := map[itemChar]types.Quantity{}
	var releasedList []ReleasedReserve
	for key, qty := range release {
		if !qty.IsPositive() {
			continue
		}
		releasedList = append(releasedList, ReleasedReserve{
			ItemID:           key.item,
			CharacteristicID: key.char,
			SeriesID:         key.series,
			Quantity:         qty,
		})
		releasedByLine[itemChar{key.item, key.char}] += qty
	}
	slices.SortFunc(releasedList, func(a, b ReleasedReserve) int {
		return cmp.Or(
			cmp.Compare(a.ItemID.String(), b.ItemID.String()),
			cmp.Compare(a.CharacteristicID.String(), b.CharacteristicID.String()),
			cmp.Compare(a.SeriesID.String(), b.SeriesID.String()),
		)
	})
	order.ReleasedReserves = releasedList

	for i := range order.Goods {
		line := &order.Goods[i]
		line.Cancelled = max(min(cancel[lineOf(*line)], line.Quantity), 0)
		ic := itemChar{line.ItemID, analytics.RefOf(line.CharacteristicID)}
		line.Released = max(releasedByLine[ic], 0)
		releasedByLine[ic] = 0
	}
	return nil
}

// orderLine is what the customer orders register awaits by within an order.
type orderLine struct {
	line string
	item id.ID
	char id.ID
}

// stockTuple is the exact physical stock key reserved for an order.
type stockTuple struct {
	item   id.ID
	char   id.ID
	series id.ID
}

func lineOf(line GoodsLine) orderLine {
	return orderLine{customer_orders.Line(line.Code), line.ItemID, analytics.RefOf(line.CharacteristicID)}
}

// ownMovements sums what the order's posted movements add to what it awaits,
// per line, and to its reserve, per (item, characteristic, series).
func (e *CustomerOrder) ownMovements(ctx context.Context) (awaited map[orderLine]types.Quantity, reserve map[stockTuple]types.Quantity, err error) {
	awaited, reserve = map[orderLine]types.Quantity{}, map[stockTuple]types.Quantity{}
	orders, err := customer_orders.Register.Movements(ctx, e.ID)
	if err != nil {
		return nil, nil, err
	}
	for _, m := range orders {
		awaited[orderLine{m.OrderLine, m.ItemID, m.CharacteristicID}] += signed(m.RecordType, m.Quantity)
	}
	moves, err := stock.Register.Movements(ctx, e.ID)
	if err != nil {
		return nil, nil, err
	}
	for _, m := range moves {
		if m.CustomerOrderID == e.ID {
			reserve[stockTuple{m.ItemID, m.CharacteristicID, m.SeriesID}] += signed(m.RecordType, m.Quantity)
		}
	}
	return awaited, reserve, nil
}

func signed(kind entity.RecordType, q types.Quantity) types.Quantity {
	if kind == entity.RecordTypeExpense {
		return -q
	}
	return q
}

// CalculateSale applies the shared price, rounding and VAT rules to an
// already classified sale, independently of fulfillment or reservation.
func CalculateSale(ctx context.Context, order *CustomerOrder, priceType price_type.Info, taxes vat.Reader, pricer pricing.LinePricer) error {
	if err := pricing.FillAmounts(order.PricedLines()); err != nil {
		return err
	}
	terms := order.VATTerms()
	terms.PricesWithoutVAT = priceType.WithoutVAT
	rates, err := vat.Fill(ctx, taxes, terms)
	if err != nil {
		return err
	}
	if err := FillPrices(ctx, pricer, order, priceType, rates); err != nil {
		return err
	}
	if err := vat.Calculate(order.VATTerms(), rates); err != nil {
		return err
	}
	return nil
}
