// Package workshop keeps what a work order has taken from the warehouse and
// not consumed yet (цеховой учёт): the issues to the workshop, the returns from
// it and the closing of the work order that consumes the rest.
//
// An issue gives goods to a line of the work order's goods or materials and
// takes them from the warehouse at once; the register of the workshop
// (work_in_progress) holds them until they are returned or the work order is
// closed. A work order is kept this way from the start of its work to its end
// (WorkOrder.WorkshopStock), whatever happens to the option meanwhile: without it
// closing takes the goods straight from the warehouse.
//
// Goods come from three places, and the issue tells them apart (planIssue): the
// reserve of the order that supplies the work order, the free stock for what
// nobody has ordered, and the free stock instead of what the order still awaits.
// The first and the last settle what the order awaits, so what the workshop has
// and what the order awaits never add up to more than the line needs.
//
// A transaction takes the rows in the order of package work_supply: the work
// order, its customer order, then the balances of the registers.
package workshop

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	state "github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/work_order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/work_in_progress"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/work_supply"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/posting"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

const (
	// CodeOverIssued refuses to give a line more than it needs.
	CodeOverIssued = "WORKSHOP_OVER_ISSUED"
	// CodeOverReturned refuses to return more than the workshop has.
	CodeOverReturned = "WORKSHOP_OVER_RETURNED"
	// CodeHasGoods refuses a change of a work order that would lose what the
	// workshop has for it.
	CodeHasGoods = "WORKSHOP_HAS_GOODS"
	// CodeNotIssued refuses to complete a work order whose goods the workshop
	// was not given.
	CodeNotIssued = "WORKSHOP_NOT_ISSUED"
	// CodeNotInWork refuses to move goods for a work order that is not in work,
	// or is kept without the workshop.
	CodeNotInWork = "WORKSHOP_ORDER_NOT_IN_WORK"
	// CodeLaterMonth refuses to close a work order in a month before the goods
	// were given.
	CodeLaterMonth = "WORKSHOP_LATER_MONTH"
	// CodeBeforeIssue refuses a return dated before its goods were given.
	CodeBeforeIssue = "WORKSHOP_RETURN_BEFORE_ISSUE"
	// CodeDisabled refuses to leave goods in the workshop while the option is
	// disabled, and CodeNotEmpty to disable it while there are some.
	CodeDisabled = "WORKSHOP_STOCK_DISABLED"
	CodeNotEmpty = "WORKSHOP_STOCK_NOT_EMPTY"
)

// maxNamed keeps a message readable.
const maxNamed = 5

// Document is an issue to the workshop or a return from it.
type Document interface {
	posting.Postable
	Operation() Operation
	Person() Person
	// Follow gives the document the plan its movements are made by.
	Follow(plan *Plan)
}

// Operation is what an issue or a return says.
type Operation struct {
	Return    bool
	Document  id.ID
	Date      time.Time
	WorkOrder *id.ID
	Warehouse id.ID
	// Organization points at the document's field: it is the work order's.
	Organization **id.ID
	Lines        []Line
}

// Person is the employee who took the goods or brought them back. Employee
// points at the document's field.
type Person struct {
	Employee     **id.ID
	Field, Label string
}

// Line gives a line of the work order a quantity or takes it back. Code points
// at the document's field: it names the line of the work order.
type Line struct {
	LineNo           int
	Code             **int
	ItemID           id.ID
	CharacteristicID *id.ID
	SeriesID         *id.ID
	Quantity         types.Quantity
	BinID            *id.ID
}

// Reader reads what the checks need; the configuration's storage implements
// it (infrastructure/storage/postgres/workshop_repo).
type Reader interface {
	work_supply.Reader
	// LockFor locks the work order and those the recorder has moved goods for, in
	// the order of their IDs, then the customer orders that supply them.
	LockFor(ctx context.Context, recorder id.ID, workOrder *id.ID) error
	// Movers are the documents that moved goods of the lines for the work order:
	// its issues, or its returns.
	Movers(ctx context.Context, workOrder id.ID, returns bool, lines []string) ([]entity.TypedRef, error)
	// EmployeeWorks tells an employee who is not marked for deletion.
	EmployeeWorks(ctx context.Context, employee id.ID) (bool, error)
	// LastMoved is the date of the last issue or return, zero without any.
	LastMoved(ctx context.Context, workOrder id.ID) (time.Time, error)
}

// Access tells what the user may see. Code of the server itself may see all.
type Access interface {
	work_supply.Access
	// MayReadWorkshop is about what the workshop has of an organization's goods.
	MayReadWorkshop(ctx context.Context, organization id.ID) bool
}

// Enabled tells whether the option is enabled, until the transaction ends.
type Enabled func(ctx context.Context) (bool, error)

func byCode(lines []work_supply.NeedLine) map[int]work_supply.NeedLine {
	found := make(map[int]work_supply.NeedLine, len(lines))
	for _, line := range lines {
		found[line.Code] = line
	}
	return found
}

// NotInWork tells why a work order gets nothing from the warehouse and gives
// nothing back, nil when it does.
func NotInWork(need *work_supply.Need) error {
	var why string
	switch {
	case need.Marked:
		why = "Заказ-наряд помечен на удаление"
	case need.Status == state.Draft:
		why = "Работы по заказ-наряду ещё не начаты. Переведите его в работу"
	case need.Status == state.Completed:
		why = "Работы по заказ-наряду выполнены. Верните его в работу, чтобы выдать или вернуть детали"
	case need.Status == state.Closed:
		why = "Заказ-наряд закрыт. Возобновите его, чтобы выдать или вернуть детали"
	case need.Status == state.Cancelled:
		why = "Заказ-наряд отменён"
	case !need.Workshop:
		why = "Работы по заказ-наряду начаты без цехового учёта: товары и материалы спишет со склада закрытие наряда"
	default:
		return nil
	}
	return apperror.NewBusinessRule(CodeNotInWork, why).WithDetail("field", "workOrderId")
}

// quantity shows a quantity without trailing zeros.
func quantity(q types.Quantity) string {
	text := q.String()
	if strings.Contains(text, ".") {
		text = strings.TrimRight(strings.TrimRight(text, "0"), ".")
	}
	return text
}

// itemNames names the goods for a message, «Масло»; an item the user may not
// read is told by its line only.
func itemNames(ctx context.Context, items []id.ID) (func(id.ID) string, error) {
	refs := make([]entity.TypedRef, len(items))
	for i, key := range items {
		refs[i] = entity.NewTypedRef(item.Definition.Key, key)
	}
	named, err := work_in_progress.Register.Present(ctx, refs)
	if err != nil {
		return nil, err
	}
	return func(key id.ID) string {
		if name := named[entity.NewTypedRef(item.Definition.Key, key)].Presentation; name != "" {
			return " «" + name + "»"
		}
		return ""
	}, nil
}

// withMovers ends a refusal with the documents that moved the goods, as links.
// Documents the user may not read are not told of.
func withMovers(ctx context.Context, code, message, lead string, movers []entity.TypedRef) error {
	named, err := work_in_progress.Register.Present(ctx, movers)
	if err != nil {
		return err
	}
	var numbers []string
	var links []apperror.ObjectLink
	rest := 0
	for _, mover := range movers {
		document, ok := named[mover]
		if !ok || document.Presentation == "" {
			continue
		}
		if len(numbers) == maxNamed {
			rest++
			continue
		}
		number := document.Number
		if number == "" {
			number = document.Presentation
		}
		numbers = append(numbers, number)
		links = append(links, apperror.ObjectLink{Name: number, URL: document.URL()})
	}
	if len(numbers) > 0 {
		message += ". " + lead + ": " + strings.Join(numbers, ", ")
		if rest > 0 {
			message += fmt.Sprintf(" и ещё %d", rest)
		}
	}
	refusal := apperror.NewBusinessRule(code, message)
	if len(links) > 0 {
		refusal = refusal.WithObjects(links...)
	}
	return refusal
}

// listed joins the first of the parts of a message.
func listed(parts []string) string {
	if rest := len(parts) - maxNamed; rest > 0 {
		return strings.Join(parts[:maxNamed], "; ") + fmt.Sprintf("; и ещё %d", rest)
	}
	return strings.Join(parts, "; ")
}

func sortedCodes[V any](byCode map[int]V) []int {
	codes := make([]int, 0, len(byCode))
	for code := range byCode {
		codes = append(codes, code)
	}
	slices.Sort(codes)
	return codes
}
