package service_analytics_repo

import (
	"context"
	"time"

	"github.com/Masterminds/squirrel"

	sa "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/service_analytics"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readpolicy"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/reports/compiler"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/reports/schema"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// factualVisitsSQL builds deduplicated factual service visits per customer:
//   - Only posted, non-deleted, non-cancelled work orders in factual states
//     ('in_progress', 'completed', 'closed') with automotive reception.
//   - Grouped strictly by work_order.customer_id (never payer_id or current vehicle owner!).
//   - Multiple work orders sharing the same booking or repair request count as ONE visit.
//   - Future bookings, drafts, cancellations and no-shows are excluded.
func factualVisitsCTE(access readpolicy.ReadConstraints, loc *time.Location) (squirrel.SelectBuilder, error) {
	woQ, err := access.Source("work_order")
	if err != nil {
		return squirrel.SelectBuilder{}, err
	}
	tz := loc.String()
	raw := woQ.Columns(
		"wo.id AS work_order_id",
		"wo.organization_id",
		"wo.customer_id",
		"wo.date AS visit_at",
		"(wo.date AT TIME ZONE '"+tz+"')::date AS visit_date",
		"wo.status",
		"woa.vehicle_id",
		"woa.advisor_id",
		"COALESCE('rb:' || (SELECT b.id::text FROM doc_resource_bookings b WHERE b.work_order_id = wo.id AND NOT b.deletion_mark ORDER BY b.id ASC LIMIT 1), 'rr:' || COALESCE(woa.repair_request_id, (SELECT rec.request_id FROM automotive_receptions rec WHERE rec.work_order_id = wo.id LIMIT 1))::text, 'wo:' || wo.id::text) AS visit_key",
	).Join("doc_work_orders__automotive woa ON woa.id = wo.id").
		Where("wo.posted = TRUE AND NOT wo.deletion_mark AND wo.status IN ('in_progress', 'completed', 'closed')")
	return raw, nil
}

// RepeatClients implements DatasetExecutor + DrillDownExecutor for
// automotive-repeat-clients.
type RepeatClients struct {
	OptionGuard
}

func (r RepeatClients) repeatCTE(ctx context.Context, params map[string]any, access readpolicy.ReadConstraints) (string, []any, error) {
	loc := tenantLocOrUTC(ctx)
	from, to, err := compiler.Period(params, loc)
	if err != nil {
		return "", nil, err
	}
	rawVisits, err := factualVisitsCTE(access, loc)
	if err != nil {
		return "", nil, err
	}
	cfg, err := sa.Settings.Get(ctx)
	if err != nil {
		cfg = sa.AnalyticsSettings{LostClientDays: sa.DefaultLostClientDays}
	}
	var priorFrom any
	if !from.IsZero() && cfg.RepeatVisitLookbackDays > 0 {
		priorFrom = from.AddDate(0, 0, -cfg.RepeatVisitLookbackDays)
	}
	var fromVal, toVal any
	if !from.IsZero() {
		fromVal = from
	}
	if !to.IsZero() {
		toVal = to
	}

	evAuth, hasEv := authorizedEventsSelect(ctx)
	if !hasEv {
		evAuth = squirrel.Select("NULL::uuid AS id", "NULL::uuid AS organization_id", "NULL::timestamptz AS created_at", "NULL::uuid AS customer_id").Where("FALSE")
	}

	withSQL := `WITH
	raw_visits AS (?),
	dedup_visits AS (
		SELECT DISTINCT ON (organization_id, customer_id, visit_key)
			organization_id, customer_id, visit_key,
			work_order_id, visit_at, visit_date, status, vehicle_id, advisor_id
		FROM raw_visits
		WHERE (?::timestamptz IS NULL OR visit_at < ?::timestamptz)
		ORDER BY organization_id, customer_id, visit_key, visit_at DESC, work_order_id DESC
	),
	scoped_visits AS (
		SELECT *
		FROM dedup_visits
		WHERE (?::timestamptz IS NULL OR visit_at >= ?::timestamptz)
	),
	ordered_visits AS (
		SELECT
			v.*,
			LAG(v.visit_date) OVER (PARTITION BY v.organization_id, v.customer_id ORDER BY v.visit_at ASC, v.work_order_id ASC) AS prev_visit_date,
			ROW_NUMBER() OVER (PARTITION BY v.organization_id, v.customer_id ORDER BY v.visit_at DESC, v.work_order_id DESC) AS rev_rn
		FROM scoped_visits v
	),
	ev_auth AS (?),
	ev_counts AS (
		SELECT organization_id, customer_id, GREATEST(0, COUNT(*) - 1)::bigint AS repeat_interactions
		FROM ev_auth
		WHERE customer_id IS NOT NULL
		  AND (?::timestamptz IS NULL OR created_at >= ?::timestamptz)
		  AND (?::timestamptz IS NULL OR created_at < ?::timestamptz)
		GROUP BY organization_id, customer_id
	)`
	args := []any{
		rawVisits,
		toVal, toVal,
		priorFrom, priorFrom,
		evAuth,
		fromVal, fromVal,
		toVal, toVal,
	}
	return withSQL, args, nil
}

// BuildQuery implements readpolicy.DatasetExecutor.
func (r RepeatClients) BuildQuery(ctx context.Context, params map[string]any, access readpolicy.ReadConstraints) (squirrel.SelectBuilder, error) {
	if err := r.requireEnabled(ctx); err != nil {
		return squirrel.SelectBuilder{}, err
	}
	loc := tenantLocOrUTC(ctx)
	from, _, err := compiler.Period(params, loc)
	if err != nil {
		return squirrel.SelectBuilder{}, err
	}
	withSQL, args, err := r.repeatCTE(ctx, params, access)
	if err != nil {
		return squirrel.SelectBuilder{}, err
	}
	var fromVal any
	if !from.IsZero() {
		fromVal = from
	}
	onlyRepeat := boolFilter(params, "only_repeat")

	q := squirrel.Select().
		Column("o.organization_id").
		Column("o.customer_id").
		Column(squirrel.Expr("COUNT(*) FILTER (WHERE ?::timestamptz IS NULL OR o.visit_at >= ?::timestamptz)::bigint AS visits_in_period", fromVal, fromVal)).
		Column(squirrel.Expr("COUNT(*) FILTER (WHERE ?::timestamptz IS NOT NULL AND o.visit_at < ?::timestamptz)::bigint AS prior_visits", fromVal, fromVal)).
		Column("COUNT(*)::bigint AS total_visits").
		Column("(COUNT(*) >= 2) AS is_repeat").
		Column("COUNT(DISTINCT o.vehicle_id)::bigint AS vehicles_count").
		Column("MIN(o.visit_date) AS first_visit_date").
		Column("MAX(o.visit_date) AS last_visit_date").
		Column("(ARRAY_AGG(o.work_order_id ORDER BY o.visit_at DESC, o.work_order_id DESC))[1] AS last_work_order_id").
		Column("(ARRAY_AGG(o.vehicle_id ORDER BY o.visit_at DESC, o.work_order_id DESC))[1] AS last_vehicle_id").
		Column("(ARRAY_AGG(o.advisor_id ORDER BY o.visit_at DESC, o.work_order_id DESC))[1] AS last_advisor_id").
		Column("CASE WHEN COUNT(*) >= 2 THEN ROUND(AVG(o.visit_date - o.prev_visit_date) FILTER (WHERE o.prev_visit_date IS NOT NULL))::bigint ELSE NULL END AS avg_interval_days").
		Column("MAX(CASE WHEN o.rev_rn = 1 AND o.prev_visit_date IS NOT NULL THEN (o.visit_date - o.prev_visit_date)::bigint END) AS last_interval_days").
		Column("COALESCE(MAX(ec.repeat_interactions), 0)::bigint AS repeat_interactions_count").
		From("ordered_visits o").
		LeftJoin("ev_counts ec ON ec.organization_id = o.organization_id AND ec.customer_id = o.customer_id").
		GroupBy("o.organization_id", "o.customer_id").
		Having("COUNT(*) FILTER (WHERE ?::timestamptz IS NULL OR o.visit_at >= ?::timestamptz) > 0", fromVal, fromVal).
		PrefixExpr(squirrel.Expr(withSQL, args...))

	if onlyRepeat {
		q = q.Having("COUNT(*) >= 2")
	}
	return squirrel.Select().FromSelect(q, "base"), nil
}

// DrillDownSpec implements compiler.DrillDownExecutor.
func (r RepeatClients) DrillDownSpec() compiler.DrillDownSpec {
	woAcc := []schema.FieldAccess{{Entity: "work_order", Fields: []string{"id", "number", "date", "organization_id", "customer_id", "status"}}}
	return compiler.DrillDownSpec{
		Columns:    []string{"visits_in_period", "prior_visits", "total_visits"},
		Dimensions: []string{"organization_id", "customer_id"},
		Movements: &schema.Dataset{
			Key: "automotive-repeat-clients-visits",
			Fields: []schema.Field{
				{Name: schema.ColumnPeriod, Label: "Дата визита", Kind: schema.FieldDimension, Type: schema.TypeDatetime, Access: woAcc},
				{Name: "organization_id", Label: "Организация", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "organization", Access: woAcc},
				{Name: "customer_id", Label: "Клиент", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "counterparty", Access: woAcc},
				{Name: "work_order_id", Label: "Заказ-наряд", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "work_order", Access: woAcc},
				{Name: "vehicle_id", Label: "Автомобиль", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "vehicle", Access: woAcc},
				{Name: "advisor_id", Label: "Мастер-приёмщик", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "employee", Access: woAcc},
				{Name: "status", Label: "Статус", Kind: schema.FieldDimension, Type: schema.TypeString, Access: woAcc},
				{Name: "visit_count", Label: "Визитов", Kind: schema.FieldMeasure, Type: schema.TypeInteger, Access: woAcc},
			},
		},
	}
}

// BuildDrillDownQuery implements compiler.DrillDownExecutor.
func (r RepeatClients) BuildDrillDownQuery(ctx context.Context, req compiler.DrillDownQuery, access readpolicy.ReadConstraints) (compiler.DrillDownPlan, error) {
	if err := r.requireEnabled(ctx); err != nil {
		return compiler.DrillDownPlan{}, err
	}
	loc := tenantLocOrUTC(ctx)
	from, _, err := compiler.Period(req.Filters, loc)
	if err != nil {
		return compiler.DrillDownPlan{}, err
	}
	withSQL, args, err := r.repeatCTE(ctx, req.Filters, access)
	if err != nil {
		return compiler.DrillDownPlan{}, err
	}
	q := squirrel.Select(
		"o.work_order_id AS line_id",
		"o.visit_at AS period",
		"o.organization_id",
		"o.customer_id",
		"o.work_order_id",
		"o.vehicle_id",
		"o.advisor_id",
		"o.status",
		"1::bigint AS visit_count",
	).From("ordered_visits o").PrefixExpr(squirrel.Expr(withSQL, args...))
	switch req.Column {
	case "visits_in_period":
		if !from.IsZero() {
			q = q.Where(squirrel.GtOrEq{"o.visit_at": from})
		}
	case "prior_visits":
		if !from.IsZero() {
			q = q.Where(squirrel.Lt{"o.visit_at": from})
		} else {
			q = q.Where("FALSE")
		}
	case "total_visits":
	default:
		return compiler.DrillDownPlan{}, apperror.NewValidation("Неизвестная колонка расшифровки").WithDetail("field", req.Column)
	}
	return compiler.DrillDownPlan{
		Base:           squirrel.Select().FromSelect(q, "base"),
		Select:         []string{schema.ColumnPeriod, "work_order_id", "vehicle_id", "advisor_id", "status", "visit_count"},
		TotalExpr:      "SUM(m.visit_count)",
		TotalIsInteger: true,
	}, nil
}

// LostClients implements DatasetExecutor + DrillDownExecutor for
// automotive-lost-clients with configurable threshold (tenant setting or
// per-run override), exact inclusive boundary (days_absent >= threshold_days),
// strict cutoff isolation, multi-vehicle aggregation per customer, and
// protection against false lost classification from restricted rights.
type LostClients struct {
	OptionGuard
	Now func() time.Time
}

func (r LostClients) resolveParams(ctx context.Context, params map[string]any) (asOfDay types.Date, asOfEnd time.Time, threshold int, loc *time.Location, err error) {
	loc = tenantLocOrUTC(ctx)
	_, to, err := compiler.Period(params, loc)
	if err != nil {
		return types.Date{}, time.Time{}, 0, nil, err
	}
	if to.IsZero() {
		now := time.Now().UTC()
		if r.Now != nil {
			now = r.Now().UTC()
		}
		asOfDay = types.DateOf(now, loc)
		asOfEnd = asOfDay.AddDays(1).Start(loc)
	} else {
		asOfEnd = to
		asOfDay = types.DateOf(to.Add(-time.Microsecond), loc)
	}
	cfg, cfgErr := sa.Settings.Get(ctx)
	defaultDays := sa.DefaultLostClientDays
	if cfgErr == nil && cfg.LostClientDays > 0 {
		defaultDays = cfg.LostClientDays
	}
	threshold, err = sa.ParseLostDays(params["lost_days"], defaultDays)
	if err != nil {
		return types.Date{}, time.Time{}, 0, nil, err
	}
	return asOfDay, asOfEnd, threshold, loc, nil
}

func (r LostClients) lostCTE(ctx context.Context, params map[string]any, access readpolicy.ReadConstraints) (string, []any, int, error) {
	asOfDay, asOfEnd, threshold, loc, err := r.resolveParams(ctx, params)
	if err != nil {
		return "", nil, 0, err
	}
	rawVisits, err := factualVisitsCTE(access, loc)
	if err != nil {
		return "", nil, 0, err
	}
	tz := loc.String()
	asOfStr := asOfDay.String()

	// Note on security & false-lost prevention (§5):
	// raw_latest checks whether ANY non-deleted factual visit exists for the same
	// (organization_id, customer_id) on or before asOfEnd whose absence is < threshold.
	// It NEVER projects any hidden document ID, number, vehicle or amount — it only
	// suppresses false "lost" classification if a newer visit is hidden by CEL/RLS!
	withSQL := `WITH
	raw_visits AS (?),
	visible_visits AS (
		SELECT DISTINCT ON (organization_id, customer_id, visit_key)
			organization_id, customer_id, visit_key,
			work_order_id, visit_at, visit_date, status, vehicle_id, advisor_id
		FROM raw_visits
		WHERE visit_at < ?::timestamptz
		ORDER BY organization_id, customer_id, visit_key, visit_at DESC, work_order_id DESC
	),
	client_agg AS (
		SELECT
			v.organization_id,
			v.customer_id,
			MAX(v.visit_date) AS last_visit_date,
			MAX(v.visit_at) AS last_visit_at,
			(?::date - MAX(v.visit_date))::bigint AS days_absent,
			?::bigint AS threshold_days,
			COUNT(*)::bigint AS total_visits,
			COUNT(DISTINCT v.vehicle_id)::bigint AS vehicles_count,
			(ARRAY_AGG(v.work_order_id ORDER BY v.visit_at DESC, v.work_order_id DESC))[1] AS last_work_order_id,
			(ARRAY_AGG(v.vehicle_id ORDER BY v.visit_at DESC, v.work_order_id DESC))[1] AS last_vehicle_id,
			(ARRAY_AGG(v.advisor_id ORDER BY v.visit_at DESC, v.work_order_id DESC))[1] AS last_advisor_id,
			EXISTS (
				SELECT 1
				FROM doc_work_orders w2
				JOIN doc_work_orders__automotive wa2 ON wa2.id = w2.id
				WHERE w2.organization_id = v.organization_id
				  AND w2.customer_id = v.customer_id
				  AND w2.posted = TRUE AND NOT w2.deletion_mark
				  AND w2.status IN ('in_progress', 'completed', 'closed')
				  AND w2.date < ?::timestamptz
				  AND (w2.date AT TIME ZONE ?)::date > MAX(v.visit_date)
				  AND (?::date - (w2.date AT TIME ZONE ?)::date) < ?::int
			) AS has_hidden_recent_visit
		FROM visible_visits v
		GROUP BY v.organization_id, v.customer_id
	)`
	args := []any{
		rawVisits,
		asOfEnd,
		asOfStr,
		threshold,
		asOfEnd,
		tz,
		asOfStr,
		tz,
		threshold,
	}
	return withSQL, args, threshold, nil
}

// BuildQuery implements readpolicy.DatasetExecutor.
func (r LostClients) BuildQuery(ctx context.Context, params map[string]any, access readpolicy.ReadConstraints) (squirrel.SelectBuilder, error) {
	if err := r.requireEnabled(ctx); err != nil {
		return squirrel.SelectBuilder{}, err
	}
	withSQL, args, _, err := r.lostCTE(ctx, params, access)
	if err != nil {
		return squirrel.SelectBuilder{}, err
	}
	includeActive := boolFilter(params, "include_active")
	q := squirrel.Select(
		"c.organization_id",
		"c.customer_id",
		"c.last_visit_date",
		"c.days_absent",
		"c.threshold_days",
		"(c.days_absent >= c.threshold_days AND NOT c.has_hidden_recent_visit) AS is_lost",
		"c.total_visits",
		"c.vehicles_count",
		"c.last_work_order_id",
		"c.last_vehicle_id",
		"c.last_advisor_id",
	).From("client_agg c").
		Where("NOT c.has_hidden_recent_visit").
		PrefixExpr(squirrel.Expr(withSQL, args...))
	if !includeActive {
		q = q.Where("c.days_absent >= c.threshold_days")
	}
	return squirrel.Select().FromSelect(q, "base"), nil
}

// DrillDownSpec implements compiler.DrillDownExecutor.
func (r LostClients) DrillDownSpec() compiler.DrillDownSpec {
	woAcc := []schema.FieldAccess{{Entity: "work_order", Fields: []string{"id", "number", "date", "organization_id", "customer_id", "status"}}}
	return compiler.DrillDownSpec{
		Columns:    []string{"total_visits", "days_absent"},
		Dimensions: []string{"organization_id", "customer_id"},
		Movements: &schema.Dataset{
			Key: "automotive-lost-clients-visits",
			Fields: []schema.Field{
				{Name: schema.ColumnPeriod, Label: "Дата визита", Kind: schema.FieldDimension, Type: schema.TypeDatetime, Access: woAcc},
				{Name: "organization_id", Label: "Организация", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "organization", Access: woAcc},
				{Name: "customer_id", Label: "Клиент", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "counterparty", Access: woAcc},
				{Name: "work_order_id", Label: "Заказ-наряд (визит)", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "work_order", Access: woAcc},
				{Name: "vehicle_id", Label: "Автомобиль", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "vehicle", Access: woAcc},
				{Name: "advisor_id", Label: "Мастер-приёмщик", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "employee", Access: woAcc},
				{Name: "status", Label: "Статус", Kind: schema.FieldDimension, Type: schema.TypeString, Access: woAcc},
				{Name: "visit_count", Label: "Визитов", Kind: schema.FieldMeasure, Type: schema.TypeInteger, Access: woAcc},
				{Name: "days_absent", Label: "Дней без визита", Kind: schema.FieldMeasure, Type: schema.TypeInteger, Access: woAcc},
			},
		},
	}
}

// BuildDrillDownQuery implements compiler.DrillDownExecutor.
func (r LostClients) BuildDrillDownQuery(ctx context.Context, req compiler.DrillDownQuery, access readpolicy.ReadConstraints) (compiler.DrillDownPlan, error) {
	if err := r.requireEnabled(ctx); err != nil {
		return compiler.DrillDownPlan{}, err
	}
	withSQL, args, _, err := r.lostCTE(ctx, req.Filters, access)
	if err != nil {
		return compiler.DrillDownPlan{}, err
	}
	includeActive := boolFilter(req.Filters, "include_active")
	q := squirrel.Select(
		"v.work_order_id AS line_id",
		"v.visit_at AS period",
		"v.organization_id",
		"v.customer_id",
		"v.work_order_id",
		"v.vehicle_id",
		"v.advisor_id",
		"v.status",
		"1::bigint AS visit_count",
		"c.days_absent",
	).From("visible_visits v").
		Join("client_agg c ON c.organization_id = v.organization_id AND c.customer_id = v.customer_id").
		Where("NOT c.has_hidden_recent_visit").
		PrefixExpr(squirrel.Expr(withSQL, args...))
	if !includeActive {
		q = q.Where("c.days_absent >= c.threshold_days")
	}
	totalExpr := "SUM(m.visit_count)"
	valueCol := "visit_count"
	if req.Column == "days_absent" {
		totalExpr = "MAX(m.days_absent)"
		valueCol = "days_absent"
	}
	return compiler.DrillDownPlan{
		Base:           squirrel.Select().FromSelect(q, "base"),
		Select:         []string{schema.ColumnPeriod, "work_order_id", "vehicle_id", "advisor_id", "status", valueCol},
		TotalExpr:      totalExpr,
		TotalIsInteger: true,
	}, nil
}

var (
	_ readpolicy.DatasetExecutor = RepeatClients{}
	_ compiler.DrillDownExecutor = RepeatClients{}
	_ readpolicy.DatasetExecutor = LostClients{}
	_ compiler.DrillDownExecutor = LostClients{}
)
