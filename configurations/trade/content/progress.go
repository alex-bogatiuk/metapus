package content

import (
	"context"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/execution"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/execution_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
)

// WorkProgress is the non-financial part of an order's tasks. Assignment
// comes from the order even when time tracking is disabled.
type WorkProgress struct {
	Code      int              `json:"code"`
	Work      string           `json:"work"`
	Performer string           `json:"performer,omitempty"`
	Share     string           `json:"share,omitempty"`
	State     execution.State  `json:"state,omitempty"`
	Since     *time.Time       `json:"since,omitempty"`
	Reason    string           `json:"reason,omitempty"`
	Totals    execution.Totals `json:"totals"`
}

// OrderProgress requires the caller's readable order projection. Track only
// when both the option and access to the execution desk have been checked.
func OrderProgress(ctx context.Context, doc *work_order.WorkOrder, track bool, asOf time.Time) ([]WorkProgress, error) {
	reads, ok := readaccess.FromContext(ctx)
	if !ok || !executionFields(ctx, false) || reads.RequireFields(ctx, "work_order", "works.work_code", "works.quantity", "works.item_id", "works.time_norm", "performers.work_code", "performers.employee_id", "performers.crew_id", "performers.share") != nil {
		return nil, apperror.NewForbidden("Нет доступа к полям задания")
	}
	names, err := taskNames(ctx, doc)
	if err != nil {
		return nil, err
	}
	var tasks map[execution.Assignment]*execution_repo.Task
	if track && doc.Posted {
		tasks, err = execution_repo.Read(ctx, doc.ID)
		if err != nil {
			return nil, err
		}
	}
	assigned := make(map[int][]WorkProgress, len(doc.Works))
	for _, line := range doc.Performers {
		k := assignment(doc.ID, line)
		kind := "employee"
		if k.Crew {
			kind = "crew"
		}
		row := WorkProgress{Code: k.Code, Performer: names[kind][k.Performer], Share: line.Share.String()}
		if task := tasks[k]; task != nil {
			c := task.Clock
			row.State, row.Totals = c.State(), c.Totals(asOf)
			if len(c.Marks) > 0 {
				last := c.Marks[len(c.Marks)-1]
				row.Since = &last.At
				if row.State == execution.Idle {
					row.Reason = task.History[last.Revision-1].Reason
				}
			}
		}
		assigned[k.Code] = append(assigned[k.Code], row)
	}
	rows := make([]WorkProgress, 0, len(doc.Works)+len(doc.Performers))
	for _, work := range doc.Works {
		group := assigned[work.WorkCode]
		if len(group) == 0 {
			group = []WorkProgress{{Code: work.WorkCode}}
		}
		for _, row := range group {
			row.Work = names["item"][work.ItemID]
			rows = append(rows, row)
		}
	}
	return rows, nil
}
