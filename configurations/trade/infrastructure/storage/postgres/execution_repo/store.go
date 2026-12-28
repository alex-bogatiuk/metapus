package execution_repo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/execution"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// The caller checks the scoped document projection before using the ID.
func ByNumber(ctx context.Context, number string) (id.ID, error) {
	var key id.ID
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, "SELECT id FROM doc_work_orders WHERE number=$1 AND number<>'' AND NOT deletion_mark", number).Scan(&key)
	if errors.Is(err, pgx.ErrNoRows) {
		return key, apperror.NewNotFound("Заказ-наряд", number)
	}
	return key, err
}

// Tracked avoids reading prices, norms and the event log on ordinary order saves.
func Tracked(ctx context.Context, order id.ID) (map[execution.Assignment]execution.State, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `SELECT work_code,performer_id,crew,state FROM trade_execution_current WHERE document_id=$1`, order)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tracked := make(map[execution.Assignment]execution.State)
	for rows.Next() {
		key := execution.Assignment{Order: order}
		var state execution.State
		if err := rows.Scan(&key.Code, &key.Performer, &key.Crew, &state); err != nil {
			return nil, err
		}
		tracked[key] = state
	}
	return tracked, rows.Err()
}

type Entry struct {
	execution.Change
	Actor    id.ID
	Recorded time.Time
	Terms    execution.Terms
	Amount   types.MinorUnits
}
type Task struct {
	Clock   execution.Clock
	History []Entry
	Hours   types.Quantity
	Output  types.MinorUnits
}

// Read is called after the order lock for writes. Only authorized assignments
// from the document projection are included in responses.
func Read(ctx context.Context, order id.ID) (map[execution.Assignment]*Task, error) {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	rows, err := q.Query(ctx, `SELECT work_code,coalesce(employee_id,crew_id),crew_id IS NOT NULL,hours::bigint,output::bigint
 FROM trade_work_shares WHERE document_id=$1`, order)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tasks := make(map[execution.Assignment]*Task)
	for rows.Next() {
		k := execution.Assignment{Order: order}
		t := new(Task)
		if err := rows.Scan(&k.Code, &k.Performer, &k.Crew, &t.Hours, &t.Output); err != nil {
			return nil, err
		}
		tasks[k] = t
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	events, err := q.Query(ctx, `SELECT work_code,performer_id,crew,actor,recorded_at,action,reason,target,effective_at,basis,percent_bp,target_minutes,amount
 FROM sys_work_execution WHERE document_id=$1 ORDER BY revision`, order)
	if err != nil {
		return nil, err
	}
	defer events.Close()
	for events.Next() {
		k := execution.Assignment{Order: order}
		var e Entry
		if err := events.Scan(&k.Code, &k.Performer, &k.Crew, &e.Actor, &e.Recorded, &e.Action, &e.Reason, &e.Target, &e.At, &e.Terms.Basis, &e.Terms.PercentBP, &e.Terms.TargetMinutes, &e.Amount); err != nil {
			return nil, err
		}
		if t := tasks[k]; t != nil {
			e.Recorded, e.At = e.Recorded.UTC(), e.At.UTC()
			t.History = append(t.History, e)
			t.Clock.Replay(e.Change, e.Terms)
		}
	}
	return tasks, events.Err()
}

// One performer lock across all orders. Closed sessions keep their half-open
// ranges. A restart leaves the gap between sessions available for other jobs.
func Append(ctx context.Context, k execution.Assignment, c execution.Clock, e Entry) error {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	if _, err := q.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('work_execution:'||$1::text,0))`, k.Performer.String()); err != nil {
		return err
	}
	spans := make([]string, 0, len(c.Marks))
	var start string
	for _, m := range c.Marks {
		if start == "" {
			start = m.At.UTC().Format(time.RFC3339Nano)
		}
		if m.State == execution.Finished {
			spans = append(spans, "["+start+","+m.At.UTC().Format(time.RFC3339Nano)+")")
			start = ""
		}
	}
	if start != "" {
		spans = append(spans, "["+start+",)")
	}
	totals := c.Totals(e.Recorded)
	tag, err := q.Exec(ctx, `WITH periods AS (SELECT coalesce(range_agg(r::tstzrange),'{}'::tstzmultirange) AS span FROM unnest($1::text[]) r)
 INSERT INTO sys_work_execution(document_id,work_code,performer_id,crew,revision,actor,recorded_at,action,reason,target,effective_at,state,occupied,work_ms,idle_ms,pause_ms,basis,percent_bp,target_minutes,amount)
 SELECT $2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,span,$14,$15,$16,$17,$18,$19,$20 FROM periods
 WHERE NOT EXISTS(SELECT 1 FROM trade_execution_current x WHERE x.performer_id=$4 AND x.crew=$5
 AND (x.document_id,x.work_code)<>($2,$3) AND x.occupied && periods.span)`,
		spans, k.Order, k.Code, k.Performer, k.Crew, c.Revision, e.Actor, e.Recorded, e.Action, e.Reason, e.Target, e.At, c.State(), totals.WorkMS, totals.IdleMS, totals.PauseMS, c.Terms.Basis, c.Terms.PercentBP, c.Terms.TargetMinutes, c.Terms.Earned(totals.WorkMS))
	if err != nil {
		return fmt.Errorf("append execution revision: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return apperror.NewValidation("Исполнитель уже занят в этот интервал")
	}
	return nil
}

func CanDisable(ctx context.Context) error                { return checkStopped(ctx, nil) }
func CheckStopped(ctx context.Context, order id.ID) error { return checkStopped(ctx, &order) }
func checkStopped(ctx context.Context, order *id.ID) error {
	var active bool
	err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx, `SELECT EXISTS(SELECT FROM trade_execution_current
 WHERE ($1::uuid IS NULL OR document_id=$1) AND state NOT IN ('ready','finished'))`, order).Scan(&active)
	if err != nil {
		return err
	}
	if active {
		return apperror.NewBusinessRule("TRADE_ACTIVE_EXECUTION", "Сначала завершите задания или отмените ошибочные отметки времени")
	}
	return nil
}

func Bookings(ctx context.Context, order id.ID) ([]id.ID, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `SELECT id FROM doc_resource_bookings
 WHERE work_order_id=$1 AND posted AND NOT deletion_mark AND status IN ('confirmed','in_progress','completed') ORDER BY starts_at,id`, order)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[id.ID])
}
