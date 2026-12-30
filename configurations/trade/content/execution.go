package content

import (
	"context"
	"slices"
	"strings"
	"time"

	state "github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/work_order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/resource_booking"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/execution"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/execution_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

const RolePerformer = "performer"
const _desk = "work_execution"

var WorkExecution = registry.NewOption(_desk, "Учёт времени исполнителей", registry.OptionDependsOn(WorkOrders), registry.OptionCanDisable(execution_repo.CanDisable))

type executionParams struct {
	Number        string     `json:"number" meta:"label:Номер наряда" binding:"required,max=100"`
	Version       int        `json:"version,omitempty" meta:"label:Версия наряда"`
	WorkCode      int        `json:"workCode,omitempty" meta:"label:Код работы"`
	PerformerID   *id.ID     `json:"performerId,omitempty" meta:"type:id,label:Исполнитель"`
	Crew          bool       `json:"crew,omitempty" meta:"label:Бригада"`
	Revision      int        `json:"revision,omitempty" meta:"label:Версия задания"`
	Action        string     `json:"action,omitempty" meta:"label:Действие"`
	Reason        string     `json:"reason,omitempty" meta:"label:Причина" binding:"omitempty,max=300"`
	Target        int        `json:"target,omitempty" meta:"label:Номер отметки"`
	At            *time.Time `json:"at,omitempty" meta:"label:Исправленное время"`
	PercentBP     int        `json:"percentBp,omitempty" meta:"label:Сотые доли процента"`
	TargetMinutes int        `json:"targetMinutes,omitempty" meta:"label:Цель в минутах"`
}

type executionDesk struct {
	hold, scheduling func(context.Context) (bool, error)
	orders           *registry.AutoDocument[work_order.WorkOrder, *work_order.WorkOrder]
	bookings         *registry.AutoDocument[resource_booking.ResourceBooking, *resource_booking.ResourceBooking]
}

func registerExecution(reg *registry.Registry, orders *registry.AutoDocument[work_order.WorkOrder, *work_order.WorkOrder]) {
	registry.DeclareOption(reg, WorkExecution)
	d := executionDesk{registry.HoldOption(reg, WorkExecution), registry.HoldOption(reg, ResourceScheduling), orders, registerScheduling(reg)}
	reg.RegisterProcessing(registry.Processing[executionParams]{
		Key: _desk, Label: "Рабочее место исполнителя", Subsystem: "Продажи", Option: WorkExecution.Key(), Description: "Откройте задания по номеру проведённого заказ-наряда.",
		Commands: []processing.Command[executionParams]{
			{Key: "tasks", Label: "Открыть задания", Preview: d.view(false)},
			{Key: "settlement", Label: "Показать расчёт", Restricted: true, Preview: d.view(true)},
			{Key: "clock", Label: "Отметить время", Restricted: true, Run: d.write("clock")},
			{Key: "adjust", Label: "Исправить время", Restricted: true, Run: d.write("adjust")},
			{Key: "agree", Label: "Зафиксировать условия", Restricted: true, Run: d.write("agree")},
		}})
	registry.DeclareRole(reg, registry.Role{Code: RolePerformer, Name: "Исполнитель", Description: "Задания и отметки времени по номеру наряда", Grants: []string{
		"processing:work_execution:run", "processing:work_execution:clock", "catalog:item:read", "catalog:employee:read", "catalog:crew:read", "catalog:resource:read"}})
	registry.DeclareRole(reg, registry.Role{Code: registry.RoleManager, Grants: []string{"processing:work_execution:run", "processing:work_execution:clock", "processing:work_execution:adjust"}})
	registry.DeclareRole(reg, registry.Role{Code: registry.RoleAccountant, Grants: []string{"processing:work_execution:run", "processing:work_execution:settlement", "processing:work_execution:agree", "report:" + PieceworkReport + ":read"}})
}

func assignment(order id.ID, p work_order.PerformerLine) execution.Assignment {
	k := execution.Assignment{Order: order, Code: p.WorkCode, Crew: p.CrewID != nil}
	if k.Crew {
		k.Performer = *p.CrewID
	} else if p.EmployeeID != nil {
		k.Performer = *p.EmployeeID
	}
	return k
}

func stopExecution(ctx context.Context, doc *work_order.WorkOrder) error {
	return execution_repo.CheckStopped(ctx, doc.ID)
}

// The work order and clock commands serialize on the same document row.
// Changes to price or shares require new approval if the output changes.
func guardExecution(ctx context.Context, doc, old *work_order.WorkOrder) error {
	if doc.Status != state.Working {
		if err := stopExecution(ctx, doc); err != nil {
			return err
		}
	}
	tasks, err := execution_repo.Tracked(ctx, doc.ID)
	if err != nil {
		return err
	}
	if len(tasks) > 0 && (doc.CurrencyID != old.CurrencyID || !sameOrganization(doc.OrganizationID, old.OrganizationID)) {
		return apperror.NewValidation("Нельзя менять организацию или валюту наряда с историей времени")
	}
	for k, status := range tasks {
		if status == execution.Ready {
			continue
		}
		same := slices.ContainsFunc(doc.Performers, func(p work_order.PerformerLine) bool { return assignment(doc.ID, p) == k })
		for _, w := range old.Works {
			if w.WorkCode == k.Code {
				same = same && slices.ContainsFunc(doc.Works, func(n work_order.WorkLine) bool { return n.WorkCode == k.Code && n.ItemID == w.ItemID })
			}
		}
		if !same {
			return apperror.NewValidation("Нельзя менять работу или исполнителя при учтённом времени")
		}
	}
	return nil
}

func sameOrganization(a, b *id.ID) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

func (d executionDesk) load(ctx context.Context, p executionParams, lock, finance bool) (*work_order.WorkOrder, error) {
	on, err := d.hold(ctx)
	if err != nil {
		return nil, err
	}
	if !on {
		return nil, apperror.NewBusinessRule(apperror.CodeOptionDisabled, "Включите учёт времени исполнителей")
	}
	number := strings.TrimSpace(p.Number)
	key, err := execution_repo.ByNumber(ctx, number)
	if err != nil {
		return nil, err
	}
	doc, err := d.orders.ProjectForProcessing(ctx, _desk, key, lock)
	if err != nil {
		if apperror.IsForbidden(err) || apperror.IsNotFound(err) {
			return nil, apperror.NewNotFound("Заказ-наряд", number)
		}
		return nil, err
	}
	if doc.Number != number || !doc.Posted || doc.DeletionMark {
		return nil, apperror.NewNotFound("Заказ-наряд", number)
	}
	if !executionFields(ctx, finance) {
		return nil, apperror.NewForbidden("Недостаточно прав на поля задания")
	}
	if finance {
		reads, ok := readaccess.FromContext(ctx)
		if !ok {
			return nil, apperror.NewForbidden("Нет доступа к расчёту")
		}
		if _, err := reads.Require(ctx, "work_order"); err != nil {
			return nil, err
		}
		if _, err := reads.ReadOne(ctx, "currency", doc.CurrencyID); err != nil {
			return nil, err
		}
	}
	return doc, nil
}

func executionFields(ctx context.Context, finance bool) bool {
	if finance {
		if f := security.GetFieldPolicy(ctx, "currency", "read"); f != nil && (!f.IsFieldAllowed("iso_code") || !f.IsFieldAllowed("decimal_places")) {
			return false
		}
	}
	f := security.GetFieldPolicy(ctx, "work_order", "read")
	if f == nil {
		return true
	}
	for _, name := range []string{"number", "posted", "status", "works", "performers", "organization_id"} {
		if !f.IsFieldAllowed(name) {
			return false
		}
	}
	for _, name := range []string{"work_code", "item_id", "quantity", "time_norm"} {
		if !f.IsTablePartFieldAllowed("works", name) {
			return false
		}
	}
	for _, name := range []string{"work_code", "employee_id", "crew_id", "share", "line_no"} {
		if !f.IsTablePartFieldAllowed("performers", name) {
			return false
		}
	}
	return !finance || f.IsFieldAllowed("currency_id") && f.IsTablePartFieldAllowed("works", "total")
}

func (d executionDesk) write(command string) processing.Handler[executionParams] {
	return func(ctx context.Context, p executionParams) (processing.Result, error) {
		var out processing.Result
		doc, err := d.load(ctx, p, true, command == "agree")
		if err != nil {
			return out, err
		}
		if p.PerformerID == nil || p.Version != doc.Version {
			return out, apperror.NewConcurrentModification("Заказ-наряд", doc.ID)
		}
		k := execution.Assignment{Order: doc.ID, Code: p.WorkCode, Performer: *p.PerformerID, Crew: p.Crew}
		if !slices.ContainsFunc(doc.Performers, func(line work_order.PerformerLine) bool { return assignment(doc.ID, line) == k }) {
			return out, apperror.NewForbidden("Нет доступа к заданию")
		}
		if _, err := taskNames(ctx, doc); err != nil {
			return out, err
		}
		tasks, err := execution_repo.Read(ctx, doc.ID)
		if err != nil {
			return out, err
		}
		t := tasks[k]
		if t == nil || t.Clock.Revision != p.Revision {
			return out, apperror.NewConcurrentModification("Задание", doc.ID)
		}
		now := time.Now().UTC().Truncate(time.Millisecond)
		change := execution.Change{Action: p.Action, At: now, Reason: strings.TrimSpace(p.Reason)}
		valid := false
		switch command {
		case "clock":
			valid = doc.Status == state.Working && slices.Contains([]string{"start", "pause", "idle", "resume", "finish"}, p.Action)
		case "adjust":
			valid = p.Action == "void" || p.Action == "restart" && doc.Status == state.Working || p.Action == "correct" && p.At != nil
			if p.Action == "correct" && p.At != nil {
				if f := security.GetFieldPolicy(ctx, "work_order", "read"); f != nil && !f.IsFieldAllowed("completed_at") {
					return out, apperror.NewForbidden("Нет доступа к времени выполнения наряда")
				}
				change.Target = p.Target
				change.At = p.At.UTC().Truncate(time.Millisecond)
				if doc.CompletedAt != nil && change.At.After(*doc.CompletedAt) {
					return out, apperror.NewValidation("Отметка позже выполнения наряда")
				}
			}
		case "agree":
			valid = doc.Status == state.Closed && p.Action == "agree"
		}
		if !valid || p.Action != "correct" && (p.At != nil || p.Target != 0) || command != "agree" && (p.PercentBP != 0 || p.TargetMinutes != 0) {
			return out, apperror.NewValidation("Проверьте действие, этап наряда и параметры команды")
		}
		next, err := t.Clock.Apply(change, execution.Terms{Basis: t.Output, PercentBP: p.PercentBP, TargetMinutes: p.TargetMinutes}, now)
		if err != nil {
			return out, err
		}
		actor, err := id.Parse(appctx.GetUserID(ctx))
		if err != nil {
			return out, apperror.NewForbidden("Нет автора отметки")
		}
		if err := execution_repo.Append(ctx, k, next, execution_repo.Entry{Actor: actor, Recorded: now, Change: change}); err != nil {
			return out, err
		}
		return processing.Result{Message: "Изменение записано"}, nil
	}
}
