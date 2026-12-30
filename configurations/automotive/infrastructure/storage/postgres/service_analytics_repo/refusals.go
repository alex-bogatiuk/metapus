package service_analytics_repo

import (
	"context"

	"github.com/Masterminds/squirrel"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readpolicy"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/reports/compiler"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/reports/schema"
)

// RefusalKinds cleanly separates interaction refusals/cancellations,
// appointment cancellations/no-shows, estimate line refusals, and manual
// recommendation refusals (never mixing deferred works or supplier refusals).
var RefusalKinds = []schema.EnumValue{
	{Value: "interaction_refusal", Label: "Отказ от обращения"},
	{Value: "interaction_cancellation", Label: "Отмена обращения"},
	{Value: "appointment_cancellation", Label: "Отмена записи на визит"},
	{Value: "appointment_no_show", Label: "Неявка на запись"},
	{Value: "estimate_line_declined", Label: "Отказ от строки сметы"},
	{Value: "recommendation_declined", Label: "Отказ от рекомендации (ручной)"},
}

// RefusalReasons implements DatasetExecutor + DrillDownExecutor for
// automotive-refusal-reasons.
type RefusalReasons struct {
	OptionGuard
}

func (r RefusalReasons) eventsCTE(ctx context.Context, params map[string]any, access readpolicy.ReadConstraints) (string, []any, error) {
	loc := tenantLocOrUTC(ctx)
	from, to, err := compiler.Period(params, loc)
	if err != nil {
		return "", nil, err
	}
	rrQ, err := access.Source("repair_request")
	if err != nil {
		return "", nil, err
	}
	woQ, err := access.Source("work_order")
	if err != nil {
		return "", nil, err
	}
	rrAuth := rrQ.Columns(
		"rr.id", "rr.number", "rr.date", "rr.organization_id", "rr.vehicle_id",
		"rr.advisor_id", "rr.currency_id", "rr_cur.iso_code AS currency", "rr_cur.decimal_places AS currency_decimal_places",
	).Where("NOT rr.deletion_mark")

	woAuth := woQ.Columns("wo.id", "wo.organization_id", "wo.customer_id", "woa.vehicle_id", "woa.advisor_id").
		Join("doc_work_orders__automotive woa ON woa.id = wo.id").
		Where("NOT wo.deletion_mark")

	var rbAuth squirrel.SelectBuilder
	if rbQ, rbErr := access.Source("resource_booking"); rbErr == nil {
		rbAuth = rbQ.Columns(
			"rb.id", "rb.number", "rb.date", "rb.updated_at", "rb.organization_id",
			"rb.customer_id", "rb.status", "rb.cancel_reason",
			"rba.vehicle_id", "rba.advisor_id",
		).Join("doc_resource_bookings__automotive rba ON rba.id = rb.id").
			Where("NOT rb.deletion_mark AND rb.status IN ('cancelled', 'no_show')")
	} else {
		rbAuth = squirrel.Select(
			"NULL::uuid AS id", "''::text AS number", "NULL::timestamptz AS date", "NULL::timestamptz AS updated_at",
			"NULL::uuid AS organization_id", "NULL::uuid AS customer_id", "''::text AS status",
			"''::text AS cancel_reason", "NULL::uuid AS vehicle_id", "NULL::uuid AS advisor_id",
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

	defCurID, defCurCode, defCurDec := defaultCurrencyFallback(ctx)
	var defCurIDArg any
	if defCurID != "" {
		defCurIDArg = defCurID
	}
	var fromVal, toVal any
	if !from.IsZero() {
		fromVal = from
	}
	if !to.IsZero() {
		toVal = to
	}
	kindFilter := stringFilter(params, "refusal_kind")
	channelFilter := stringFilter(params, "channel")

	// Deduplication guarantee (§5.4):
	//   - Estimate line refusals (doc_repair_requests__lines.decision='declined') are included ONCE
	//     with exact line_no, item_id, refusal_reason_id, decided_at and declined_amount.
	//   - Recommendation refusals ONLY include manual decisions (e.manual = TRUE), explicitly
	//     excluding derived RepairRequest sync rows (e.manual = FALSE) so the same refusal is never
	//     counted in both estimate_line_declined and recommendation_declined!
	//   - Deferred lines (decision='deferred') and supplier refusals are strictly excluded.
	rbHist := postgres.DocumentStatusHistorySelect("resource_booking")
	withSQL := `WITH
	rr_auth AS (?),
	wo_auth AS (?),
	rb_auth AS (?),
	ev_auth AS (?),
	rb_hist AS (?),
	raw_refusals AS (
		-- 1. Interaction refusals & cancellations
		SELECT
			ev.id AS line_id,
			COALESCE(
				(SELECT MAX(h.changed_at) FROM sys_customer_event_state_history h WHERE h.event_id = ev.id AND h.state = ev.state),
				ev.created_at
			) AS decided_at,
			CASE WHEN ev.state = 'refused' THEN 'interaction_refusal' ELSE 'interaction_cancellation' END::text AS refusal_kind,
			ev.organization_id,
			ev.customer_id,
			NULL::uuid AS vehicle_id,
			ev.employee_id AS advisor_id,
			ev.channel,
			NULL::uuid AS refusal_reason_id,
			COALESCE(NULLIF(ev.refusal, ''), CASE WHEN ev.state = 'cancelled' THEN 'Отмена обращения' ELSE 'Без причины' END) AS reason_text,
			('Обращение от ' || to_char(ev.created_at, 'DD.MM.YYYY'))::text AS source_document_label,
			NULL::uuid AS repair_request_id,
			NULL::uuid AS resource_booking_id,
			NULL::uuid AS item_id,
			0::int AS line_no,
			0::bigint AS declined_amount,
			?::uuid AS currency_id,
			?::text AS currency,
			?::int AS currency_decimal_places
		FROM ev_auth ev
		WHERE ev.state IN ('refused', 'cancelled')

		UNION ALL

		-- 2. Appointment cancellations & no-shows
		SELECT
			rb.id AS line_id,
			COALESCE(
				(SELECT MAX(h.changed_at) FROM rb_hist h WHERE h.document_id = rb.id AND h.status = rb.status),
				rb.updated_at, rb.date
			) AS decided_at,
			CASE WHEN rb.status = 'no_show' THEN 'appointment_no_show' ELSE 'appointment_cancellation' END::text AS refusal_kind,
			rb.organization_id,
			rb.customer_id,
			rb.vehicle_id,
			rb.advisor_id,
			''::text AS channel,
			NULL::uuid AS refusal_reason_id,
			COALESCE(NULLIF(rb.cancel_reason, ''), CASE WHEN rb.status = 'no_show' THEN 'Неявка клиента' ELSE 'Причина не указана' END) AS reason_text,
			('Запись № ' || rb.number)::text AS source_document_label,
			NULL::uuid AS repair_request_id,
			rb.id AS resource_booking_id,
			NULL::uuid AS item_id,
			0::int AS line_no,
			0::bigint AS declined_amount,
			?::uuid AS currency_id,
			?::text AS currency,
			?::int AS currency_decimal_places
		FROM rb_auth rb

		UNION ALL

		-- 3. Estimate line refusals (strictly decision = 'declined'; deferred excluded!)
		SELECT
			l.line_id,
			COALESCE(l.decided_at, rr.date) AS decided_at,
			'estimate_line_declined'::text AS refusal_kind,
			rr.organization_id,
			COALESCE(v.proprietor_id, (SELECT w.customer_id FROM automotive_receptions rec JOIN wo_auth w ON w.id = rec.work_order_id WHERE rec.request_id = rr.id LIMIT 1)) AS customer_id,
			rr.vehicle_id,
			rr.advisor_id,
			''::text AS channel,
			l.refusal_reason_id,
			COALESCE(rf.name, 'Без причины') AS reason_text,
			('Заявка на ремонт № ' || rr.number || ', стр. ' || l.line_no::text)::text AS source_document_label,
			rr.id AS repair_request_id,
			NULL::uuid AS resource_booking_id,
			l.item_id,
			l.line_no,
			l.total::bigint AS declined_amount,
			rr.currency_id,
			rr.currency,
			rr.currency_decimal_places
		FROM rr_auth rr
		JOIN doc_repair_requests__lines l ON l.document_id = rr.id
		LEFT JOIN cat_refusal_reasons rf ON rf.id = l.refusal_reason_id
		LEFT JOIN cat_vehicles v ON v.id = rr.vehicle_id
		WHERE l.decision = 'declined'

		UNION ALL

		-- 4. Manual recommendation refusals (manual = TRUE strictly prevents duplicating estimate_line_declined!)
		SELECT
			e.id AS line_id,
			e.at AS decided_at,
			'recommendation_declined'::text AS refusal_kind,
			COALESCE(rr_src.organization_id, wo_src.organization_id) AS organization_id,
			v.proprietor_id AS customer_id,
			NULLIF(rec.vehicle_id, '00000000-0000-0000-0000-000000000000'::uuid) AS vehicle_id,
			COALESCE(rr_src.advisor_id, wo_src.advisor_id) AS advisor_id,
			''::text AS channel,
			e.refusal_reason_id,
			COALESCE(rf.name, NULLIF(e.comment, ''), 'Без причины') AS reason_text,
			COALESCE('Рекомендация: ' || NULLIF(rec.description, ''), 'Рекомендация') AS source_document_label,
			rr_src.id AS repair_request_id,
			NULL::uuid AS resource_booking_id,
			NULLIF(rec.item_id, '00000000-0000-0000-0000-000000000000'::uuid) AS item_id,
			0::int AS line_no,
			0::bigint AS declined_amount,
			?::uuid AS currency_id,
			?::text AS currency,
			?::int AS currency_decimal_places
		FROM automotive_recommendation_events e
		JOIN reg_car_recommendations rec ON rec.recommendation = e.recommendation_id::text
		LEFT JOIN rr_auth rr_src ON rec.source_type = 'RepairRequest' AND rr_src.id = rec.source_id
		LEFT JOIN wo_auth wo_src ON rec.source_type = 'WorkOrder' AND wo_src.id = rec.source_id
		LEFT JOIN cat_vehicles v ON v.id = NULLIF(rec.vehicle_id, '00000000-0000-0000-0000-000000000000'::uuid)
		LEFT JOIN cat_refusal_reasons rf ON rf.id = e.refusal_reason_id
		WHERE e.state = 'declined' AND e.manual = TRUE
		  AND (rr_src.id IS NOT NULL OR wo_src.id IS NOT NULL)
	),
	filtered_refusals AS (
		SELECT *
		FROM raw_refusals f
		WHERE (?::timestamptz IS NULL OR f.decided_at >= ?::timestamptz)
		  AND (?::timestamptz IS NULL OR f.decided_at < ?::timestamptz)
		  AND (?::text = '' OR f.refusal_kind = ?::text)
		  AND (?::text = '' OR f.channel = ?::text)
	)`
	args := []any{
		rrAuth, woAuth, rbAuth, evAuth, rbHist,
		defCurIDArg, defCurCode, defCurDec,
		defCurIDArg, defCurCode, defCurDec,
		defCurIDArg, defCurCode, defCurDec,
		fromVal, fromVal,
		toVal, toVal,
		kindFilter, kindFilter,
		channelFilter, channelFilter,
	}
	return withSQL, args, nil
}

// BuildQuery implements readpolicy.DatasetExecutor.
func (r RefusalReasons) BuildQuery(ctx context.Context, params map[string]any, access readpolicy.ReadConstraints) (squirrel.SelectBuilder, error) {
	if err := r.requireEnabled(ctx); err != nil {
		return squirrel.SelectBuilder{}, err
	}
	withSQL, args, err := r.eventsCTE(ctx, params, access)
	if err != nil {
		return squirrel.SelectBuilder{}, err
	}
	q := squirrel.Select(
		"f.decided_at",
		"f.refusal_kind",
		"f.organization_id",
		"f.customer_id",
		"f.vehicle_id",
		"f.advisor_id",
		"f.channel",
		"f.refusal_reason_id",
		"f.reason_text",
		"f.source_document_label",
		"f.repair_request_id",
		"f.resource_booking_id",
		"f.item_id",
		"f.line_no",
		"1::bigint AS events_count",
		"f.declined_amount",
		"f.currency_id",
		"f.currency",
		"f.currency_decimal_places",
	).From("filtered_refusals f").PrefixExpr(squirrel.Expr(withSQL, args...))
	return squirrel.Select().FromSelect(q, "base"), nil
}

// DrillDownSpec implements compiler.DrillDownExecutor.
func (r RefusalReasons) DrillDownSpec() compiler.DrillDownSpec {
	rrAcc := []schema.FieldAccess{{Entity: "repair_request", Fields: []string{"id", "number", "organization_id", "date", "currency_id", "lines.decision", "lines.total"}}}
	return compiler.DrillDownSpec{
		Columns:    []string{"events_count", "declined_amount"},
		Dimensions: []string{"organization_id", "refusal_kind", "refusal_reason_id", "reason_text"},
		Movements: &schema.Dataset{
			Key: "automotive-refusal-reasons-details",
			Fields: []schema.Field{
				{Name: schema.ColumnPeriod, Label: "Время решения", Kind: schema.FieldDimension, Type: schema.TypeDatetime, Access: rrAcc},
				{Name: "organization_id", Label: "Организация", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "organization", Access: rrAcc},
				{Name: "refusal_kind", Label: "Вид события", Kind: schema.FieldDimension, Type: schema.TypeEnum, Access: rrAcc, EnumValues: RefusalKinds},
				{Name: "refusal_reason_id", Label: "Причина (справочник)", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "refusal_reason", Access: rrAcc},
				{Name: "reason_text", Label: "Причина", Kind: schema.FieldAttribute, Type: schema.TypeString, Access: rrAcc},
				{Name: "source_document_label", Label: "Источник", Kind: schema.FieldAttribute, Type: schema.TypeString, Access: rrAcc},
				{Name: "repair_request_id", Label: "Заявка на ремонт", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "repair_request", Access: rrAcc},
				{Name: "item_id", Label: "Работа / деталь", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "item", Access: rrAcc},
				{Name: "line_no", Label: "Строка", Kind: schema.FieldDimension, Type: schema.TypeInteger, Access: rrAcc},
				{Name: "events_count", Label: "Случаев", Kind: schema.FieldMeasure, Type: schema.TypeInteger, Access: rrAcc},
			},
		},
	}
}

// BuildDrillDownQuery implements compiler.DrillDownExecutor.
func (r RefusalReasons) BuildDrillDownQuery(ctx context.Context, req compiler.DrillDownQuery, access readpolicy.ReadConstraints) (compiler.DrillDownPlan, error) {
	if err := r.requireEnabled(ctx); err != nil {
		return compiler.DrillDownPlan{}, err
	}
	withSQL, args, err := r.eventsCTE(ctx, req.Filters, access)
	if err != nil {
		return compiler.DrillDownPlan{}, err
	}
	q := squirrel.Select(
		"f.line_id",
		"f.decided_at AS period",
		"f.organization_id",
		"f.refusal_kind",
		"f.refusal_reason_id",
		"f.reason_text",
		"f.source_document_label",
		"f.repair_request_id",
		"f.item_id",
		"f.line_no",
		"1::bigint AS events_count",
		"f.declined_amount",
	).From("filtered_refusals f").PrefixExpr(squirrel.Expr(withSQL, args...))

	switch req.Column {
	case "events_count":
		return compiler.DrillDownPlan{
			Base:           squirrel.Select().FromSelect(q, "base"),
			Select:         []string{schema.ColumnPeriod, "refusal_kind", "reason_text", "source_document_label", "repair_request_id", "item_id", "line_no", "events_count"},
			TotalExpr:      "SUM(m.events_count)",
			TotalIsInteger: true,
		}, nil
	case "declined_amount":
		return compiler.DrillDownPlan{
			Base:         squirrel.Select().FromSelect(q, "base"),
			Select:       []string{schema.ColumnPeriod, "refusal_kind", "reason_text", "source_document_label", "repair_request_id", "item_id", "line_no", "events_count"},
			TotalExpr:    "SUM(m.declined_amount)",
			TotalIsMoney: true,
		}, nil
	default:
		return compiler.DrillDownPlan{}, apperror.NewValidation("Неизвестная колонка расшифровки").WithDetail("field", req.Column)
	}
}

var (
	_ readpolicy.DatasetExecutor = RefusalReasons{}
	_ compiler.DrillDownExecutor = RefusalReasons{}
)
