package readpolicy

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/Masterminds/squirrel"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/registerquery"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// RegisterRegistry supplies the read description of accumulation registers.
type RegisterRegistry interface {
	RegisterMeta(key string) (*metadata.RegisterMeta, bool)
}

type registerSource struct {
	entity, alias string
	view          schema.RegisterView
	meta          *metadata.RegisterMeta
	// shared is what limits the reader in the other registers of the report.
	shared []squirrel.Sqlizer
}

// RegisterQuery is what the report reads of a register view: the period
// [From, To) (a zero bound is open) and the view columns its outer query
// uses. An aggregated view groups only by the dimensions among Columns, so
// a dimension the report does not read folds into the sums, as in the
// virtual tables of 1C.
type RegisterQuery struct {
	From, To time.Time
	Columns  []string
}

// RegisterView returns the register view authorized as source key.
func (r ReadConstraints) RegisterView(key string) (schema.RegisterView, *metadata.RegisterMeta, bool) {
	source, ok := r.registers[key]
	if !ok {
		return "", nil, false
	}
	return source.view, source.meta, true
}

// RegisterSource builds the authorized register view of source key as
// SELECT … FROM (view) AS alias. The view applies the register's RLS and
// read rules to its rows before it sums them, and joins the currencies of
// the amounts it reads under their own policies.
func (r ReadConstraints) RegisterSource(ctx context.Context, key string, q RegisterQuery) (squirrel.SelectBuilder, error) {
	source, ok := r.registers[key]
	if !ok {
		return squirrel.SelectBuilder{}, fmt.Errorf("report source %q is not an authorized register view", key)
	}
	inner, err := buildRegisterView(ctx, r.reads, source, q)
	if err != nil {
		return squirrel.SelectBuilder{}, err
	}
	return squirrel.Select().FromSelect(inner, source.alias), nil
}

func buildRegisterView(ctx context.Context, s *readaccess.Service, src registerSource, q RegisterQuery) (squirrel.SelectBuilder, error) {
	meta, view := src.meta, src.view
	wanted := map[string]bool{}
	for _, column := range q.Columns {
		wanted[column] = true
	}
	requested := maps.Clone(wanted)
	policy := security.GetFieldPolicy(ctx, src.entity, "read")
	plan := planRegisterResources(ctx, s, policy, view, meta, wanted)
	rules := security.GetApplicableRules(ctx, src.entity, "read")
	fromMovements := view != schema.ViewBalances || !q.To.IsZero() || len(rules) > 0
	table := meta.MovementsTable
	if !fromMovements {
		table = meta.BalancesTable
	}
	constraints, err := SQLConstraints(ctx, s, src.entity, "r")
	if err != nil {
		return squirrel.SelectBuilder{}, err
	}
	b := squirrel.Select().From(table + " AS r").Where(constraints)
	for _, condition := range src.shared {
		b = b.Where(condition)
	}
	// Only the balance prefix may use a checkpoint. Header-level CEL can
	// distinguish original movements, so it must run on the original rows.
	// RLS uses registered dimensions, all of which the checkpoint preserves.
	var cutoff time.Time
	if meta.MonthlyTotalsTable != "" && len(rules) == 0 && fromMovements {
		if view == schema.ViewBalances {
			cutoff = q.To
		}
		if view == schema.ViewBalancesAndTurnovers && !q.From.IsZero() {
			cutoff = q.From
			if !q.To.IsZero() && q.To.Before(cutoff) {
				cutoff = q.To
			}
		}
	}
	choose := func(b squirrel.SelectBuilder) squirrel.SelectBuilder {
		if cutoff.IsZero() {
			return b
		}
		return registerquery.ForMetadata(meta).Choose(b, cutoff, q.To, "r")
	}
	if fromMovements {
		if !q.From.IsZero() && view != schema.ViewBalancesAndTurnovers && view != schema.ViewBalances {
			b = b.Where(squirrel.GtOrEq{"r.period": q.From})
		}
		if !q.To.IsZero() {
			b = b.Where(squirrel.Lt{"r.period": q.To})
		}
	}

	// Currencies of the amounts the report reads: a unit column needs its
	// currency's row, read under the currency's own policies.
	var columns, groups []string
	visible := map[string]string{}
	for _, f := range meta.Dimensions {
		code, decimals := schema.CurrencyUnitColumns(f.Column)
		if f.Type != metadata.RegisterRef || (!wanted[code] && !wanted[decimals] && !plan.currencies[f.Column]) {
			continue
		}
		currency, err := s.Require(ctx, f.Ref)
		if err != nil {
			return squirrel.SelectBuilder{}, err
		}
		alias := "u_" + f.Column
		predicate, err := SQLConstraints(ctx, s, f.Ref, alias)
		if err != nil {
			return squirrel.SelectBuilder{}, err
		}
		if plan.split && !wanted[code] && !wanted[decimals] {
			// Only keeping rows: a hidden currency hides its amounts, not
			// the row's other sums.
			b = b.JoinClause(squirrel.Expr(fmt.Sprintf("LEFT JOIN %s AS %s ON %s.id = r.%s AND ?", currency.Table, alias, alias, f.Column), predicate))
			groups = append(groups, alias+".id")
			visible[f.Column] = alias + ".id IS NOT NULL"
			wanted[f.Column] = true
			continue
		}
		b = b.JoinClause(squirrel.Expr(fmt.Sprintf("JOIN %s AS %s ON %s.id = r.%s AND ?", currency.Table, alias, alias, f.Column), predicate))
		unit := []string{alias + ".iso_code", alias + ".decimal_places"}
		columns = append(columns, unit[0]+" AS "+code, unit[1]+" AS "+decimals)
		groups = append(groups, unit...)
		visible[f.Column] = "TRUE"
		wanted[f.Column] = true
	}

	signed := func(resource string) string {
		if !meta.Balances {
			return "r." + resource
		}
		return fmt.Sprintf("CASE WHEN r.record_type = '%s' THEN r.%s ELSE -r.%s END", entity.RecordTypeReceipt, resource, resource)
	}
	kind := func(t entity.RecordType) string { return fmt.Sprintf("r.record_type = '%s'", t) }

	if view == schema.ViewMovements {
		columns = append(columns, "r.line_id", "r.period", "r.recorder_type", "r.recorder_id")
		if meta.Balances {
			columns = append(columns, "r.record_type")
		}
		for _, f := range slices.Concat(meta.Dimensions, meta.Attributes) {
			columns = append(columns, selected("r", f)...)
		}
		for _, f := range meta.Resources {
			for _, c := range schema.ViewResourceColumns(view, meta.Balances, f.Column) {
				switch c.Part {
				case schema.PartReceipt:
					columns = append(columns, fmt.Sprintf("CASE WHEN %s THEN r.%s ELSE 0 END AS %s", kind(entity.RecordTypeReceipt), f.Column, c.Name))
				case schema.PartExpense:
					columns = append(columns, fmt.Sprintf("CASE WHEN %s THEN r.%s ELSE 0 END AS %s", kind(entity.RecordTypeExpense), f.Column, c.Name))
				default:
					columns = append(columns, "r."+f.Column)
				}
			}
		}
		return b.Columns(columns...), nil
	}

	for _, f := range meta.Dimensions {
		if wanted[f.Column] {
			groups = append(groups, physical("r", f)...)
			columns = append(columns, selected("r", f)...)
		}
	}
	inPeriod := "TRUE"
	if !q.From.IsZero() {
		inPeriod = "r.period >= ?"
	}
	var having, outer []squirrel.Sqlizer
	for _, f := range meta.Resources {
		for _, c := range schema.ViewResourceColumns(view, meta.Balances, f.Column) {
			var expr squirrel.Sqlizer
			switch {
			case view == schema.ViewBalances && !fromMovements:
				expr = squirrel.Expr("SUM(r." + f.Column + ")")
			case view == schema.ViewBalances, c.Part == schema.PartTurnover, c.Part == schema.PartClosing:
				expr = squirrel.Expr("COALESCE(SUM(" + signed(f.Column) + "), 0)")
			case c.Part == schema.PartValue: // a register of turnovers
				expr = squirrel.Expr("COALESCE(SUM(r." + f.Column + "), 0)")
			case c.Part == schema.PartOpening && q.From.IsZero():
				expr = squirrel.Expr("0::numeric")
			case c.Part == schema.PartOpening:
				expr = squirrel.Expr("COALESCE(SUM("+signed(f.Column)+") FILTER (WHERE r.period < ?), 0)", q.From)
			case c.Part == schema.PartReceipt || c.Part == schema.PartExpense:
				t := entity.RecordTypeReceipt
				if c.Part == schema.PartExpense {
					t = entity.RecordTypeExpense
				}
				filter := kind(t)
				var args []any
				if view == schema.ViewBalancesAndTurnovers && !q.From.IsZero() {
					filter += " AND " + inPeriod
					args = append(args, q.From)
				}
				expr = squirrel.Expr("COALESCE(SUM(r."+f.Column+") FILTER (WHERE "+filter+"), 0)", args...)
			default:
				return squirrel.SelectBuilder{}, apperror.NewInternal(fmt.Errorf("register view %s has no column %s", view, c.Name))
			}
			b = b.Column(squirrel.Alias(expr, c.Name))
			switch {
			case !plan.keep[c.Name]:
			case !plan.split:
				having = append(having, squirrel.Expr("? <> 0", expr))
			case f.Currency != "":
				// An amount keeps the row in its own currency, if visible.
				flag := "keep_" + c.Name
				b = b.Column(squirrel.Alias(squirrel.Expr("("+visible[f.Currency]+" AND ? <> 0)", expr), flag))
				outer = append(outer, squirrel.Expr("bool_or(z."+flag+")"))
			default:
				// Other sums keep it over every currency together.
				outer = append(outer, squirrel.Expr("SUM(z."+c.Name+") <> 0"))
			}
		}
	}
	b = b.Columns(columns...)
	if len(groups) > 0 {
		b = b.GroupBy(groups...)
	}
	if !plan.split {
		if len(having) == 0 {
			// The reader sees none of the sums: no row may stand for them.
			return b.Having("FALSE"), nil
		}
		return choose(b.Having(squirrel.Or(having))), nil
	}
	b = choose(b)
	// The sums were split by currencies the report does not read: one row
	// per combination it reads, kept by its sums over them.
	var outputs []string
	for _, f := range meta.Dimensions {
		if requested[f.Column] {
			outputs = append(outputs, physicalNames(f)...)
		}
		code, decimals := schema.CurrencyUnitColumns(f.Column)
		for _, unit := range []string{code, decimals} {
			if requested[unit] {
				outputs = append(outputs, unit)
			}
		}
	}
	if len(outputs) == 0 {
		return squirrel.Select("1 AS present").FromSelect(b, "z").Having(squirrel.Or(outer)), nil
	}
	return squirrel.Select(outputs...).FromSelect(b, "z").GroupBy(outputs...).Having(squirrel.Or(outer)), nil
}

// resourcePlan is how a view reads its sums: the currencies its amounts
// are read in, the sums whose non-zero value keeps a row, and whether a
// currency the report does not read splits rows.
type resourcePlan struct {
	currencies map[string]bool
	keep       map[string]bool
	split      bool
}

// planRegisterResources decides which sums keep a row of an aggregated view.
// The sums the report reads keep it; when it reads none, every sum the
// reader may see does, an amount in its own currency, so that opposite
// amounts in two currencies never cancel out. An amount is read only with
// its currency, which is joined under the currency's own policies; it marks
// the currency column wanted.
func planRegisterResources(ctx context.Context, s *readaccess.Service, policy *security.FieldPolicy, view schema.RegisterView, meta *metadata.RegisterMeta, wanted map[string]bool) resourcePlan {
	plan := resourcePlan{currencies: map[string]bool{}, keep: map[string]bool{}}
	read := false
	for _, f := range meta.Resources {
		for _, c := range schema.ViewResourceColumns(view, meta.Balances, f.Column) {
			if wanted[c.Name] {
				read = true
				plan.keep[c.Name] = true
				if f.Currency != "" {
					plan.currencies[f.Currency] = true
				}
			}
		}
	}
	if view == schema.ViewMovements || read {
		return plan
	}
	for _, f := range meta.Resources {
		currencyReadable := f.Currency == "" || currencyUnitsReadable(ctx, s, meta, f.Currency)
		for _, c := range schema.ViewResourceColumns(view, meta.Balances, f.Column) {
			if !currencyReadable || !readable(policy, view, meta, f, c) {
				continue
			}
			plan.keep[c.Name] = true
			if f.Currency != "" {
				plan.currencies[f.Currency] = true
				plan.split = plan.split || !wanted[f.Currency]
			}
		}
	}
	return plan
}

// currencyUnitsReadable reports whether the reader may read the units of
// the currency the dimension column refers to.
func currencyUnitsReadable(ctx context.Context, s *readaccess.Service, meta *metadata.RegisterMeta, column string) bool {
	d, ok := meta.Dimension(column)
	return ok && s.RequireFields(ctx, d.Ref, "iso_code", "decimal_places") == nil
}

// readable reports whether the reader may read the column: a row is kept
// for its non-zero sums only if the reader could see them.
func readable(policy *security.FieldPolicy, view schema.RegisterView, meta *metadata.RegisterMeta, f metadata.RegisterField, c schema.ResourceColumn) bool {
	if policy == nil {
		return true
	}
	fields := []string{f.Column}
	if schema.PartNeedsRecordType(view, meta.Balances, c.Part) {
		fields = append(fields, schema.ColumnRecordType)
	}
	if f.Currency != "" {
		fields = append(fields, f.Currency)
	}
	return !slices.ContainsFunc(fields, func(field string) bool { return !policy.IsFieldAllowed(field) })
}

// physicalNames are the output columns of the dimension f.
func physicalNames(f metadata.RegisterField) []string {
	if f.Type == metadata.RegisterTypedRef {
		return []string{f.Column + "_type", f.Column + "_id"}
	}
	return []string{f.Column}
}

// physical are the stored columns of the dimension f, which group its rows.
func physical(alias string, f metadata.RegisterField) []string {
	names := physicalNames(f)
	for i, name := range names {
		names[i] = alias + "." + name
	}
	return names
}

// selected are the output columns of the dimension or attribute f. A field
// that may be empty stores an empty value, as register columns are NOT NULL;
// a report shows and filters it as NULL.
func selected(alias string, f metadata.RegisterField) []string {
	columns := physical(alias, f)
	if !f.Optional {
		return columns
	}
	empty := []string{"''"}
	switch f.Type {
	case metadata.RegisterRef:
		empty = []string{_emptyUUID}
	case metadata.RegisterTypedRef:
		empty = []string{"''", _emptyUUID}
	case metadata.RegisterDate:
		empty = []string{"'0001-01-01'::date"}
	}
	for i, name := range physicalNames(f) {
		columns[i] = fmt.Sprintf("NULLIF(%s, %s) AS %s", columns[i], empty[i], name)
	}
	return columns
}

const _emptyUUID = "'00000000-0000-0000-0000-000000000000'::uuid"

// combineRegisters keeps a report over several registers to what its reader may
// see in every one of them. A sum over registers of which one is seen in part
// would be a wrong number, not a smaller one: a reserve the reader may not see
// would look like goods that are lacking.
//
// The dimensions a profile limits in one register limit the others too. Read
// rules, and a limited dimension another register does not have, cannot be
// carried over: the report is then refused.
func combineRegisters(ctx context.Context, s *readaccess.Service, registers map[string]registerSource) error {
	scope := security.GetDataScope(ctx)
	unsupported := func(entity string) error {
		err := apperror.NewForbidden("Отчёт сопоставляет несколько регистров, а ваш профиль безопасности скрывает часть записей одного из них").WithDetail("register", entity)
		err.Code = "REPORT_POLICY_UNSUPPORTED"
		return err
	}
	for _, limiting := range registers {
		if len(security.GetApplicableRules(ctx, limiting.entity, "read")) > 0 {
			return unsupported(limiting.entity)
		}
		from, err := s.Require(ctx, limiting.entity)
		if err != nil {
			return err
		}
		for key, limited := range registers {
			if limited.entity == limiting.entity {
				continue
			}
			to, err := s.Require(ctx, limited.entity)
			if err != nil {
				return err
			}
			for dimension := range from.Dimensions {
				column, ok := to.Dimensions[dimension]
				conditions := ApplyConditions(scope, limiting.entity, map[string]string{dimension: "r." + column})
				if !ok && len(conditions) > 0 {
					return unsupported(limiting.entity)
				}
				limited.shared = append(limited.shared, conditions...)
			}
			registers[key] = limited
		}
	}
	return nil
}

// authorizeRegister checks a register source: the register exists and has
// the view. Its SQL waits for the report's columns and period.
func authorizeRegister(s *readaccess.Service, source schema.Source) (registerSource, error) {
	registry, ok := s.Definitions().(RegisterRegistry)
	if !ok {
		return registerSource{}, apperror.NewInternal(fmt.Errorf("register views are unavailable"))
	}
	meta, ok := registry.RegisterMeta(source.Entity)
	if !ok || !schema.ViewAllowed(source.View, meta.Balances) || len(source.Relations) > 0 || strings.TrimSpace(source.Alias) == "" {
		return registerSource{}, apperror.NewInternal(fmt.Errorf("report source %s is not a register view", source.Key))
	}
	return registerSource{entity: source.Entity, alias: source.Alias, view: source.View, meta: meta}, nil
}
