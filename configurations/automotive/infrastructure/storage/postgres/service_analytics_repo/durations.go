package service_analytics_repo

import (
	"context"
	"time"

	"github.com/Masterminds/squirrel"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readpolicy"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/reports/compiler"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/reports/schema"
)

// StateEntityKinds enumerates entities covered by automotive-time-in-states.
var StateEntityKinds = []schema.EnumValue{
	{Value: "work_order", Label: "Заказ-наряд"},
	{Value: "resource_booking", Label: "Запись на визит"},
	{Value: "repair_request", Label: "Заявка на ремонт"},
	{Value: "customer_event", Label: "Обращение клиента"},
}

// TimeInStates implements DatasetExecutor + DrillDownExecutor for
// automotive-time-in-states:
//   - Factual transitions across work_order (reg_work_order_history + current
//     renamed cat_work_order_states.name), resource_booking (sys_document_status_history),
//     repair_request (automotive_repair_request_state_history), and authorized
//     customer_event (sys_customer_event_state_history).
//   - Exact re-entry summation (A -> B -> A -> Closed => 90m A, 90m B).
//   - Exact period clipping ([10:30, 12:00) => 30m A, 60m B).
//   - Open final non-closed intervals count until cut-off (periodTo or now).
//   - Closed final states stop the clock.
//   - Missing/unavailable history is NEVER equated to 0 (duration is NULL).
type TimeInStates struct {
	OptionGuard
	Now func() time.Time
}

func (r TimeInStates) intervalsCTE(ctx context.Context, params map[string]any, access readpolicy.ReadConstraints) (string, []any, error) {
	loc := tenantLocOrUTC(ctx)
	from, to, err := compiler.Period(params, loc)
	if err != nil {
		return "", nil, err
	}
	now := time.Now().UTC()
	if r.Now != nil {
		now = r.Now().UTC()
	}
	cutOff := now
	if !to.IsZero() {
		cutOff = to
	}
	var fromVal, toVal any
	if !from.IsZero() {
		fromVal = from
	}
	if !to.IsZero() {
		toVal = to
	}

	woQ, err := access.Source("work_order")
	if err != nil {
		return "", nil, err
	}
	woAuth := woQ.Columns(
		"wo.id", "wo.number", "wo.organization_id", "wo.customer_id",
		"woa.vehicle_id", "woa.advisor_id",
	).Join("doc_work_orders__automotive woa ON woa.id = wo.id").Where("NOT wo.deletion_mark")

	rrQ, err := access.Source("repair_request")
	if err != nil {
		return "", nil, err
	}
	rrAuth := rrQ.Columns(
		"rr.id", "rr.number", "rr.organization_id", "rr.vehicle_id", "rr.advisor_id",
	).Where("NOT rr.deletion_mark")

	var rbAuth squirrel.SelectBuilder
	if rbQ, rbErr := access.Source("resource_booking"); rbErr == nil {
		rbAuth = rbQ.Columns(
			"rb.id", "rb.number", "rb.organization_id", "rb.customer_id",
			"rba.vehicle_id", "rba.advisor_id",
		).Join("doc_resource_bookings__automotive rba ON rba.id = rb.id").Where("NOT rb.deletion_mark")
	} else {
		rbAuth = squirrel.Select(
			"NULL::uuid AS id", "''::text AS number", "NULL::uuid AS organization_id",
			"NULL::uuid AS customer_id", "NULL::uuid AS vehicle_id", "NULL::uuid AS advisor_id",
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

	rbHist := postgres.DocumentStatusHistorySelect("resource_booking")
	entityFilter := stringFilter(params, "entity_kind")
	stateFilter := stringFilter(params, "state_key")
	includeMissing := boolFilter(params, "include_missing_history")

	withSQL := `WITH
	wo_auth AS (?),
	rr_auth AS (?),
	rb_auth AS (?),
	ev_auth AS (?),
	rb_hist AS (?),
	raw_transitions AS (
		-- 1. WorkOrder custom workflow states from reg_work_order_history (keeps stable state_id on rename!)
		SELECT
			'work_order'::text AS entity_kind,
			w.id AS doc_id,
			w.organization_id,
			w.customer_id,
			w.vehicle_id,
			w.advisor_id,
			w.id AS work_order_id,
			NULL::uuid AS repair_request_id,
			NULL::uuid AS resource_booking_id,
			COALESCE(h.state_id::text, 'wo:' || h.status) AS state_key,
			COALESCE(st.name,
				CASE h.status
					WHEN 'draft' THEN 'Заявка'
					WHEN 'in_progress' THEN 'В работе'
					WHEN 'completed' THEN 'Выполнен'
					WHEN 'closed' THEN 'Закрыт'
					WHEN 'cancelled' THEN 'Отменён'
					ELSE h.status
				END
			) AS state_label,
			h.status AS stage_code,
			(h.status IN ('closed', 'cancelled')) AS is_closed,
			h.period AS changed_at,
			h.period::text || ':' || COALESCE(h.state_id::text, h.status) AS seq_tie,
			('ЗН № ' || w.number)::text AS doc_label
		FROM wo_auth w
		JOIN reg_work_order_history h ON h.work_order_id = w.id
		LEFT JOIN cat_work_order_states st ON st.id = h.state_id

		UNION ALL

		-- 2. ResourceBooking status transitions from platform sys_document_status_history
		SELECT
			'resource_booking'::text AS entity_kind,
			b.id AS doc_id,
			b.organization_id,
			b.customer_id,
			b.vehicle_id,
			b.advisor_id,
			NULL::uuid AS work_order_id,
			NULL::uuid AS repair_request_id,
			b.id AS resource_booking_id,
			('rb:' || h.status) AS state_key,
			CASE h.status
				WHEN 'draft' THEN 'Черновик записи'
				WHEN 'confirmed' THEN 'Подтверждена'
				WHEN 'in_progress' THEN 'В работе'
				WHEN 'completed' THEN 'Завершена'
				WHEN 'cancelled' THEN 'Отменена'
				WHEN 'no_show' THEN 'Неявка'
				ELSE h.status
			END AS state_label,
			h.status AS stage_code,
			(h.status IN ('completed', 'cancelled', 'no_show')) AS is_closed,
			h.changed_at,
			h.id::text AS seq_tie,
			('Запись № ' || b.number)::text AS doc_label
		FROM rb_auth b
		JOIN rb_hist h ON h.document_id = b.id

		UNION ALL

		-- 3. RepairRequest stage transitions from automotive_repair_request_state_history
		SELECT
			'repair_request'::text AS entity_kind,
			rr.id AS doc_id,
			rr.organization_id,
			v.proprietor_id AS customer_id,
			rr.vehicle_id,
			rr.advisor_id,
			NULL::uuid AS work_order_id,
			rr.id AS repair_request_id,
			NULL::uuid AS resource_booking_id,
			('rr:' || h.stage) AS state_key,
			CASE h.stage
				WHEN 'draft' THEN 'Черновик заявки'
				WHEN 'estimated' THEN 'Смета на согласовании'
				WHEN 'agreed' THEN 'Согласовано'
				WHEN 'deferred' THEN 'Отложено'
				WHEN 'declined' THEN 'Отказ по смете'
				WHEN 'received' THEN 'Принято в ремонт'
				ELSE h.stage
			END AS state_label,
			h.stage AS stage_code,
			(h.stage IN ('received', 'declined')) AS is_closed,
			h.changed_at,
			h.id::text AS seq_tie,
			('Заявка № ' || rr.number)::text AS doc_label
		FROM rr_auth rr
		JOIN automotive_repair_request_state_history h ON h.request_id = rr.id
		LEFT JOIN cat_vehicles v ON v.id = rr.vehicle_id

		UNION ALL

		-- 4. Customer interaction state transitions from sys_customer_event_state_history
		SELECT
			'customer_event'::text AS entity_kind,
			ev.id AS doc_id,
			ev.organization_id,
			ev.customer_id,
			NULL::uuid AS vehicle_id,
			ev.employee_id AS advisor_id,
			NULL::uuid AS work_order_id,
			NULL::uuid AS repair_request_id,
			NULL::uuid AS resource_booking_id,
			('ev:' || h.state) AS state_key,
			CASE h.state
				WHEN 'open' THEN 'Обращение открыто'
				WHEN 'done' THEN 'Обращение завершено'
				WHEN 'refused' THEN 'Отказ от обращения'
				WHEN 'cancelled' THEN 'Обращение отменено'
				ELSE h.state
			END AS state_label,
			h.state AS stage_code,
			(h.state IN ('done', 'refused', 'cancelled')) AS is_closed,
			h.changed_at,
			h.id::text AS seq_tie,
			('Обращение от ' || to_char(ev.created_at, 'DD.MM.YYYY'))::text AS doc_label
		FROM ev_auth ev
		JOIN sys_customer_event_state_history h ON h.event_id = ev.id
	),
	sequenced AS (
		SELECT
			t.*,
			LEAD(t.changed_at) OVER (PARTITION BY t.entity_kind, t.doc_id ORDER BY t.changed_at ASC, t.seq_tie ASC) AS next_at
		FROM raw_transitions t
		WHERE (?::text = '' OR t.entity_kind = ?::text)
	),
	clipped_intervals AS (
		SELECT
			md5(s.entity_kind || ':' || s.doc_id::text || ':' || s.changed_at::text || ':' || s.seq_tie)::uuid AS line_id,
			s.entity_kind,
			s.doc_id,
			s.organization_id,
			s.customer_id,
			s.vehicle_id,
			s.advisor_id,
			s.work_order_id,
			s.repair_request_id,
			s.resource_booking_id,
			s.state_key,
			s.state_label,
			s.stage_code,
			s.doc_label,
			GREATEST(s.changed_at, COALESCE(?::timestamptz, s.changed_at)) AS entered_at,
			LEAST(
				COALESCE(s.next_at, ?::timestamptz),
				COALESCE(?::timestamptz, COALESCE(s.next_at, ?::timestamptz))
			) AS left_at,
			(s.next_at IS NULL AND NOT s.is_closed) AS ongoing,
			TRUE AS history_available
		FROM sequenced s
		WHERE NOT (s.next_at IS NULL AND s.is_closed)
		  AND COALESCE(s.next_at, ?::timestamptz) > s.changed_at
		  AND (?::text = '' OR s.state_key = ?::text OR s.stage_code = ?::text)
	),
	valid_intervals AS (
		SELECT
			ci.*,
			GREATEST(0, EXTRACT(EPOCH FROM (ci.left_at - ci.entered_at))::bigint) AS duration_seconds,
			ROUND(GREATEST(0, EXTRACT(EPOCH FROM (ci.left_at - ci.entered_at))) / 60.0)::bigint AS duration_minutes
		FROM clipped_intervals ci
		WHERE ci.left_at > ci.entered_at
	),
	missing_docs AS (
		SELECT
			w.id AS line_id,
			'work_order'::text AS entity_kind,
			w.id AS doc_id,
			w.organization_id,
			w.customer_id,
			w.vehicle_id,
			w.advisor_id,
			w.id AS work_order_id,
			NULL::uuid AS repair_request_id,
			NULL::uuid AS resource_booking_id,
			'missing_history'::text AS state_key,
			'История недоступна'::text AS state_label,
			'missing'::text AS stage_code,
			('ЗН № ' || w.number)::text AS doc_label,
			NULL::timestamptz AS entered_at,
			NULL::timestamptz AS left_at,
			FALSE AS ongoing,
			FALSE AS history_available,
			NULL::bigint AS duration_seconds,
			NULL::bigint AS duration_minutes
		FROM wo_auth w
		WHERE ?::bool = TRUE
		  AND (?::text = '' OR ?::text = 'work_order')
		  AND NOT EXISTS (SELECT 1 FROM reg_work_order_history h WHERE h.work_order_id = w.id)
	),
	all_intervals AS (
		SELECT * FROM valid_intervals
		UNION ALL
		SELECT * FROM missing_docs
	)`

	args := []any{
		woAuth, rrAuth, rbAuth, evAuth, rbHist,
		entityFilter, entityFilter,
		fromVal,
		cutOff, toVal, cutOff,
		cutOff,
		stateFilter, stateFilter, stateFilter,
		includeMissing, entityFilter, entityFilter,
	}
	return withSQL, args, nil
}

// BuildQuery implements readpolicy.DatasetExecutor.
func (r TimeInStates) BuildQuery(ctx context.Context, params map[string]any, access readpolicy.ReadConstraints) (squirrel.SelectBuilder, error) {
	if err := r.requireEnabled(ctx); err != nil {
		return squirrel.SelectBuilder{}, err
	}
	withSQL, args, err := r.intervalsCTE(ctx, params, access)
	if err != nil {
		return squirrel.SelectBuilder{}, err
	}
	q := squirrel.Select(
		"i.organization_id",
		"i.entity_kind",
		"i.state_key",
		"i.state_label",
		"i.stage_code",
		"i.history_available",
		"COUNT(*)::bigint AS entries_count",
		"COUNT(DISTINCT i.doc_id)::bigint AS documents_count",
		"SUM(i.duration_minutes)::bigint AS duration_minutes",
		"SUM(i.duration_seconds)::bigint AS duration_seconds",
		"CASE WHEN COUNT(*) FILTER (WHERE i.history_available) = 0 THEN NULL ELSE ROUND(AVG(i.duration_minutes) FILTER (WHERE i.history_available))::bigint END AS avg_minutes",
		"BOOL_OR(i.ongoing) AS has_ongoing",
	).From("all_intervals i").
		GroupBy("i.organization_id", "i.entity_kind", "i.state_key", "i.state_label", "i.stage_code", "i.history_available").
		PrefixExpr(squirrel.Expr(withSQL, args...))
	return squirrel.Select().FromSelect(q, "base"), nil
}

// DrillDownSpec implements compiler.DrillDownExecutor.
func (r TimeInStates) DrillDownSpec() compiler.DrillDownSpec {
	woAcc := []schema.FieldAccess{{Entity: "work_order", Fields: []string{"id", "number", "organization_id", "status", "state_id"}}}
	rrAcc := []schema.FieldAccess{{Entity: "repair_request", Fields: []string{"id", "number"}}}
	return compiler.DrillDownSpec{
		Columns:    []string{"duration_minutes", "duration_seconds", "entries_count"},
		Dimensions: []string{"organization_id", "entity_kind", "state_label"},
		Movements: &schema.Dataset{
			Key: "automotive-time-in-states-intervals",
			Fields: []schema.Field{
				{Name: schema.ColumnPeriod, Label: "Вход в состояние", Kind: schema.FieldDimension, Type: schema.TypeDatetime, Access: woAcc},
				{Name: "left_at", Label: "Выход / срез", Kind: schema.FieldDimension, Type: schema.TypeDatetime, Access: woAcc},
				{Name: "organization_id", Label: "Организация", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "organization", Access: woAcc},
				{Name: "entity_kind", Label: "Объект", Kind: schema.FieldDimension, Type: schema.TypeEnum, Access: woAcc, EnumValues: StateEntityKinds},
				{Name: "state_key", Label: "Код состояния", Kind: schema.FieldDimension, Type: schema.TypeString, Hidden: true, Access: woAcc},
				{Name: "state_label", Label: "Состояние", Kind: schema.FieldDimension, Type: schema.TypeString, Access: woAcc},
				{Name: "doc_label", Label: "Документ", Kind: schema.FieldAttribute, Type: schema.TypeString, Access: woAcc},
				{Name: "work_order_id", Label: "Заказ-наряд", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "work_order", Access: woAcc},
				{Name: "repair_request_id", Label: "Заявка на ремонт", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "repair_request", Access: rrAcc},
				{Name: "customer_id", Label: "Клиент", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "counterparty", Access: woAcc},
				{Name: "vehicle_id", Label: "Автомобиль", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "vehicle", Access: woAcc},
				{Name: "ongoing", Label: "Открыт", Kind: schema.FieldAttribute, Type: schema.TypeBoolean, Access: woAcc},
				{Name: "duration_minutes", Label: "Минут", Kind: schema.FieldMeasure, Type: schema.TypeInteger, Access: woAcc},
				{Name: "duration_seconds", Label: "Секунд", Kind: schema.FieldMeasure, Type: schema.TypeInteger, Access: woAcc},
				{Name: "entries_count", Label: "Входов", Kind: schema.FieldMeasure, Type: schema.TypeInteger, Access: woAcc},
			},
		},
	}
}

// BuildDrillDownQuery implements compiler.DrillDownExecutor.
func (r TimeInStates) BuildDrillDownQuery(ctx context.Context, req compiler.DrillDownQuery, access readpolicy.ReadConstraints) (compiler.DrillDownPlan, error) {
	if err := r.requireEnabled(ctx); err != nil {
		return compiler.DrillDownPlan{}, err
	}
	withSQL, args, err := r.intervalsCTE(ctx, req.Filters, access)
	if err != nil {
		return compiler.DrillDownPlan{}, err
	}
	q := squirrel.Select(
		"i.line_id",
		"i.entered_at AS period",
		"i.left_at",
		"i.organization_id",
		"i.entity_kind",
		"i.state_key",
		"i.state_label",
		"i.doc_label",
		"i.work_order_id",
		"i.repair_request_id",
		"i.customer_id",
		"i.vehicle_id",
		"i.ongoing",
		"i.duration_minutes",
		"i.duration_seconds",
		"1::bigint AS entries_count",
	).From("all_intervals i").PrefixExpr(squirrel.Expr(withSQL, args...))

	var totalExpr, valueCol string
	switch req.Column {
	case "duration_minutes":
		totalExpr, valueCol = "SUM(m.duration_minutes)", "duration_minutes"
	case "duration_seconds":
		totalExpr, valueCol = "SUM(m.duration_seconds)", "duration_seconds"
	case "entries_count":
		totalExpr, valueCol = "SUM(m.entries_count)", "entries_count"
	default:
		return compiler.DrillDownPlan{}, apperror.NewValidation("Неизвестная колонка расшифровки").WithDetail("field", req.Column)
	}
	return compiler.DrillDownPlan{
		Base:           squirrel.Select().FromSelect(q, "base"),
		Select:         []string{schema.ColumnPeriod, "left_at", "entity_kind", "state_label", "doc_label", "work_order_id", "repair_request_id", "ongoing", valueCol},
		TotalExpr:      totalExpr,
		TotalIsInteger: true,
	}, nil
}

var (
	_ readpolicy.DatasetExecutor = TimeInStates{}
	_ compiler.DrillDownExecutor = TimeInStates{}
)
