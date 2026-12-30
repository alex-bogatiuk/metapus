package service_analytics_repo

import (
	"context"
	"time"

	"github.com/Masterminds/squirrel"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readpolicy"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/reports/compiler"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/reports/schema"
)

// Conversion implements DatasetExecutor + DrillDownExecutor for
// automotive-service-conversion (Обращение -> Заявка -> Запись -> Визит -> Завершённый ремонт),
// keeping independent interactions separate, isolating direct walk-ins, and
// showing explicit denominators with NULL percentages on zero denominator.
type Conversion struct {
	OptionGuard
}

func (r Conversion) chainsCTE(ctx context.Context, params map[string]any, access readpolicy.ReadConstraints) (withSQL string, args []any, err error) {
	loc := tenantLocOrUTC(ctx)
	from, to, err := compiler.Period(params, loc)
	if err != nil {
		return "", nil, err
	}
	woQ, err := access.Source("work_order")
	if err != nil {
		return "", nil, err
	}
	rrQ, err := access.Source("repair_request")
	if err != nil {
		return "", nil, err
	}
	woAuth := woQ.Columns(
		"wo.id", "wo.number", "wo.date", "wo.organization_id", "wo.customer_id", "wo.status", "wo.posted",
		"woa.vehicle_id", "woa.advisor_id", "woa.repair_request_id",
	).Join("doc_work_orders__automotive woa ON woa.id = wo.id").Where("NOT wo.deletion_mark")

	rrAuth := rrQ.Columns(
		"rr.id", "rr.number", "rr.date", "rr.organization_id", "rr.vehicle_id", "rr.advisor_id",
		"rr.posted", "rr.basis_type", "rr.basis_id",
	).Where("NOT rr.deletion_mark")

	var rbAuth squirrel.SelectBuilder
	if rbQ, rbErr := access.Source("resource_booking"); rbErr == nil {
		rbAuth = rbQ.Columns(
			"rb.id", "rb.number", "rb.date", "rb.starts_at", "rb.organization_id",
			"rb.customer_id", "rb.work_order_id", "rb.status", "rb.posted",
			"rba.vehicle_id", "rba.advisor_id", "rba.repair_request_id",
		).Join("doc_resource_bookings__automotive rba ON rba.id = rb.id").
			Where("rb.posted AND NOT rb.deletion_mark")
	} else {
		rbAuth = squirrel.Select(
			"NULL::uuid AS id", "''::text AS number", "NULL::timestamptz AS date", "NULL::timestamptz AS starts_at",
			"NULL::uuid AS organization_id", "NULL::uuid AS customer_id", "NULL::uuid AS work_order_id",
			"''::text AS status", "FALSE AS posted", "NULL::uuid AS vehicle_id",
			"NULL::uuid AS advisor_id", "NULL::uuid AS repair_request_id",
		).Where("FALSE")
	}

	evAuth, hasEv := authorizedEventsSelect(ctx)
	if !hasEv {
		evAuth = squirrel.Select(
			"NULL::uuid AS id", "NULL::uuid AS organization_id", "NULL::timestamptz AS created_at",
			"''::text AS channel", "NULL::uuid AS customer_id", "NULL::uuid AS employee_id",
			"''::text AS state", "''::text AS refusal",
		).Where("FALSE")
	}

	// Period predicate helper for chain anchor timestamp.
	var fromVal, toVal any
	if !from.IsZero() {
		fromVal = from
	}
	if !to.IsZero() {
		toVal = to
	}
	channelFilter := stringFilter(params, "channel")
	entryFilter := stringFilter(params, "entry_type")

	withSQL = `WITH
	wo_auth AS (?),
	rr_auth AS (?),
	rb_auth AS (?),
	ev_auth AS (?),
	ev_chains AS (
		SELECT
			ev.id AS chain_id,
			ev.created_at AS chain_at,
			ev.organization_id,
			'from_interaction'::text AS entry_type,
			ev.channel,
			ev.id AS event_id,
			rr.id AS repair_request_id,
			rb.id AS resource_booking_id,
			wo.id AS work_order_id,
			COALESCE(wo.customer_id, rb.customer_id, ev.customer_id) AS customer_id,
			COALESCE(wo.vehicle_id, rb.vehicle_id, rr.vehicle_id) AS vehicle_id,
			COALESCE(wo.advisor_id, rb.advisor_id, rr.advisor_id, ev.employee_id) AS advisor_id,
			(rr.id IS NOT NULL) AS has_request,
			(rb.id IS NOT NULL) AS has_appointment,
			(
				(wo.id IS NOT NULL AND wo.posted AND wo.status IN ('in_progress', 'completed', 'closed'))
				OR (rb.id IS NOT NULL AND rb.status IN ('in_progress', 'completed'))
			) AS has_visit,
			(wo.id IS NOT NULL AND wo.posted AND wo.status = 'closed') AS has_completed,
			(ev.state = 'refused') AS is_refused,
			(ev.state = 'cancelled' OR (rb.id IS NOT NULL AND rb.status = 'cancelled' AND wo.id IS NULL)) AS is_cancelled,
			(rb.id IS NOT NULL AND rb.status = 'no_show' AND wo.id IS NULL) AS is_no_show
		FROM ev_auth ev
		LEFT JOIN LATERAL (
			SELECT r.* FROM automotive_event_requests er
			JOIN rr_auth r ON r.id = er.repair_request_id
			WHERE er.event_id = ev.id
			ORDER BY er.created_at ASC, r.id ASC LIMIT 1
		) rr ON TRUE
		LEFT JOIN LATERAL (
			SELECT w.* FROM wo_auth w
			WHERE rr.id IS NOT NULL AND (
				w.repair_request_id = rr.id
				OR EXISTS (SELECT 1 FROM automotive_receptions rec WHERE rec.request_id = rr.id AND rec.work_order_id = w.id)
			)
			ORDER BY w.date ASC, w.id ASC LIMIT 1
		) wo_rr ON TRUE
		LEFT JOIN LATERAL (
			SELECT b.* FROM rb_auth b
			WHERE (rr.id IS NOT NULL AND b.repair_request_id = rr.id)
			   OR (wo_rr.id IS NOT NULL AND b.work_order_id = wo_rr.id)
			ORDER BY b.date DESC, b.id DESC LIMIT 1
		) rb ON TRUE
		LEFT JOIN LATERAL (
			SELECT w.* FROM wo_auth w
			WHERE w.id = COALESCE(wo_rr.id, rb.work_order_id)
			LIMIT 1
		) wo ON TRUE
	),
	direct_rr_chains AS (
		SELECT
			rr.id AS chain_id,
			rr.date AS chain_at,
			rr.organization_id,
			'direct_request'::text AS entry_type,
			''::text AS channel,
			NULL::uuid AS event_id,
			rr.id AS repair_request_id,
			rb.id AS resource_booking_id,
			wo.id AS work_order_id,
			COALESCE(wo.customer_id, rb.customer_id) AS customer_id,
			COALESCE(wo.vehicle_id, rb.vehicle_id, rr.vehicle_id) AS vehicle_id,
			COALESCE(wo.advisor_id, rb.advisor_id, rr.advisor_id) AS advisor_id,
			TRUE AS has_request,
			(rb.id IS NOT NULL) AS has_appointment,
			(
				(wo.id IS NOT NULL AND wo.posted AND wo.status IN ('in_progress', 'completed', 'closed'))
				OR (rb.id IS NOT NULL AND rb.status IN ('in_progress', 'completed'))
			) AS has_visit,
			(wo.id IS NOT NULL AND wo.posted AND wo.status = 'closed') AS has_completed,
			FALSE AS is_refused,
			(rb.id IS NOT NULL AND rb.status = 'cancelled' AND wo.id IS NULL) AS is_cancelled,
			(rb.id IS NOT NULL AND rb.status = 'no_show' AND wo.id IS NULL) AS is_no_show
		FROM rr_auth rr
		LEFT JOIN LATERAL (
			SELECT w.* FROM wo_auth w
			WHERE w.repair_request_id = rr.id
			   OR EXISTS (SELECT 1 FROM automotive_receptions rec WHERE rec.request_id = rr.id AND rec.work_order_id = w.id)
			ORDER BY w.date ASC, w.id ASC LIMIT 1
		) wo_rr ON TRUE
		LEFT JOIN LATERAL (
			SELECT b.* FROM rb_auth b
			WHERE b.repair_request_id = rr.id OR (wo_rr.id IS NOT NULL AND b.work_order_id = wo_rr.id)
			ORDER BY b.date DESC, b.id DESC LIMIT 1
		) rb ON TRUE
		LEFT JOIN LATERAL (
			SELECT w.* FROM wo_auth w WHERE w.id = COALESCE(wo_rr.id, rb.work_order_id) LIMIT 1
		) wo ON TRUE
		WHERE NOT EXISTS (SELECT 1 FROM automotive_event_requests er WHERE er.repair_request_id = rr.id)
	),
	direct_rb_chains AS (
		SELECT
			rb.id AS chain_id,
			rb.date AS chain_at,
			rb.organization_id,
			'direct_appointment'::text AS entry_type,
			''::text AS channel,
			NULL::uuid AS event_id,
			NULL::uuid AS repair_request_id,
			rb.id AS resource_booking_id,
			wo.id AS work_order_id,
			COALESCE(wo.customer_id, rb.customer_id) AS customer_id,
			COALESCE(wo.vehicle_id, rb.vehicle_id) AS vehicle_id,
			COALESCE(wo.advisor_id, rb.advisor_id) AS advisor_id,
			FALSE AS has_request,
			TRUE AS has_appointment,
			(
				(wo.id IS NOT NULL AND wo.posted AND wo.status IN ('in_progress', 'completed', 'closed'))
				OR rb.status IN ('in_progress', 'completed')
			) AS has_visit,
			(wo.id IS NOT NULL AND wo.posted AND wo.status = 'closed') AS has_completed,
			FALSE AS is_refused,
			(rb.status = 'cancelled' AND wo.id IS NULL) AS is_cancelled,
			(rb.status = 'no_show' AND wo.id IS NULL) AS is_no_show
		FROM rb_auth rb
		LEFT JOIN wo_auth wo ON wo.id = rb.work_order_id
		WHERE rb.repair_request_id IS NULL
		  AND (wo.id IS NULL OR (wo.repair_request_id IS NULL AND NOT EXISTS (SELECT 1 FROM automotive_receptions rec WHERE rec.work_order_id = wo.id)))
	),
	direct_wo_chains AS (
		SELECT
			wo.id AS chain_id,
			wo.date AS chain_at,
			wo.organization_id,
			'direct_walk_in'::text AS entry_type,
			''::text AS channel,
			NULL::uuid AS event_id,
			NULL::uuid AS repair_request_id,
			NULL::uuid AS resource_booking_id,
			wo.id AS work_order_id,
			wo.customer_id,
			wo.vehicle_id,
			wo.advisor_id,
			FALSE AS has_request,
			FALSE AS has_appointment,
			(wo.posted AND wo.status IN ('in_progress', 'completed', 'closed')) AS has_visit,
			(wo.posted AND wo.status = 'closed') AS has_completed,
			FALSE AS is_refused,
			(wo.status = 'cancelled') AS is_cancelled,
			FALSE AS is_no_show
		FROM wo_auth wo
		WHERE wo.repair_request_id IS NULL
		  AND NOT EXISTS (SELECT 1 FROM automotive_receptions rec WHERE rec.work_order_id = wo.id)
		  AND NOT EXISTS (SELECT 1 FROM rb_auth rb WHERE rb.work_order_id = wo.id)
	),
	all_chains AS (
		SELECT * FROM ev_chains
		UNION ALL SELECT * FROM direct_rr_chains
		UNION ALL SELECT * FROM direct_rb_chains
		UNION ALL SELECT * FROM direct_wo_chains
	),
	filtered_chains AS (
		SELECT *
		FROM all_chains c
		WHERE (?::timestamptz IS NULL OR c.chain_at >= ?::timestamptz)
		  AND (?::timestamptz IS NULL OR c.chain_at < ?::timestamptz)
		  AND (?::text = '' OR c.channel = ?::text)
		  AND (?::text = '' OR c.entry_type = ?::text)
	)`
	args = []any{
		woAuth, rrAuth, rbAuth, evAuth,
		fromVal, fromVal, toVal, toVal,
		channelFilter, channelFilter,
		entryFilter, entryFilter,
	}
	return withSQL, args, nil
}

// BuildQuery implements readpolicy.DatasetExecutor.
func (r Conversion) BuildQuery(ctx context.Context, params map[string]any, access readpolicy.ReadConstraints) (squirrel.SelectBuilder, error) {
	if err := r.requireEnabled(ctx); err != nil {
		return squirrel.SelectBuilder{}, err
	}
	withSQL, args, err := r.chainsCTE(ctx, params, access)
	if err != nil {
		return squirrel.SelectBuilder{}, err
	}
	pctExpr := func(col string) string {
		return "CASE WHEN COUNT(*) = 0 THEN NULL ELSE (ROUND((COUNT(*) FILTER (WHERE " + col + ")::numeric * 100.0) / COUNT(*)::numeric, 1) * 10000)::bigint END"
	}
	q := squirrel.Select(
		"c.organization_id",
		"c.entry_type",
		"COUNT(*)::bigint AS denominator",
		"COUNT(*) FILTER (WHERE c.has_request)::bigint AS requests_count",
		pctExpr("c.has_request")+" AS requests_pct",
		"COUNT(*) FILTER (WHERE c.has_appointment)::bigint AS appointments_count",
		pctExpr("c.has_appointment")+" AS appointments_pct",
		"COUNT(*) FILTER (WHERE c.has_visit)::bigint AS visits_count",
		pctExpr("c.has_visit")+" AS visits_pct",
		"COUNT(*) FILTER (WHERE c.has_completed)::bigint AS completed_count",
		pctExpr("c.has_completed")+" AS completed_pct",
		"COUNT(*) FILTER (WHERE c.is_refused)::bigint AS refused_count",
		"COUNT(*) FILTER (WHERE c.is_cancelled)::bigint AS cancelled_count",
		"COUNT(*) FILTER (WHERE c.is_no_show)::bigint AS no_show_count",
	).From("filtered_chains c").
		GroupBy("c.organization_id", "c.entry_type").
		PrefixExpr(squirrel.Expr(withSQL, args...))
	return squirrel.Select().FromSelect(q, "base"), nil
}

// DrillDownSpec implements compiler.DrillDownExecutor.
func (r Conversion) DrillDownSpec() compiler.DrillDownSpec {
	woAcc := []schema.FieldAccess{{Entity: "work_order", Fields: []string{"id", "organization_id", "date", "status"}}}
	rrAcc := []schema.FieldAccess{{Entity: "repair_request", Fields: []string{"id", "number"}}}
	rbAcc := []schema.FieldAccess{{Entity: "resource_booking", Fields: []string{"id", "number"}}}
	return compiler.DrillDownSpec{
		Columns:    []string{"denominator", "requests_count", "appointments_count", "visits_count", "completed_count", "refused_count", "cancelled_count", "no_show_count"},
		Dimensions: []string{"organization_id", "entry_type"},
		Movements: &schema.Dataset{
			Key: "automotive-service-conversion-chains",
			Fields: []schema.Field{
				{Name: schema.ColumnPeriod, Label: "Дата события", Kind: schema.FieldDimension, Type: schema.TypeDatetime, Access: woAcc},
				{Name: "organization_id", Label: "Организация", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "organization", Access: woAcc},
				{Name: "entry_type", Label: "Вход в сервис", Kind: schema.FieldDimension, Type: schema.TypeEnum, Access: woAcc, EnumValues: ConversionEntryTypes},
				{Name: "channel", Label: "Канал обращения", Kind: schema.FieldDimension, Type: schema.TypeString, Access: woAcc},
				{Name: "customer_id", Label: "Клиент", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "counterparty", Access: woAcc},
				{Name: "vehicle_id", Label: "Автомобиль", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "vehicle", Access: woAcc},
				{Name: "advisor_id", Label: "Ответственный", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "employee", Access: woAcc},
				{Name: "repair_request_id", Label: "Заявка на ремонт", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "repair_request", Access: rrAcc},
				{Name: "resource_booking_id", Label: "Запись на визит", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "resource_booking", Access: rbAcc},
				{Name: "work_order_id", Label: "Заказ-наряд", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "work_order", Access: woAcc},
				{Name: "stage_count", Label: "Цепочек", Kind: schema.FieldMeasure, Type: schema.TypeInteger, Access: woAcc},
			},
		},
	}
}

// BuildDrillDownQuery implements compiler.DrillDownExecutor.
func (r Conversion) BuildDrillDownQuery(ctx context.Context, req compiler.DrillDownQuery, access readpolicy.ReadConstraints) (compiler.DrillDownPlan, error) {
	if err := r.requireEnabled(ctx); err != nil {
		return compiler.DrillDownPlan{}, err
	}
	withSQL, args, err := r.chainsCTE(ctx, req.Filters, access)
	if err != nil {
		return compiler.DrillDownPlan{}, err
	}
	cond := "TRUE"
	switch req.Column {
	case "denominator":
	case "requests_count":
		cond = "c.has_request"
	case "appointments_count":
		cond = "c.has_appointment"
	case "visits_count":
		cond = "c.has_visit"
	case "completed_count":
		cond = "c.has_completed"
	case "refused_count":
		cond = "c.is_refused"
	case "cancelled_count":
		cond = "c.is_cancelled"
	case "no_show_count":
		cond = "c.is_no_show"
	default:
		return compiler.DrillDownPlan{}, apperror.NewValidation("Неизвестный показатель конверсии").WithDetail("field", req.Column)
	}
	q := squirrel.Select(
		"c.chain_id AS line_id",
		"c.chain_at AS period",
		"c.organization_id",
		"c.entry_type",
		"c.channel",
		"c.customer_id",
		"c.vehicle_id",
		"c.advisor_id",
		"c.repair_request_id",
		"c.resource_booking_id",
		"c.work_order_id",
		"1::bigint AS stage_count",
	).From("filtered_chains c").Where(cond).PrefixExpr(squirrel.Expr(withSQL, args...))

	sel := []string{schema.ColumnPeriod, "entry_type", "channel", "customer_id", "vehicle_id", "repair_request_id", "work_order_id", "stage_count"}
	if _, err := access.Source("resource_booking"); err == nil {
		sel = []string{schema.ColumnPeriod, "entry_type", "channel", "customer_id", "vehicle_id", "repair_request_id", "resource_booking_id", "work_order_id", "stage_count"}
	}
	return compiler.DrillDownPlan{
		Base:           squirrel.Select().FromSelect(q, "base"),
		Select:         sel,
		TotalExpr:      "SUM(m.stage_count)",
		TotalIsInteger: true,
	}, nil
}

var ConversionEntryTypes = []schema.EnumValue{
	{Value: "from_interaction", Label: "Из обращения (когорта)"},
	{Value: "direct_request", Label: "Прямая заявка без обращения"},
	{Value: "direct_appointment", Label: "Прямая запись без заявки"},
	{Value: "direct_walk_in", Label: "Прямой заезд (экспресс / наряд)"},
}

// Keep unused time import guarded if refactored.
var _ time.Time

var (
	_ readpolicy.DatasetExecutor = Conversion{}
	_ compiler.DrillDownExecutor = Conversion{}
)
