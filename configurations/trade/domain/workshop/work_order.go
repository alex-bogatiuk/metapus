package workshop

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	state "github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/work_order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/work_in_progress"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// SaveWorkOrder runs before a work order is saved, once its status is known and
// its row is locked. It decides whether the work order is kept with the
// workshop and refuses a change that would lose what the workshop has for it;
// one that is completed or closed must have been given all it needs.
func SaveWorkOrder(ctx context.Context, reader Reader, enabled Enabled, doc, stored *work_order.WorkOrder) error {
	on, err := enabled(ctx)
	if err != nil {
		return err
	}
	has, err := issued(ctx, doc.ID)
	if err != nil {
		return err
	}
	begun := func(e *work_order.WorkOrder) bool {
		return e != nil && e.Status != state.Draft && e.Status != state.Cancelled
	}
	switch {
	case !begun(doc):
		doc.WorkshopStock = false
		if len(has) > 0 {
			return hasGoods(ctx, reader, doc.ID, has, "Сначала верните детали на склад документом «Возврат из цеха»")
		}
		return nil
	case !begun(stored):
		doc.WorkshopStock = on
	default:
		doc.WorkshopStock = stored.WorkshopStock
	}
	if doc.WorkshopStock && !on {
		if len(has) > 0 {
			return apperror.NewBusinessRule(CodeDisabled, "Цеховой учёт выключен, а детали по этому наряду выдавали в цех. Включите его в настройках, чтобы изменить наряд")
		}
		doc.WorkshopStock = false // nothing was given: closing takes the goods itself
	}
	if !doc.WorkshopStock {
		return nil
	}
	if err := checkLines(ctx, reader, doc, has); err != nil {
		return err
	}
	if doc.Status == state.Working {
		return nil
	}
	return checkIssued(ctx, doc, has)
}

// CheckDeletion refuses to mark a work order for deletion while the workshop
// has goods for it.
func CheckDeletion(ctx context.Context, reader Reader, doc *work_order.WorkOrder) error {
	has, err := issued(ctx, doc.ID)
	if err != nil || len(has) == 0 {
		return err
	}
	return hasGoods(ctx, reader, doc.ID, has, "Сначала верните детали на склад документом «Возврат из цеха»")
}

// Consume gives a work order that is about to be posted what it consumes: all
// the workshop has for it. The goods leave the workshop on the day of the work
// order, or on the day the last of them came or went, when that is later.
func Consume(ctx context.Context, reader Reader, doc *work_order.WorkOrder) error {
	if !doc.WorkshopStock || doc.Status != state.Closed {
		return nil
	}
	has, err := issued(ctx, doc.ID)
	if err != nil {
		return err
	}
	last, err := reader.LastMoved(ctx, doc.ID)
	if err != nil {
		return err
	}
	location, err := work_in_progress.Register.Location(ctx)
	if err != nil {
		return err
	}
	if types.DateOf(last, location).MonthStart().Start(location).After(types.DateOf(doc.Date, location).MonthStart().Start(location)) {
		return apperror.NewBusinessRule(CodeLaterMonth, fmt.Sprintf(
			"Последняя выдача или возврат по наряду — %s, а наряд датирован более ранним месяцем. Поставьте в наряде дату не раньше этого месяца: в нём учтутся выручка и расход деталей",
			last.In(location).Format("02.01.2006"))).WithDetail("field", "date")
	}
	at := doc.Date
	if last.After(at) {
		at = last
	}
	consumed := make([]work_in_progress.Movement, len(has))
	for i, m := range has {
		m.MovementBase = entity.MovementBase{Period: at}
		consumed[i] = m
	}
	doc.Consume(consumed)
	return nil
}

// issued is what the workshop was given for a work order and has not returned.
// What the work order itself has consumed counts too: closing it again consumes
// the same, and reopening it brings the goods back.
func issued(ctx context.Context, workOrder id.ID) ([]work_in_progress.Movement, error) {
	has, err := work_in_progress.Register.Balances(ctx, accumulation.Filter{"work_order_id": workOrder})
	if err != nil {
		return nil, err
	}
	consumed, err := work_in_progress.Register.Movements(ctx, workOrder)
	if err != nil {
		return nil, err
	}
	total := map[work_in_progress.Movement]types.Quantity{}
	for _, m := range append(has, consumed...) {
		q := m.Quantity
		m.MovementBase, m.WorkCode, m.Quantity = entity.MovementBase{}, "", 0
		total[m] += q
	}
	var rows []work_in_progress.Movement
	codes := map[string]int{}
	for m, q := range total {
		if q.IsZero() {
			continue
		}
		if codes[m.LineCode], err = codeOf(m); err != nil {
			return nil, err
		}
		m.Quantity = q
		rows = append(rows, m)
	}
	slices.SortFunc(rows, func(a, b work_in_progress.Movement) int {
		return cmp.Or(
			cmp.Compare(codes[a.LineCode], codes[b.LineCode]),
			cmp.Compare(a.WarehouseID.String(), b.WarehouseID.String()),
			cmp.Compare(a.CharacteristicID.String(), b.CharacteristicID.String()),
			cmp.Compare(a.SeriesID.String(), b.SeriesID.String()),
			cmp.Compare(a.CustomerOrderID.String(), b.CustomerOrderID.String()),
		)
	})
	return rows, nil
}

// checkLines refuses to take a line with goods in the workshop away, to put
// another item into it or to need less than it was given.
func checkLines(ctx context.Context, reader Reader, doc *work_order.WorkOrder, has []work_in_progress.Movement) error {
	if len(has) == 0 {
		return nil
	}
	if doc.OrganizationID == nil || *doc.OrganizationID != has[0].OrganizationID {
		return hasGoods(ctx, reader, doc.ID, has, "Чтобы сменить организацию, сначала верните детали на склад")
	}
	lines := map[string]work_order.StockLine{}
	for _, line := range doc.StockLines() {
		lines[work_in_progress.Line(*line.Code)] = line
	}
	given := map[string]types.Quantity{}
	for _, m := range has {
		given[m.LineCode] += m.Quantity
	}
	var lost []work_in_progress.Movement
	for _, m := range has {
		if line, ok := lines[m.LineCode]; !ok || line.ItemID != m.ItemID || analytics.RefOf(line.CharacteristicID) != m.CharacteristicID || line.Quantity < given[m.LineCode] {
			lost = append(lost, m)
		}
	}
	if len(lost) == 0 {
		return nil
	}
	return hasGoods(ctx, reader, doc.ID, lost, "Строку нельзя удалить, заменить в ней номенклатуру или характеристику, либо оставить меньше выданного. Сначала оформите «Возврат из цеха»")
}

// hasGoods names the goods the workshop has and the issues that gave them.
func hasGoods(ctx context.Context, reader Reader, workOrder id.ID, has []work_in_progress.Movement, advice string) error {
	items, codes := make([]id.ID, len(has)), []string{}
	given := map[string]types.Quantity{}
	for i, m := range has {
		items[i] = m.ItemID
		if _, ok := given[m.LineCode]; !ok {
			codes = append(codes, m.LineCode)
		}
		given[m.LineCode] += m.Quantity
	}
	name, err := itemNames(ctx, items)
	if err != nil {
		return err
	}
	var parts []string
	told := map[string]bool{}
	for _, m := range has {
		if !told[m.LineCode] {
			told[m.LineCode] = true
			parts = append(parts, fmt.Sprintf("строка %s%s — %s", m.LineCode, name(m.ItemID), quantity(given[m.LineCode])))
		}
	}
	movers, err := reader.Movers(ctx, workOrder, false, codes)
	if err != nil {
		return err
	}
	return withMovers(ctx, CodeHasGoods, "По наряду в цехе есть детали: "+listed(parts)+". "+advice, "Выдали документами", movers)
}

func checkIssued(ctx context.Context, doc *work_order.WorkOrder, has []work_in_progress.Movement) error {
	given := map[string]types.Quantity{}
	for _, m := range has {
		given[m.LineCode] += m.Quantity
	}
	lines := doc.StockLines()
	items := make([]id.ID, len(lines))
	for i, line := range lines {
		items[i] = line.ItemID
	}
	name, err := itemNames(ctx, items)
	if err != nil {
		return err
	}
	var short []string
	for _, line := range lines {
		if has := given[work_in_progress.Line(*line.Code)]; has < line.Quantity {
			short = append(short, fmt.Sprintf("строка %d%s — выдано %s из %s", *line.Code, name(line.ItemID), quantity(has), quantity(line.Quantity)))
		}
	}
	if len(short) == 0 {
		return nil
	}
	return apperror.NewBusinessRule(CodeNotIssued, "В цех выдано не всё, что указано в наряде: "+listed(short)+". Выдайте остальное или уменьшите количество в наряде")
}
