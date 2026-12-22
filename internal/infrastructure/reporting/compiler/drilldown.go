package compiler

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Masterminds/squirrel"
	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/domain/filter"
	reportcontract "github.com/alex-bogatiuk/metapus/internal/domain/reports/contract"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/readpolicy"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// DrillDownPage is how many movements one drill-down request returns.
const DrillDownPage = 200

// DrillDownRequest asks for the movements behind a sum of a register report.
type DrillDownRequest struct {
	// Query is the report as it was formed.
	Query QueryRequest `json:"query"`
	// Column is the key of the sum.
	Column string `json:"column"`
	// Row is the dimensions of the sum's row.
	Row    map[string]any `json:"row"`
	Offset int            `json:"offset,omitzero"`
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

// DrillDown reads the movements behind a sum of a register report. It first
// runs the report for the sum's row, so the reader's rights, the filters and
// the row itself are those of the report. The movements are then read within
// the bounds the view sums them in, so their sum is the cell.
func (c *Compiler) DrillDown(ctx context.Context, req DrillDownRequest) (*DrillDownResponse, error) {
	ctx, err := c.fieldOptions.Bind(ctx)
	if err != nil {
		return nil, err
	}
	ds, ok := c.datasets[req.Query.Dataset]
	if !ok {
		return nil, apperror.NewNotFound("dataset", req.Query.Dataset)
	}
	report := req.Query
	report.Limit, report.Offset = 0, 0
	if len(report.Select) == 0 {
		report.Select = c.defaultSelect(ctx, ds)
	}
	// Refuses what the report itself would, before anything else is told.
	if _, err := c.buildQuery(ctx, ds, report); err != nil {
		return nil, err
	}
	if ds.Movements == nil || len(report.GroupBy) > 0 {
		// A grouped query adds up rows of the report: its sums are not cells.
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
	read := readDimensions(register, ds.Sources[0].View, view.Columns)
	inReport, behind, err := rowFilters(ds, read, req)
	if err != nil {
		return nil, err
	}
	report.AdvancedFilters = slices.Concat(report.AdvancedFilters, inReport)
	cell, err := c.buildQuery(ctx, ds, report)
	if err != nil {
		return nil, err
	}

	query := QueryRequest{Dataset: ds.Key, Filters: map[string]any{}, Limit: DrillDownPage, AdvancedFilters: behind}
	from, to := sumBounds(ds.Sources[0].View, sum.part, view)
	for key, bound := range map[string]time.Time{schema.ParamFromDate: from, schema.ParamToDate: to} {
		if !bound.IsZero() {
			query.Filters[key] = bound.Format(time.RFC3339Nano)
		}
	}
	// A movement without the resource is no part of its sum.
	amount := sum.resource.Column
	if len(sum.columns) == 1 {
		amount = sum.columns[0]
	}
	query.AdvancedFilters = append(query.AdvancedFilters, filter.Item{Field: amount, Operator: filter.NotEqual, Value: "0"})
	query.Select = c.movementSelect(ctx, ds, register, read, sum)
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
		if len(rows.Items) != 1 {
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
		return c.readTotals(ctx, totals, sum, response)
	})
	if err != nil {
		return nil, err
	}
	response.Columns, err = c.movementColumns(ctx, ds.Movements, query.Select)
	return response, err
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

func (c *Compiler) readTotals(ctx context.Context, qb squirrel.SelectBuilder, sum registerSum, response *DrillDownResponse) error {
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
	if sum.resource.Type == metadata.RegisterAmount {
		normalize = normalizeMoney
	}
	if response.Total, err = normalize(values[1]); err != nil {
		return apperror.NewInternal(fmt.Errorf("drill-down total: %w", err))
	}
	return nil
}
