package workshop

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/analytics"
	state "github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/work_order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/work_in_progress"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/posting"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Control is the control of the workshop's register (Register.Control). It
// looks at what the posting, or its cancellation, leaves: a work order in work
// has no more than its lines need, a completed one exactly that and any other
// nothing, and on no day more has left the workshop than came to it. An old document that changes none of it is still posted again. The
// work order's row is locked by then.
func Control(reader Reader, enabled Enabled) func(context.Context, posting.Postable, []work_in_progress.Movement) error {
	return func(ctx context.Context, doc posting.Postable, balances []work_in_progress.Movement) error {
		var orders []id.ID
		seen := map[id.ID]bool{}
		left := false
		for _, b := range balances {
			left = left || !b.Quantity.IsZero()
			if !seen[b.WorkOrderID] {
				seen[b.WorkOrderID] = true
				orders = append(orders, b.WorkOrderID)
			}
		}
		if left {
			on, err := enabled(ctx)
			if err != nil {
				return err
			}
			if !on {
				return apperror.NewBusinessRule(CodeDisabled, "Цеховой учёт выключен. Включите его в настройках, чтобы провести этот документ")
			}
		}
		if order, ok := doc.(*work_order.WorkOrder); ok {
			if left && order.Status == state.Closed {
				return apperror.NewBusinessRule(CodeHasGoods, "Пока заказ-наряд закрывался, детали в цехе изменились. Закройте его ещё раз")
			}
			return nil // SaveWorkOrder has checked the lines
		}
		for _, order := range orders {
			if err := checkLeft(ctx, reader, order); err != nil {
				return err
			}
			if err := checkDays(ctx, order); err != nil {
				return err
			}
		}
		return nil
	}
}

func checkLeft(ctx context.Context, reader Reader, workOrder id.ID) error {
	need, err := reader.WorkOrder(ctx, workOrder)
	if err != nil {
		return err
	}
	if need == nil {
		return unknownWorkOrder()
	}
	has, err := issued(ctx, workOrder)
	if err != nil {
		return err
	}
	needed, given := byCode(need.Lines), map[int]types.Quantity{}
	for _, m := range has {
		code, err := codeOf(m)
		if err != nil {
			return err
		}
		if line, ok := needed[code]; !ok || line.ItemID != m.ItemID || analytics.RefOf(line.CharacteristicID) != m.CharacteristicID {
			return apperror.NewBusinessRule(CodeOverIssued, fmt.Sprintf("В заказ-наряде нет строки с кодом %d и этой номенклатурой и характеристикой", code))
		}
		given[code] += m.Quantity
	}
	switch {
	case need.Marked || !need.Workshop:
		if len(has) > 0 {
			return NotInWork(need)
		}
		return nil
	case !need.Active() || need.Status == state.Completed:
		for _, line := range need.Lines {
			if given[line.Code] != line.Quantity {
				return NotInWork(need)
			}
		}
		return nil
	}
	awaited := map[int]types.Quantity{}
	order, err := reader.Order(ctx, workOrder)
	if err != nil {
		return err
	}
	if order != nil && order.Moves {
		for _, line := range order.Lines {
			awaited[line.WorkOrderLine] = line.Awaited()
		}
	}
	for _, line := range need.Lines {
		if has := given[line.Code]; has.IsPositive() && has+awaited[line.Code] > line.Quantity {
			return apperror.NewBusinessRule(CodeOverIssued, fmt.Sprintf(
				"Строка наряда %d: в цехе станет %s, и ещё %s ждёт обеспечивающий заказ, а по наряду нужно %s. Сначала уменьшите заказ или верните детали",
				line.Code, quantity(has), quantity(awaited[line.Code]), quantity(line.Quantity)))
		}
	}
	return nil
}

// checkDays refuses a return dated before the day its goods were given, and an
// issue moved past their return. The cost follows the dates: such a return would
// bring to the warehouse goods that no month has given the workshop yet. Within a
// day the order does not matter.
func checkDays(ctx context.Context, workOrder id.ID) error {
	moved, err := work_in_progress.Register.MovementsBetween(ctx, time.Time{}, time.Time{}, accumulation.Filter{"work_order_id": workOrder})
	if err != nil {
		return err
	}
	location, err := work_in_progress.Register.Location(ctx)
	if err != nil {
		return err
	}
	type goods struct {
		line                  string
		item, char, series    id.ID
		warehouse             id.ID
	}
	type turn struct{ given, taken types.Quantity }
	has := map[goods]turn{}
	for i, m := range moved {
		key := goods{m.LineCode, m.ItemID, m.CharacteristicID, m.SeriesID, m.WarehouseID}
		t := has[key]
		if m.RecordType == entity.RecordTypeReceipt {
			t.given += m.Quantity
		} else {
			t.taken += m.Quantity
		}
		has[key] = t
		day := types.DateOf(m.Period, location)
		if i+1 < len(moved) && types.DateOf(moved[i+1].Period, location) == day {
			continue // the day is not over
		}
		for _, key := range slices.SortedFunc(maps.Keys(has), func(a, b goods) int {
			return cmp.Or(
				cmp.Compare(a.line, b.line),
				cmp.Compare(a.warehouse.String(), b.warehouse.String()),
				cmp.Compare(a.item.String(), b.item.String()),
				cmp.Compare(a.char.String(), b.char.String()),
				cmp.Compare(a.series.String(), b.series.String()),
			)
		}) {
			t := has[key]
			if t.taken <= t.given {
				continue
			}
			name, err := itemNames(ctx, []id.ID{key.item})
			if err != nil {
				return err
			}
			return apperror.NewBusinessRule(CodeBeforeIssue, fmt.Sprintf(
				"Возврат датирован раньше выдачи. Строка наряда %s%s: к концу %s возвращено %s, а выдано с этого склада %s. Поставьте в возврате дату не раньше выдачи",
				key.line, name(key.item), m.Period.In(location).Format("02.01.2006"), quantity(t.taken), quantity(t.given))).WithDetail("field", "date")
		}
	}
	return nil
}

// Occupied reads the numbers of the work orders the workshop has goods for, up
// to limit.
type Occupied func(ctx context.Context, limit int) ([]string, error)

// CanDisable is the check before the option is disabled: nobody could return
// or consume what the workshop has.
func CanDisable(occupied Occupied) func(context.Context) error {
	return func(ctx context.Context) error {
		orders, err := occupied(ctx, maxNamed+1)
		if err != nil || len(orders) == 0 {
			return err
		}
		more := ""
		if len(orders) > maxNamed {
			orders, more = orders[:maxNamed], " и другие"
		}
		return apperror.NewBusinessRule(CodeNotEmpty, fmt.Sprintf(
			"Цеховой учёт нельзя выключить, пока в цехе есть детали. Заказ-наряды: %s%s. Закройте эти наряды или оформите возврат из цеха",
			strings.Join(orders, ", "), more))
	}
}
