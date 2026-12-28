package content

import (
	"context"
	"slices"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/resource"
	state "github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/work_order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/execution"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/scheduling"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/execution_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

type deskView struct {
	Version int          `json:"version"`
	Status  state.Status `json:"status"`
	Number  string       `json:"number"`
	AsOf    time.Time    `json:"asOf"`
	Tasks   []taskView   `json:"tasks"`
	Plan    []planView   `json:"plan"`
}

type planView struct {
	EmployeeID  id.ID               `json:"employeeId"`
	ResourceIDs []id.ID             `json:"resourceIds"`
	Employee    string              `json:"employee"`
	Windows     []scheduling.Window `json:"windows"`
	Duration    int64               `json:"durationMs"`
}

type taskView struct {
	WorkCode    int              `json:"workCode"`
	Item        string           `json:"item"`
	PerformerID id.ID            `json:"performerId"`
	Performer   string           `json:"performer"`
	Crew        bool             `json:"crew"`
	Share       string           `json:"share"`
	Norm        string           `json:"norm"`
	State       execution.State  `json:"state"`
	Revision    int              `json:"revision"`
	Marks       []execution.Mark `json:"marks"`
	Totals      execution.Totals `json:"totals"`
	History     []entryView      `json:"history"`
	Settlement  *payView         `json:"settlement,omitempty"`
}

type entryView struct {
	Revision int       `json:"revision"`
	Actor    id.ID     `json:"actor"`
	Recorded time.Time `json:"recorded"`
	Action   string    `json:"action"`
	Reason   string    `json:"reason"`
	Target   int       `json:"target"`
	At       time.Time `json:"at"`
	Terms    *payView  `json:"terms,omitempty"`
}

type payView struct {
	Currency      string `json:"currency"`
	Basis         string `json:"basis"`
	PercentBP     int    `json:"percentBp"`
	TargetMinutes int    `json:"targetMinutes"`
	Amount        string `json:"amount"`
}

func taskNames(ctx context.Context, doc *work_order.WorkOrder) (map[string]map[id.ID]string, error) {
	refs := map[string][]id.ID{}
	for _, w := range doc.Works {
		refs["item"] = append(refs["item"], w.ItemID)
	}
	for _, p := range doc.Performers {
		k := assignment(doc.ID, p)
		key := "employee"
		if k.Crew {
			key = "crew"
		}
		refs[key] = append(refs[key], k.Performer)
	}
	names := make(map[string]map[id.ID]string, len(refs))
	for kind, keys := range refs {
		m, err := readableNames(ctx, kind, keys)
		if err != nil {
			return nil, err
		}
		for _, key := range keys {
			if m[key] == "" {
				return nil, apperror.NewForbidden("Нет доступа к работе или исполнителю")
			}
		}
		names[kind] = m
	}
	return names, nil
}

func (d executionDesk) view(finance bool) processing.Handler[executionParams] {
	return func(ctx context.Context, p executionParams) (processing.Result, error) {
		var empty processing.Result
		doc, err := d.load(ctx, p, false, finance)
		if err != nil {
			return empty, err
		}
		names, err := taskNames(ctx, doc)
		if err != nil {
			return empty, err
		}
		tasks, err := execution_repo.Read(ctx, doc.ID)
		if err != nil {
			return empty, err
		}
		result := deskView{Version: doc.Version, Number: doc.Number, Status: doc.Status, AsOf: time.Now().UTC(), Tasks: make([]taskView, 0, len(doc.Performers)), Plan: []planView{}}
		var code string
		var scale int
		if finance {
			units, err := postgres.CurrencyUnits(ctx, []id.ID{doc.CurrencyID})
			if err != nil {
				return empty, err
			}
			unit, ok := units[doc.CurrencyID]
			if !ok {
				return empty, apperror.NewValidation("Проверьте валюту наряда")
			}
			code, scale = unit.Code, unit.DecimalPlaces
		}
		payment := func(terms execution.Terms, amount types.MinorUnits) *payView {
			return &payView{code, terms.Basis.ToDecimal(scale).StringFixed(int32(scale)), terms.PercentBP, terms.TargetMinutes, amount.ToDecimal(scale).StringFixed(int32(scale))}
		}
		items := make(map[int]string, len(doc.Works))
		for _, w := range doc.Works {
			items[w.WorkCode] = names["item"][w.ItemID]
		}
		for _, line := range doc.Performers {
			k := assignment(doc.ID, line)
			t := tasks[k]
			if t == nil {
				return empty, apperror.NewConcurrentModification("Заказ-наряд", doc.ID)
			}
			c := t.Clock
			kind := "employee"
			if k.Crew {
				kind = "crew"
			}
			row := taskView{WorkCode: k.Code, Item: items[k.Code], PerformerID: k.Performer, Performer: names[kind][k.Performer], Crew: k.Crew, Share: line.Share.String(), Norm: t.Hours.String(), State: c.State(), Revision: c.Revision, Marks: append([]execution.Mark{}, c.Marks...), Totals: c.Totals(result.AsOf), History: make([]entryView, 0, len(t.History))}
			for i, e := range t.History {
				if !finance && e.Action == "agree" {
					continue
				}
				h := entryView{Revision: i + 1, Actor: e.Actor, Recorded: e.Recorded, Action: e.Action, Reason: e.Reason, Target: e.Target, At: e.At}
				if finance && e.Terms.PercentBP > 0 {
					h.Terms = payment(e.Terms, e.Amount)
				}
				row.History = append(row.History, h)
			}
			if finance && doc.Status == state.Closed && c.State() == execution.Finished {
				terms := c.Terms
				if terms.Basis != t.Output {
					terms = execution.Terms{Basis: t.Output}
				}
				row.Settlement = payment(terms, terms.Earned(row.Totals.WorkMS))
			}
			result.Tasks = append(result.Tasks, row)
		}
		if err := d.plan(ctx, doc, &result); err != nil {
			return empty, err
		}
		return processing.Output("Задания по наряду", result)
	}
}

// T10 books an employee for an order, not a particular work code. Display
// that employee's union once, even when assigned to several operations.
func (d executionDesk) plan(ctx context.Context, doc *work_order.WorkOrder, out *deskView) error {
	on, err := d.scheduling(ctx)
	if err != nil || !on {
		return err
	}
	if f := security.GetFieldPolicy(ctx, "resource_booking", "read"); f != nil {
		for _, name := range []string{"work_order_id", "organization_id", "posted", "status", "allocations"} {
			if !f.IsFieldAllowed(name) {
				return nil
			}
		}
		for _, name := range []string{"starts_at", "ends_at", "resource_id"} {
			if !f.IsTablePartFieldAllowed("allocations", name) {
				return nil
			}
		}
	}
	ids, err := execution_repo.Bookings(ctx, doc.ID)
	if err != nil {
		return err
	}
	windows := make(map[id.ID][]scheduling.Window)
	resources := make([]id.ID, 0, len(ids))
	for _, key := range ids {
		b, err := d.bookings.ProjectForProcessing(ctx, _desk, key, false)
		if apperror.IsForbidden(err) || apperror.IsNotFound(err) {
			continue
		}
		if err != nil {
			return err
		}
		if !b.Posted || b.DeletionMark || !b.Occupies() || b.WorkOrderID == nil || *b.WorkOrderID != doc.ID || !sameOrganization(b.OrganizationID, doc.OrganizationID) {
			continue
		}
		for _, a := range b.Allocations {
			if !slices.Contains(resources, a.ResourceID) {
				resources = append(resources, a.ResourceID)
			}
			windows[a.ResourceID] = append(windows[a.ResourceID], scheduling.Window{StartsAt: a.StartsAt, EndsAt: a.EndsAt})
		}
	}
	if len(resources) == 0 {
		return nil
	}
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return apperror.NewForbidden("Нет доступа к ресурсам")
	}
	rows, err := reads.ReadIDs(ctx, "resource", resources)
	if apperror.IsForbidden(err) {
		return nil
	}
	if err != nil {
		return err
	}
	byEmployee := make(map[id.ID][]scheduling.Window)
	links := make(map[id.ID][]id.ID)
	for _, r := range rows {
		if r.Fields["kind"] != resource.KindEmployee {
			continue
		}
		employee, ok := r.Fields["employeeId"].(id.ID)
		if !ok || id.IsNil(employee) {
			continue
		}
		links[employee] = append(links[employee], r.ID)
		byEmployee[employee] = append(byEmployee[employee], windows[r.ID]...)
	}
	for _, t := range out.Tasks {
		if t.Crew || len(byEmployee[t.PerformerID]) == 0 {
			continue
		}
		plan := planView{EmployeeID: t.PerformerID, ResourceIDs: links[t.PerformerID], Employee: t.Performer, Windows: scheduling.MergeWindows(byEmployee[t.PerformerID])}
		for _, w := range plan.Windows {
			plan.Duration += w.EndsAt.Sub(w.StartsAt).Milliseconds()
		}
		out.Plan = append(out.Plan, plan)
		delete(byEmployee, t.PerformerID)
	}
	return nil
}
