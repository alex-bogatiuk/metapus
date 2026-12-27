package workshop

import (
	"context"
	"fmt"
	"strings"

	state "github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/work_order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/work_in_progress"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/posting"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// Control is the control of the workshop's register (Register.Control). It
// looks at what the posting, or its cancellation, leaves: a work order in work
// has no more than its lines need, a completed one exactly that and any other
// nothing. An old document that changes none of it is still posted again. The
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
		if line, ok := needed[code]; !ok || line.ItemID != m.ItemID {
			return apperror.NewBusinessRule(CodeOverIssued, fmt.Sprintf("В заказ-наряде нет строки с кодом %d и этой номенклатурой", code))
		}
		given[code] += m.Quantity
	}
	switch {
	case need.Marked || !need.Workshop:
		if len(has) > 0 {
			return notInWork(need)
		}
		return nil
	case !need.Active() || need.Status == state.Completed:
		for _, line := range need.Lines {
			if given[line.Code] != line.Quantity {
				return notInWork(need)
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
