package compiler

import (
	"context"
	"slices"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"

	reportcontract "github.com/alex-bogatiuk/metapus/internal/domain/reports/contract"
	"github.com/alex-bogatiuk/metapus/internal/domain/reports/schema"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// DatasetToMeta converts a schema.Dataset into a reportcontract.ReportMeta
// suitable for the frontend. Also builds the AvailableFields tree
// via Auto-Discovery from the metadata registry.
//
// This is the bridge between the new declarative Dataset definitions
// and the existing frontend contract (useReportPage.ts reads ReportMeta).
func DatasetToMeta(ds *schema.Dataset, reg *metadata.Registry) reportcontract.ReportMeta {
	meta := reportcontract.ReportMeta{
		Key:           ds.Key,
		Name:          ds.Name,
		Description:   ds.Description,
		ExportFormats: ds.GetExportFormats(),
	}

	// Build columns from fields
	columns := make([]reportcontract.ReportColumn, 0, len(ds.Fields))
	for _, f := range ds.Fields {
		if f.FilterOnly {
			continue
		}

		key := f.OutputName()
		colType := fieldTypeToColumnType(f.Type)
		var refIdKey, refRoute, refCategory string

		// For ref fields, the default SELECT dereferences to the target's
		// presentation (a catalog's name, a document's number), producing
		// SQL alias "merchant_id__name". Match the column key to that.
		if f.Type == schema.TypeRef && f.RefEntity != "" {
			refIdKey = f.OutputName() // raw UUID column
			category, presentation := refTarget(reg, f.RefEntity)
			refCategory = category
			key = f.OutputName() + "__" + presentation
			colType = "reference" // keep as reference so frontend knows it's navigable

			// Resolve route prefix for navigation
			if target, ok := referencedEntity(reg, f.RefEntity); ok {
				refRoute = target.RoutePrefix
			}
		}

		col := reportcontract.ReportColumn{
			AllowedRefTypes: reg.RefOptions(schema.RefTypes(&f)),
			Key:             key,
			Money:           f.Money,
			Label:           f.Label,
			Type:            colType,
			Sortable:        f.Sortable,
			DefaultHidden:   f.Hidden,
			RefIdKey:        refIdKey,
			RefRoute:        refRoute,
			RefCategory:     refCategory,
		}
		if f.Type == schema.TypeQuantity || f.Type == schema.TypeMoney || f.Type == schema.TypeNumber {
			col.Align = "right"
		}
		columns = append(columns, col)
	}
	meta.Columns = columns

	// Build filters from dataset-level FilterDefs
	filters := make([]reportcontract.ReportFilter, 0, len(ds.Filters))
	for _, fd := range ds.Filters {
		filters = append(filters, reportcontract.ReportFilter{
			Key:      fd.Key,
			Type:     string(fd.Type),
			Label:    fd.Label,
			Required: fd.Required,
			Ref:      fd.Ref,
			Multi:    fd.Multi,
			Default:  fd.Default,
		})
	}
	// Also add Ref-typed dimension fields as reference filters
	for _, f := range ds.Fields {
		if f.Kind == schema.FieldDimension && f.Type == schema.TypeRef && f.RefEntity != "" {
			filters = append(filters, reportcontract.ReportFilter{
				Key:   f.OutputName(),
				Type:  "reference",
				Label: f.Label,
				Ref:   f.RefEntity,
				Multi: true,
			})
		}
	}
	meta.Filters = filters

	// Build groupBy from dimension fields
	groupBy := make([]reportcontract.ReportGroupBy, 0)
	for _, f := range ds.Fields {
		if f.Kind == schema.FieldDimension && !f.FilterOnly {
			isDefault := slices.Contains(ds.DefaultGroupBy, f.OutputName())
			groupBy = append(groupBy, reportcontract.ReportGroupBy{
				Key:           f.OutputName(),
				Label:         f.Label,
				DefaultActive: isDefault,
			})
		}
	}
	meta.GroupBy = groupBy

	// Build totals from measure fields
	totals := make([]reportcontract.ReportTotal, 0)
	for _, f := range ds.Fields {
		if f.Kind == schema.FieldMeasure && f.Agg != "" {
			totals = append(totals, reportcontract.ReportTotal{
				Column: f.OutputName(),
				Money:  f.Money,
				Func:   string(f.Agg),
			})
		}
	}
	meta.Totals = totals

	// Default sort
	if ds.DefaultSort != nil {
		meta.DefaultSort = &reportcontract.ReportSort{
			Column:    ds.DefaultSort.Column,
			Direction: ds.DefaultSort.Direction,
		}
	}

	// Auto-Discovery: build field tree
	meta.AvailableFields = BuildFieldTree(ds, reg)
	meta.DrillDown = drillDownMeta(reg, ds)

	return meta
}

// fieldTypeToColumnType maps schema.FieldType → reportcontract.ReportColumn.Type.
func fieldTypeToColumnType(ft schema.FieldType) string {
	switch ft {
	case schema.TypeTypedRef:
		return "typed_ref"
	case schema.TypeQuantity:
		return "quantity"
	case schema.TypeMoney:
		return "money"
	case schema.TypeDate, schema.TypeDatetime:
		return "date"
	case schema.TypeBoolean:
		return "boolean"
	case schema.TypeRef:
		return "reference"
	default:
		return "string"
	}
}

func (c *Compiler) DatasetMeta(key string) reportcontract.ReportMeta {
	ds := c.datasets[key]
	meta := DatasetToMeta(ds, c.registry)
	if meta.DrillDown == nil && ds != nil {
		meta.DrillDown = c.executorDrillDownMeta(ds)
	}
	return meta
}

// ReadableMeta is the metadata of the dataset key as the reader may use it:
// fields, parameters, groupings and totals whose field policy the reader's
// profile hides are left out, so the default report asks for none of them.
// A request naming a hidden field is still refused when it runs.
func (c *Compiler) ReadableMeta(ctx context.Context, key string) (reportcontract.ReportMeta, error) {
	ctx, err := c.fieldOptions.Bind(ctx)
	if err != nil {
		return reportcontract.ReportMeta{}, err
	}
	ds, ok := c.datasets[key]
	if !ok {
		return reportcontract.ReportMeta{}, apperror.NewNotFound("report", key)
	}
	return c.readableMeta(ctx, withoutDisabled(ctx, ds))
}

func (c *Compiler) readableMeta(ctx context.Context, ds *schema.Dataset) (reportcontract.ReportMeta, error) {
	if c.reads == nil {
		return DatasetToMeta(ds, c.registry), nil
	}
	// The metadata describes a report its reader may run: its right and the
	// rights of every source, a register's included.
	if err := c.reads.RequireReport(ctx, ds); err != nil {
		return reportcontract.ReportMeta{}, err
	}
	for _, source := range ds.Sources {
		if _, err := c.reads.Require(ctx, source.Entity); err != nil {
			return reportcontract.ReportMeta{}, err
		}
	}
	visible := c.readableDataset(ctx, ds)
	meta := DatasetToMeta(visible, c.registry.VisibleFields(c.hiddenFields(ctx)))
	if meta.DrillDown == nil {
		meta.DrillDown = c.executorDrillDownMeta(visible)
	}
	// A reference whose presentation the reader may not see is shown by its ID.
	for i, column := range meta.Columns {
		if column.RefIdKey == "" || column.Key == column.RefIdKey {
			continue
		}
		if field := ds.FindField(column.RefIdKey); field != nil && !c.presentable(ctx, field.RefEntity) {
			meta.Columns[i].Key = column.RefIdKey
		}
	}
	return meta, nil
}

// hiddenFields tells the fields behind the references of a dataset that a
// report refuses its reader: switched off, hidden by the profile or of an
// object the reader has no right to read.
func (c *Compiler) hiddenFields(ctx context.Context) func(key, part, name string) bool {
	disabled, refused := options.HiddenFields(ctx), map[[2]string]bool{}
	return func(key, part, name string) bool {
		if disabled != nil && disabled(key, part, name) {
			return true
		}
		hidden, known := refused[[2]string{key, name}]
		if !known {
			def, _ := c.registry.ByKey(key)
			field, ok := metadata.NamedField(def.Fields, name)
			hidden = ok && c.reads.RequireFields(ctx, key, field.PolicyKey) != nil
			refused[[2]string{key, name}] = hidden
		}
		return hidden
	}
}

// readableDataset is the dataset as the reader may use it: the fields and
// parameters whose policies it passes (a monetary field with every source
// of its units) and the default sort over a field it keeps.
func (c *Compiler) readableDataset(ctx context.Context, ds *schema.Dataset) *schema.Dataset {
	if c.reads == nil {
		return ds
	}
	// A field without a policy cannot be queried, so it is not offered.
	readable := func(access []schema.FieldAccess) bool {
		return len(access) > 0 && c.reads.RequireReportFields(ctx, access) == nil
	}
	visible := *ds
	visible.Fields = nil
	kept := map[string]bool{}
	for _, field := range ds.Fields {
		if readable(field.Access) {
			visible.Fields = append(visible.Fields, field)
			kept[field.OutputName()] = true
		}
	}
	visible.Fields = slices.DeleteFunc(visible.Fields, func(f schema.Field) bool {
		return f.Money != nil && (!kept[f.Money.CurrencyID] || !kept[f.Money.CurrencyCode] || !kept[f.Money.DecimalPlaces])
	})
	visible.Filters = nil
	for _, param := range ds.Filters {
		if readable(param.Access) {
			visible.Filters = append(visible.Filters, param)
		}
	}
	if ds.Movements != nil {
		visible.Movements = c.readableDataset(ctx, ds.Movements)
	}
	if visible.DefaultSort != nil && visible.FindField(visible.DefaultSort.Column) == nil {
		visible.DefaultSort = nil
	}
	return &visible
}

// presentable reports whether the reader may read the presentation of the
// entity a reference names: a catalog's name, a document's number.
func (c *Compiler) presentable(ctx context.Context, refEntity string) bool {
	if c.reads == nil || c.registry == nil {
		return true
	}
	def, ok := referencedEntity(c.registry, refEntity)
	if !ok {
		return false
	}
	_, presentation := refTarget(c.registry, refEntity)
	return c.reads.RequireFields(ctx, def.Key, presentation) == nil
}

// defaultSelect is what a request that selects nothing reads: every
// visible field the reader may use, a reference by its presentation when
// the reader may read it and by its ID otherwise.
func (c *Compiler) defaultSelect(ctx context.Context, ds *schema.Dataset) []string {
	visible := c.readableDataset(ctx, ds)
	result := make([]string, 0, len(visible.Fields))
	for _, f := range visible.Fields {
		if f.Hidden || f.FilterOnly {
			continue
		}
		if f.Type == schema.TypeRef && f.RefEntity != "" && c.presentable(ctx, f.RefEntity) {
			_, presentation := refTarget(c.registry, f.RefEntity)
			result = append(result, f.OutputName()+"."+presentation)
			continue
		}
		result = append(result, f.OutputName())
	}
	return result
}
