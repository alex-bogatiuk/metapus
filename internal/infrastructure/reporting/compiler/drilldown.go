package compiler

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Masterminds/squirrel"
	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/domain/filter"
	reportcontract "github.com/alex-bogatiuk/metapus/internal/domain/reports/contract"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/readpolicy"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	pgfilter "github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/filter"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// DrillDownPage is how many movements one drill-down request returns.
const DrillDownPage = 200

// DrillDownRequest asks for the movements behind a sum of a report.
type DrillDownRequest struct {
	// Query is the report as it was formed.
	Query QueryRequest `json:"query"`
	// Column is the key of the sum.
	Column string `json:"column"`
	// Row is the dimensions of the sum's row, a group subtotal's pinned
	// dimensions, or empty for the report's grand total (when Aggregate is true).
	Row map[string]any `json:"row"`
	// Aggregate marks a drill-down on a subtotal or grand-total cell rather
	// than a single data row.
	Aggregate bool `json:"aggregate,omitzero"`
	Offset    int  `json:"offset,omitzero"`
}

// DrillDownResponse is a page of the movements, the latest first, and the sum
// of all of them, in the units of the report's column.
type DrillDownResponse struct {
	Columns    []reportcontract.ReportColumn `json:"columns"`
	Items      []map[string]any              `json:"items"`
	TotalItems int                           `json:"totalItems"`
	Total      string                        `json:"total"`
	// Version changes when any of the movements does: pages of different
	// versions do not follow each other.
	Version string `json:"version"`
}

// DrillDownSpec declares the sums and dimensions of a custom DatasetExecutor
// that can open the underlying movements to source documents, together with
// the schema describing those movement columns.
type DrillDownSpec struct {
	Columns    []string
	Dimensions []string
	Movements  *schema.Dataset
}

// DrillDownQuery is the authorized drill-down request passed to a DrillDownExecutor.
type DrillDownQuery struct {
	Filters   map[string]any
	Column    string
	Row       map[string]any
	Aggregate bool
}

// DrillDownPlan is the SQL query and total expression returned by a DrillDownExecutor.
type DrillDownPlan struct {
	// Base is the SELECT builder aliased as "base" (same contract as DatasetExecutor.BuildQuery).
	// It must project a stable "line_id" column for deterministic pagination and version hashing.
	Base squirrel.SelectBuilder
	// Select lists the logical field names of Spec.Movements to project.
	Select []string
	// TotalExpr is a SQL aggregate expression over alias "m" (e.g. "SUM(m.quantity)").
	TotalExpr string
	// TotalIsMoney selects minor-unit money normalization (true) or quantity normalization (false).
	TotalIsMoney bool
	// TotalIsInteger formats TotalExpr as a plain integer (counts, minutes, days)
	// without dividing by types.QuantityScale.
	TotalIsInteger bool
}

// DrillDownExecutor is an optional interface a readpolicy.DatasetExecutor may
// implement to support movement drill-down to underlying documents.
type DrillDownExecutor interface {
	DrillDownSpec() DrillDownSpec
	BuildDrillDownQuery(ctx context.Context, req DrillDownQuery, access readpolicy.ReadConstraints) (DrillDownPlan, error)
}

// registerSum is a sum of a register view: the part of the resource it holds
// and the columns of the movements it is made of.
type registerSum struct {
	resource metadata.RegisterField
	part     schema.ResourcePart
	columns  []string
}

// registerSumOf finds the sum the report ds shows in the column key.
func registerSumOf(meta *metadata.RegisterMeta, ds *schema.Dataset, key string) (registerSum, bool) {
	field := ds.FindField(key)
	if field == nil || field.Kind != schema.FieldMeasure {
		return registerSum{}, false
	}
	for _, r := range meta.Resources {
		for _, c := range schema.ViewResourceColumns(ds.Sources[0].View, meta.Balances, r.Column) {
			if c.Name != field.Name {
				continue
			}
			sum := registerSum{resource: r, part: c.Part}
			for _, m := range schema.ViewResourceColumns(schema.ViewMovements, meta.Balances, r.Column) {
				// A register of balances has signed sums: receipts and expenses.
				oneKind := c.Part == schema.PartReceipt || c.Part == schema.PartExpense
				if !meta.Balances || (m.Part != schema.PartValue && (!oneKind || m.Part == c.Part)) {
					sum.columns = append(sum.columns, m.Name)
				}
			}
			return sum, true
		}
	}
	return registerSum{}, false
}

// expression is the sum over the movements m.
func (s registerSum) expression(balances bool) string {
	if len(s.columns) == 2 && balances {
		return "SUM(m." + s.columns[0] + " - m." + s.columns[1] + ")"
	}
	return "SUM(m." + s.columns[0] + ")"
}

// drillDownMeta names the sums of ds whose movements the reader may see; nil
// when there are none.
func drillDownMeta(reg *metadata.Registry, ds *schema.Dataset) *reportcontract.ReportDrillDown {
	if ds.Movements == nil || reg == nil {
		return nil
	}
	def, ok := reg.Get(ds.Sources[0].Entity)
	if !ok || def.Register == nil {
		return nil
	}
	register := def.Register
	meta := &reportcontract.ReportDrillDown{Dimensions: []string{}}
	for _, f := range ds.Fields {
		if _, dimension := register.Dimension(f.Name); dimension {
			meta.Dimensions = append(meta.Dimensions, f.OutputName())
			continue
		}
		sum, ok := registerSumOf(register, ds, f.OutputName())
		if ok && !slices.ContainsFunc(sum.columns, func(column string) bool { return ds.Movements.FindField(column) == nil }) {
			meta.Columns = append(meta.Columns, f.OutputName())
		}
	}
	if len(meta.Columns) == 0 {
		return nil
	}
	return meta
}

// executorDrillDownMeta returns the readable drill-down metadata for a dataset
// backed by a DrillDownExecutor, or nil if none is registered or readable.
func (c *Compiler) executorDrillDownMeta(visible *schema.Dataset) *reportcontract.ReportDrillDown {
	if visible == nil || visible.ExecutorKey == "" {
		return nil
	}
	de, ok := c.executors[visible.ExecutorKey].(DrillDownExecutor)
	if !ok {
		return nil
	}
	spec := de.DrillDownSpec()
	if spec.Movements == nil {
		return nil
	}
	meta := &reportcontract.ReportDrillDown{Dimensions: []string{}}
	for _, col := range spec.Columns {
		if visible.FindField(col) != nil {
			meta.Columns = append(meta.Columns, col)
		}
	}
	for _, dim := range spec.Dimensions {
		if visible.FindField(dim) != nil {
			meta.Dimensions = append(meta.Dimensions, dim)
		}
	}
	if len(meta.Columns) == 0 {
		return nil
	}
	return meta
}

// bindDrillDownDataset prepares a DrillDownExecutor's Movements dataset:
// inherits parent permission/sources when omitted, checks physical typed-ref
// isolation, and binds allowed recorder ref types from the parent's registers.
func bindDrillDownDataset(reg *metadata.Registry, parent, mov *schema.Dataset) *schema.Dataset {
	bound := *mov
	bound.Fields = slices.Clone(mov.Fields)
	if bound.Permission == "" {
		bound.Permission = parent.Permission
	}
	if len(bound.Sources) == 0 {
		bound.Sources = slices.Clone(parent.Sources)
	}
	if reg == nil {
		return &bound
	}
	validatePhysicalFields(reg, &bound)
	names := map[string]string{}
	for _, def := range reg.List() {
		if def.Type == metadata.TypeDocument || def.Type == metadata.TypeCatalog {
			names[def.Key] = def.Name
		}
	}
	// Union of allowed recorder types across parent's register sources.
	var recorderRefs []string
	for _, src := range parent.Sources {
		if src.View == "" {
			continue
		}
		def, ok := reg.Get(src.Entity)
		if !ok || def.Register == nil {
			continue
		}
		for _, f := range def.Fields {
			if f.DBColumn == schema.ColumnRecorder {
				for _, ref := range f.AllowedRefTypes {
					if !slices.Contains(recorderRefs, ref) {
						recorderRefs = append(recorderRefs, ref)
					}
				}
			}
		}
	}
	for j, field := range bound.Fields {
		if field.Type != schema.TypeTypedRef {
			continue
		}
		var refs []string
		if field.Name == schema.ColumnRecorder && len(field.RefEntities) == 0 {
			refs = recorderRefs
		} else {
			refs = metadata.ResolveRefNames(bound.Key+"."+field.Name, field.RefEntities, names)
		}
		schema.BindRefTypes(&bound.Fields[j], refs)
	}
	return &bound
}

// DrillDown reads the movements behind a sum of a report (single row, group
// subtotal, or grand total). It first runs the report for the requested scope,
// so the reader's rights, the filters and the cell itself are those of the
// report. The movements are then read within the bounds the report sums them
// in, so their sum matches the cell.
func (c *Compiler) DrillDown(ctx context.Context, req DrillDownRequest) (*DrillDownResponse, error) {
	ctx, err := c.fieldOptions.Bind(ctx)
	if err != nil {
		return nil, err
	}
	ds, ok := c.datasets[req.Query.Dataset]
	if !ok {
		return nil, apperror.NewNotFound("dataset", req.Query.Dataset)
	}
	ds = withoutDisabled(ctx, ds)
	report := req.Query
	report.Limit, report.Offset = 0, 0
	if len(report.Select) == 0 {
		report.Select = c.defaultSelect(ctx, ds)
	}
	// Refuses what the report itself would, before anything else is told.
	if _, err := c.buildQuery(ctx, ds, report); err != nil {
		return nil, err
	}
	if len(report.GroupBy) > 0 {
		// A grouped query adds up rows of the report: its sums are not cells.
		return nil, apperror.NewValidation("У этого отчёта нет расшифровки")
	}
	if ds.ExecutorKey != "" {
		return c.drillDownExecutor(ctx, ds, report, req)
	}
	if ds.Movements == nil {
		return nil, apperror.NewValidation("У этого отчёта нет расшифровки")
	}
	def, ok := c.registry.Get(ds.Sources[0].Entity)
	if !ok || def.Register == nil {
		return nil, apperror.NewInternal(fmt.Errorf("report %s has no register", ds.Key))
	}
	register := def.Register
	sum, ok := registerSumOf(register, ds, req.Column)
	if !ok || !slices.Contains(report.Select, req.Column) {
		return nil, apperror.NewValidation("В отчёте нет такой суммы").WithDetail("field", req.Column)
	}
	selected, err := moneyProjectionFields(ds, report.Select)
	if err != nil {
		return nil, err
	}
	view, err := c.registerQuery(ctx, ds, report, selected, c.tenantLocation(ctx))
	if err != nil {
		return nil, err
	}

	var inReport, behind []filter.Item
	var pinnedDims []metadata.RegisterField
	if req.Aggregate {
		if err := ensureNoMeasureFilters(ds, report.AdvancedFilters); err != nil {
			return nil, err
		}
		inReport, behind, pinnedDims, err = aggregateRegisterRowFilters(ds, register, sum, req)
		if err != nil {
			return nil, err
		}
	} else {
		read := readDimensions(register, ds.Sources[0].View, view.Columns)
		pinnedDims = read
		inReport, behind, err = rowFilters(ds, read, req)
		if err != nil {
			return nil, err
		}
	}
	report.AdvancedFilters = slices.Concat(report.AdvancedFilters, inReport)
	cell, err := c.buildQuery(ctx, ds, report)
	if err != nil {
		return nil, err
	}

	movFilters := map[string]any{}
	movAdv := slices.Clone(behind)
	if req.Aggregate {
		copyMovementsFilters(ds.Movements, req.Query, movFilters, &movAdv)
	}
	from, to := sumBounds(ds.Sources[0].View, sum.part, view)
	for key, bound := range map[string]time.Time{schema.ParamFromDate: from, schema.ParamToDate: to} {
		if !bound.IsZero() {
			movFilters[key] = bound.Format(time.RFC3339Nano)
		}
	}
	// A movement without the resource is no part of its sum.
	amount := sum.resource.Column
	if len(sum.columns) == 1 {
		amount = sum.columns[0]
	}
	movAdv = append(movAdv, filter.Item{Field: amount, Operator: filter.NotEqual, Value: "0"})
	query := QueryRequest{
		Dataset:         ds.Key,
		Filters:         movFilters,
		Limit:           DrillDownPage,
		AdvancedFilters: movAdv,
		Select:          c.movementSelect(ctx, ds, register, pinnedDims, sum),
	}
	movements, err := c.buildQuery(ctx, ds.Movements, query)
	if err != nil {
		return nil, err
	}
	movements = movements.Column("base." + columnLineID).RemoveLimit()
	if sum.part == schema.PartOpening && view.From.IsZero() {
		// The view has no opening balance without a start.
		movements = movements.Where("FALSE")
	}
	page := squirrel.Select("*").FromSelect(movements, "m").Limit(DrillDownPage).Offset(uint64(max(req.Offset, 0))).PlaceholderFormat(squirrel.Dollar)
	if slices.Contains(query.Select, schema.ColumnPeriod) {
		page = page.OrderBy("m." + schema.ColumnPeriod + " DESC")
	}
	page = page.OrderBy("m." + columnLineID)
	totals := squirrel.Select("COUNT(*)", "COALESCE("+sum.expression(register.Balances)+", 0)", "COALESCE(SUM(hashtextextended(ROW(m.*)::text, 0)), 0)::text").
		FromSelect(movements, "m").PlaceholderFormat(squirrel.Dollar)

	response := &DrillDownResponse{}
	options := postgres.DefaultTxOptions()
	options.IsolationLevel, options.AccessMode = pgx.RepeatableRead, pgx.ReadOnly
	err = postgres.MustGetTxManager(ctx).RunInTransactionWithOptions(ctx, options, func(ctx context.Context) error {
		rows, err := c.run(ctx, ds, report, cell)
		if err != nil {
			return err
		}
		if (!req.Aggregate && len(rows.Items) != 1) || (req.Aggregate && len(rows.Items) == 0) {
			return apperror.NewConflict("Этой строки в отчёте больше нет. Сформируйте отчёт заново")
		}
		result, err := c.run(ctx, ds.Movements, query, page)
		if err != nil {
			return err
		}
		response.Items = result.Items
		for _, item := range response.Items {
			delete(item, columnLineID)
		}
		return c.readTotals(ctx, totals, sum.resource.Type == metadata.RegisterAmount, false, response)
	})
	if err != nil {
		return nil, err
	}
	response.Columns, err = c.movementColumns(ctx, ds.Movements, query.Select)
	return response, err
}

// drillDownExecutor executes drill-down for a dataset whose DatasetExecutor
// implements DrillDownExecutor, preserving full RBAC/RLS/FLS and snapshot
// consistency.
func (c *Compiler) drillDownExecutor(ctx context.Context, ds *schema.Dataset, report QueryRequest, req DrillDownRequest) (*DrillDownResponse, error) {
	de, ok := c.executors[ds.ExecutorKey].(DrillDownExecutor)
	if !ok {
		return nil, apperror.NewValidation("У этого отчёта нет расшифровки")
	}
	movDS, hasMov := c.drillDownDatasets[ds.Key]
	if !hasMov || movDS == nil {
		return nil, apperror.NewValidation("У этого отчёта нет расшифровки")
	}
	movDS = withoutDisabled(ctx, movDS)
	spec := de.DrillDownSpec()
	if !slices.Contains(spec.Columns, req.Column) || !slices.Contains(report.Select, req.Column) {
		return nil, apperror.NewValidation("В отчёте нет такой суммы").WithDetail("field", req.Column)
	}
	colField := ds.FindField(req.Column)
	if colField == nil {
		return nil, apperror.NewValidation("В отчёте нет такой суммы").WithDetail("field", req.Column)
	}
	if req.Aggregate {
		if err := ensureNoMeasureFilters(ds, report.AdvancedFilters); err != nil {
			return nil, err
		}
	}

	inReport, behind, rowPins, err := executorRowFilters(ds, spec, colField, report, req)
	if err != nil {
		return nil, err
	}
	report.AdvancedFilters = slices.Concat(report.AdvancedFilters, inReport)
	cell, err := c.buildQuery(ctx, ds, report)
	if err != nil {
		return nil, err
	}

	access, err := readpolicy.AuthorizeReport(ctx, c.reads, ds)
	if err != nil {
		return nil, err
	}
	plan, err := de.BuildDrillDownQuery(ctx, DrillDownQuery{
		Filters:   maps.Clone(report.Filters),
		Column:    req.Column,
		Row:       rowPins,
		Aggregate: req.Aggregate,
	}, access)
	if err != nil {
		return nil, fmt.Errorf("dataset drill-down executor %q: %w", ds.Key, err)
	}

	selectPaths := c.expandMovementSelect(ctx, movDS, plan.Select)
	selectPaths, err = moneyProjectionFields(movDS, selectPaths)
	if err != nil {
		return nil, err
	}
	if len(selectPaths) == 0 {
		return nil, apperror.NewValidation("В расшифровке нет доступных колонок")
	}

	location := sync.OnceValue(func() *time.Location { return c.tenantLocation(ctx) })
	builder := pgfilter.Builder{Zone: func() (string, error) { return location().String(), nil }}
	resolver := newResolver(c.registry, movDS)
	resolver.authorizeField = func(entity, field string) error { return c.reads.RequireFields(ctx, entity, field) }
	resolver.authorizeDatasetField = func(field *schema.Field) error {
		if len(field.Access) == 0 {
			return apperror.NewForbidden("report field policy is not registered")
		}
		return c.reads.RequireReportFields(ctx, field.Access)
	}
	grouping, err := newQueryGrouping(resolver, nil, selectPaths)
	if err != nil {
		return nil, err
	}
	selectExprs := make([]string, 0, len(selectPaths)+1)
	for _, path := range selectPaths {
		expr, err := grouping.expression(path, true)
		if err != nil {
			return nil, reportPathError("invalid drill-down field", path, err)
		}
		selectExprs = append(selectExprs, expr)
	}
	selectExprs = append(selectExprs, "base."+columnLineID)

	movFilters := map[string]any{}
	movAdv := slices.Clone(behind)
	if req.Aggregate {
		copyMovementsFilters(movDS, req.Query, movFilters, &movAdv)
	}

	qb := plan.Base.Columns(selectExprs...)
	if qb, err = c.applySimpleFilters(builder, qb, movDS, undeclared(ds, movFilters)); err != nil {
		return nil, err
	}
	if len(movAdv) > 0 {
		if qb, err = c.applyAdvancedFilters(ctx, builder, qb, resolver, movAdv); err != nil {
			return nil, err
		}
	}
	for _, join := range resolver.Joins() {
		on := fmt.Sprintf("LEFT JOIN %s AS %s ON %s.%s = %s.id", join.Table, join.Alias, join.ParentAlias, join.JoinKey, join.Alias)
		if join.Entity == "" {
			qb = qb.JoinClause(on)
			continue
		}
		if def, ok := c.registry.Get(join.Entity); ok && def.Keyless {
			return nil, apperror.NewForbidden("a register is no reference target")
		}
		predicate, err := readpolicy.SQLConstraints(ctx, c.reads, join.Entity, join.Alias)
		if err != nil {
			return nil, err
		}
		qb = qb.JoinClause(squirrel.Expr(on+" AND ?", predicate))
	}

	page := squirrel.Select("*").FromSelect(qb, "m").Limit(DrillDownPage).Offset(uint64(max(req.Offset, 0))).PlaceholderFormat(squirrel.Dollar)
	if slices.Contains(selectPaths, schema.ColumnPeriod) {
		page = page.OrderBy("m." + schema.ColumnPeriod + " DESC")
	}
	page = page.OrderBy("m." + columnLineID)
	totals := squirrel.Select("COUNT(*)", "COALESCE("+plan.TotalExpr+", 0)", "COALESCE(SUM(hashtextextended(ROW(m.*)::text, 0)), 0)::text").
		FromSelect(qb, "m").PlaceholderFormat(squirrel.Dollar)

	movReq := QueryRequest{Dataset: movDS.Key, Select: selectPaths, Limit: DrillDownPage}
	response := &DrillDownResponse{}
	options := postgres.DefaultTxOptions()
	options.IsolationLevel, options.AccessMode = pgx.RepeatableRead, pgx.ReadOnly
	err = postgres.MustGetTxManager(ctx).RunInTransactionWithOptions(ctx, options, func(ctx context.Context) error {
		rows, err := c.run(ctx, ds, report, cell)
		if err != nil {
			return err
		}
		if (!req.Aggregate && len(rows.Items) != 1) || (req.Aggregate && len(rows.Items) == 0) {
			return apperror.NewConflict("Этой строки в отчёте больше нет. Сформируйте отчёт заново")
		}
		result, err := c.run(ctx, movDS, movReq, page)
		if err != nil {
			return err
		}
		response.Items = result.Items
		for _, item := range response.Items {
			delete(item, columnLineID)
		}
		return c.readTotals(ctx, totals, plan.TotalIsMoney, plan.TotalIsInteger, response)
	})
	if err != nil {
		return nil, err
	}
	response.Columns, err = c.movementColumns(ctx, movDS, selectPaths)
	return response, err
}

// expandMovementSelect expands ref fields in plan.Select to [field, field.presentation]
// when the reader may view the referenced entity's presentation.
func (c *Compiler) expandMovementSelect(ctx context.Context, movDS *schema.Dataset, fields []string) []string {
	out := make([]string, 0, len(fields)*2)
	seen := make(map[string]bool, len(fields)*2)
	add := func(p string) {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	for _, path := range fields {
		if strings.Contains(path, ".") {
			add(path)
			continue
		}
		f := movDS.FindField(path)
		if f == nil {
			continue
		}
		if f.Type == schema.TypeRef && f.RefEntity != "" && c.presentable(ctx, f.RefEntity) {
			_, presentation := refTarget(c.registry, f.RefEntity)
			add(f.OutputName())
			add(f.OutputName() + "." + presentation)
			continue
		}
		add(f.OutputName())
	}
	return out
}

// ensureNoMeasureFilters rejects aggregate drill-down when the report filters
// by a measure column, because per-row measure thresholds cannot be pushed down
// to individual register movements.
func ensureNoMeasureFilters(ds *schema.Dataset, items []filter.Item) error {
	for _, item := range items {
		root, _, _ := strings.Cut(strings.ReplaceAll(item.Field, "__", "."), ".")
		if f := ds.FindField(root); f != nil && f.Kind == schema.FieldMeasure {
			return apperror.NewValidation("Расшифровка итога недоступна при отборе по числовому показателю: откройте расшифровку конкретной строки").
				WithDetail("field", item.Field)
		}
	}
	return nil
}

// copyMovementsFilters propagates non-period dimension filters from the parent
// report query to the movements query for aggregate/total drill-down.
func copyMovementsFilters(movDS *schema.Dataset, query QueryRequest, dstFilters map[string]any, dstAdv *[]filter.Item) {
	periodKeys := map[string]bool{
		schema.ParamFromDate: true,
		schema.ParamToDate:   true,
		schema.ParamAsOfDate: true,
	}
	for key, val := range query.Filters {
		if periodKeys[key] {
			continue
		}
		if v := reflect.ValueOf(val); val != nil && (v.Kind() == reflect.Slice || v.Kind() == reflect.Array) && v.Len() == 0 {
			continue
		}
		if f := movDS.FindField(key); f != nil && f.Kind == schema.FieldDimension {
			dstFilters[key] = val
		}
	}
	for _, item := range query.AdvancedFilters {
		root, _, _ := strings.Cut(strings.ReplaceAll(item.Field, "__", "."), ".")
		if f := movDS.FindField(root); f != nil && f.Kind == schema.FieldDimension {
			*dstAdv = append(*dstAdv, item)
		}
	}
}

// aggregateRegisterRowFilters validates and builds row pins for subtotal /
// grand-total drill-down on a register report.
func aggregateRegisterRowFilters(
	ds *schema.Dataset,
	register *metadata.RegisterMeta,
	sum registerSum,
	req DrillDownRequest,
) (inReport, behind []filter.Item, pinned []metadata.RegisterField, err error) {
	keys := make([]string, 0, len(req.Row))
	for k := range req.Row {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	seen := map[string]bool{}
	for _, key := range keys {
		field := ds.FindField(key)
		if field == nil || field.FilterOnly {
			return nil, nil, nil, apperror.NewValidation("Недопустимое измерение расшифровки").WithDetail("field", key)
		}
		dim, ok := register.Dimension(field.Name)
		if !ok {
			return nil, nil, nil, apperror.NewValidation("Недопустимое измерение расшифровки").WithDetail("field", key)
		}
		item := filter.Item{Field: field.OutputName(), Operator: filter.Equal, Value: req.Row[key]}
		if req.Row[key] == nil {
			item.Operator = filter.IsNull
		}
		inReport = append(inReport, item)
		item.Field = dim.Column
		behind = append(behind, item)
		pinned = append(pinned, dim)
		seen[dim.Column] = true
	}
	// Monetary totals require a single currency so units are never mixed.
	if sum.resource.Currency != "" && !seen[sum.resource.Currency] {
		field := reportField(ds, sum.resource.Currency)
		if field == nil {
			return nil, nil, nil, apperror.NewInternal(fmt.Errorf("report %s has no currency field %s", ds.Key, sum.resource.Currency))
		}
		val, ok := filteredValue(req.Query, field.OutputName())
		if !ok {
			return nil, nil, nil, apperror.NewValidation(fmt.Sprintf("Укажите валюту («%s») для расшифровки суммы", field.Label)).WithDetail("field", field.OutputName())
		}
		behind = append(behind, filter.Item{Field: sum.resource.Currency, Operator: filter.Equal, Value: val})
		if dim, ok := register.Dimension(sum.resource.Currency); ok {
			pinned = append(pinned, dim)
		}
	}
	return inReport, behind, pinned, nil
}

// executorRowFilters builds row/aggregate filters for a DrillDownExecutor.
func executorRowFilters(
	ds *schema.Dataset,
	spec DrillDownSpec,
	colField *schema.Field,
	report QueryRequest,
	req DrillDownRequest,
) (inReport, behind []filter.Item, rowPins map[string]any, err error) {
	rowPins = map[string]any{}
	allowed := map[string]bool{}
	for _, dim := range spec.Dimensions {
		allowed[dim] = true
	}
	if colField.Money != nil && colField.Money.CurrencyID != "" {
		allowed[colField.Money.CurrencyID] = true
	}
	// Reject any unknown row key before constructing filters.
	for key := range req.Row {
		if !allowed[key] || ds.FindField(key) == nil {
			return nil, nil, nil, apperror.NewValidation("Недопустимое измерение расшифровки").WithDetail("field", key)
		}
	}

	required := []string{}
	if !req.Aggregate {
		selectedRoots := map[string]bool{}
		for _, p := range report.Select {
			root, _, _ := strings.Cut(strings.ReplaceAll(p, "__", "."), ".")
			selectedRoots[root] = true
		}
		for _, dim := range spec.Dimensions {
			f := ds.FindField(dim)
			if f == nil {
				continue
			}
			// Require every non-hidden dimension (or any explicitly selected dimension)
			// plus the currency dimension of a money column so the cell is unambiguous.
			isCurrency := colField.Money != nil && colField.Money.CurrencyID == dim
			if !f.Hidden || selectedRoots[dim] || isCurrency {
				required = append(required, dim)
			}
		}
	} else if colField.Money != nil && colField.Money.CurrencyID != "" {
		required = append(required, colField.Money.CurrencyID)
	}

	handled := map[string]bool{}
	for _, dim := range required {
		f := ds.FindField(dim)
		if f == nil {
			continue
		}
		handled[dim] = true
		value, shown := req.Row[dim]
		shown = shown && !f.FilterOnly
		if !shown {
			if value, shown = filteredValue(req.Query, dim); !shown {
				advice := "Добавьте в отчёт колонку «%s»: без неё эту строку не отличить от других"
				if req.Aggregate {
					advice = "Укажите «%s» для расшифровки итоговой суммы"
				}
				return nil, nil, nil, apperror.NewValidation(fmt.Sprintf(advice, f.Label)).WithDetail("field", dim)
			}
			behind = append(behind, filter.Item{Field: dim, Operator: filter.Equal, Value: value})
			rowPins[dim] = value
			continue
		}
		item := filter.Item{Field: dim, Operator: filter.Equal, Value: value}
		if value == nil {
			item.Operator = filter.IsNull
		}
		inReport = append(inReport, item)
		behind = append(behind, item)
		rowPins[dim] = value
	}

	// Add any extra pinned dimensions sent in req.Row (e.g., subtotal group keys).
	extraKeys := make([]string, 0, len(req.Row))
	for key := range req.Row {
		if !handled[key] {
			extraKeys = append(extraKeys, key)
		}
	}
	slices.Sort(extraKeys)
	for _, key := range extraKeys {
		value := req.Row[key]
		item := filter.Item{Field: key, Operator: filter.Equal, Value: value}
		if value == nil {
			item.Operator = filter.IsNull
		}
		inReport = append(inReport, item)
		behind = append(behind, item)
		rowPins[key] = value
	}
	return inReport, behind, rowPins, nil
}

// columnLineID identifies a movement in ViewMovements; a report never shows it.
const columnLineID = "line_id"

// sumBounds is the period [from, to) of the movements the part sums when the
// view is read for q.
func sumBounds(view schema.RegisterView, part schema.ResourcePart, q readpolicy.RegisterQuery) (from, to time.Time) {
	switch {
	case part == schema.PartOpening:
		return time.Time{}, q.From
	case part == schema.PartClosing || view == schema.ViewBalances:
		return time.Time{}, q.To
	}
	return q.From, q.To
}

// reportField is the field the report ds reads the view's column by.
func reportField(ds *schema.Dataset, column string) *schema.Field {
	i := slices.IndexFunc(ds.Fields, func(f schema.Field) bool { return f.Name == column })
	if i < 0 {
		return nil
	}
	return &ds.Fields[i]
}

// readDimensions are the dimensions the view groups its rows by when it reads
// columns: an amount and the units of a currency are read per currency.
func readDimensions(register *metadata.RegisterMeta, view schema.RegisterView, columns []string) []metadata.RegisterField {
	read := func(column string) bool { return slices.Contains(columns, column) }
	return slices.DeleteFunc(slices.Clone(register.Dimensions), func(d metadata.RegisterField) bool {
		code, decimals := schema.CurrencyUnitColumns(d.Column)
		units := d.Type == metadata.RegisterRef && (read(code) || read(decimals))
		return !read(d.Column) && !units && !slices.ContainsFunc(register.Resources, func(r metadata.RegisterField) bool {
			return r.Currency == d.Column && slices.ContainsFunc(schema.ViewResourceColumns(view, register.Balances, r.Column), func(c schema.ResourceColumn) bool { return read(c.Name) })
		})
	})
}

// rowFilters pin every dimension the report's rows are told apart by to its
// value in the row, or to the one value the report is filtered by. Without
// either the row is one of several that look the same. inReport finds the row
// in the report, behind its movements.
func rowFilters(ds *schema.Dataset, read []metadata.RegisterField, req DrillDownRequest) (inReport, behind []filter.Item, err error) {
	for _, d := range read {
		field := reportField(ds, d.Column)
		if field == nil {
			return nil, nil, apperror.NewInternal(fmt.Errorf("report %s has no field %s", ds.Key, d.Column))
		}
		item := filter.Item{Field: field.OutputName(), Operator: filter.Equal}
		value, shown := req.Row[item.Field]
		// A field that only filters the report is in none of its rows.
		shown = shown && !field.FilterOnly
		if !shown {
			if value, shown = filteredValue(req.Query, item.Field); !shown {
				advice := "Добавьте в отчёт колонку «%s»: без неё эту строку не отличить от других"
				if field.FilterOnly {
					advice = "Отберите отчёт по одному значению поля «%s»: сейчас эту строку не отличить от других"
				}
				return nil, nil, apperror.NewValidation(fmt.Sprintf(advice, field.Label)).WithDetail("field", item.Field)
			}
			behind = append(behind, filter.Item{Field: d.Column, Operator: filter.Equal, Value: value})
			continue
		}
		if item.Value = value; value == nil {
			item.Operator = filter.IsNull
		}
		inReport = append(inReport, item)
		item.Field = d.Column
		behind = append(behind, item)
	}
	return inReport, behind, nil
}

// filteredValue is the one value the report is filtered by in the field key.
func filteredValue(query QueryRequest, key string) (any, bool) {
	one := func(value any) (any, bool) {
		if list, ok := value.([]any); ok {
			if len(list) != 1 {
				return nil, false
			}
			return list[0], true
		}
		return value, value != nil
	}
	for _, f := range query.AdvancedFilters {
		if f.Field == key && (f.Operator == filter.Equal || f.Operator == filter.InList) {
			if value, ok := one(f.Value); ok {
				return value, true
			}
		}
	}
	return one(query.Filters[key])
}

// movementSelect is what a movement shows: when and what wrote it, the
// dimensions the report folded, if the report offers them to the reader, with
// the identity of each reference, the attributes of the movement, which no
// sum shows, and its part of the sum.
func (c *Compiler) movementSelect(ctx context.Context, ds *schema.Dataset, register *metadata.RegisterMeta, read []metadata.RegisterField, sum registerSum) []string {
	var paths []string
	offered := c.readableDataset(ctx, ds).Fields
	for _, path := range c.defaultSelect(ctx, ds.Movements) {
		root, _, reference := strings.Cut(path, ".")
		field := ds.Movements.FindField(root)
		if field.Kind != schema.FieldDimension || root == schema.ColumnRecordType {
			continue
		}
		attribute := slices.ContainsFunc(register.Attributes, func(a metadata.RegisterField) bool { return a.Column == root })
		if root != schema.ColumnPeriod && root != schema.ColumnRecorder && !attribute {
			if !slices.ContainsFunc(offered, func(f schema.Field) bool { return f.Name == root && !f.Hidden && !f.FilterOnly }) ||
				slices.ContainsFunc(read, func(d metadata.RegisterField) bool { return d.Column == root }) {
				continue
			}
		}
		if reference {
			paths = append(paths, root)
		}
		paths = append(paths, path)
	}
	return append(paths, sum.columns...)
}

// movementColumns describe the selected paths, in their order.
func (c *Compiler) movementColumns(ctx context.Context, ds *schema.Dataset, selected []string) ([]reportcontract.ReportColumn, error) {
	meta, err := c.readableMeta(ctx, ds)
	if err != nil {
		return nil, err
	}
	columns := []reportcontract.ReportColumn{}
	for _, path := range selected {
		key := strings.ReplaceAll(path, ".", "__")
		if i := slices.IndexFunc(meta.Columns, func(column reportcontract.ReportColumn) bool { return column.Key == key }); i >= 0 {
			columns = append(columns, meta.Columns[i])
		}
	}
	return columns, nil
}

func (c *Compiler) readTotals(ctx context.Context, qb squirrel.SelectBuilder, isMoney, isInteger bool, response *DrillDownResponse) error {
	query, args, err := qb.ToSql()
	if err != nil {
		return apperror.NewInternal(fmt.Errorf("build drill-down totals: %w", err))
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, query, args...)
	if err != nil {
		return apperror.NewInternal(fmt.Errorf("read drill-down totals: %w", err))
	}
	values, err := pgx.CollectExactlyOneRow(rows, func(row pgx.CollectableRow) ([]any, error) { return row.Values() })
	if err != nil {
		return apperror.NewInternal(fmt.Errorf("read drill-down totals: %w", err))
	}
	count, _ := values[0].(int64)
	response.TotalItems = int(count)
	response.Version, _ = values[2].(string)
	normalize := normalizeQuantity
	switch {
	case isMoney:
		normalize = normalizeMoney
	case isInteger:
		normalize = normalizeInteger
	}
	if response.Total, err = normalize(values[1]); err != nil {
		return apperror.NewInternal(fmt.Errorf("drill-down total: %w", err))
	}
	return nil
}

func normalizeInteger(value any) (string, error) {
	if value == nil {
		return "0", nil
	}
	if s, err := normalizeMoney(value); err == nil {
		return s, nil
	}
	return fmt.Sprint(value), nil
}
