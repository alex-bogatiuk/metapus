package printforms

import (
	"context"
	"strconv"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/stock_count"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/stock_transfer"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/stock_write_off"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/workshop_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/workshop_return"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

// StockTransferForm goes with the goods from one warehouse to another.
var StockTransferForm = printing.PrintFormDef{
	Name: "standard", Label: "Накладная на перемещение", Template: printing.TableTemplate, PaperSize: "A4", Category: printing.CategoryStandard,
}

// StockWriteOffForm is the write-off act.
var StockWriteOffForm = printing.PrintFormDef{
	Name: "standard", Label: "Акт списания товаров", Template: printing.TableTemplate, PaperSize: "A4", Category: printing.CategoryStandard,
}

// StockCountForm is the count sheet: what nobody has counted yet is empty, to
// be written in by hand.
var StockCountForm = printing.PrintFormDef{
	Name: "standard", Label: "Инвентаризационная опись", Template: printing.TableTemplate, PaperSize: "A4", Category: printing.CategoryStandard,
}

// WorkshopIssueForm goes with the goods to the workshop.
var WorkshopIssueForm = printing.PrintFormDef{
	Name: "standard", Label: "Накладная на выдачу в цех", Template: printing.TableTemplate, PaperSize: "A4", Category: printing.CategoryStandard,
}

// WorkshopReturnForm goes with the goods back to the warehouse.
var WorkshopReturnForm = printing.PrintFormDef{
	Name: "standard", Label: "Накладная на возврат из цеха", Template: printing.TableTemplate, PaperSize: "A4", Category: printing.CategoryStandard,
}

// StockTransfer fills the transfer's form. It has no prices: what the goods
// cost is known only when the month is closed.
func StockTransfer(ctx context.Context, doc *stock_transfer.StockTransfer, policy *security.FieldPolicy) (*printing.PrintData, error) {
	from, to, quantity := make([]*id.ID, len(doc.Goods)), make([]*id.ID, len(doc.Goods)), make([]*types.Quantity, len(doc.Goods))
	chars, series := make([]*id.ID, len(doc.Goods)), make([]*id.ID, len(doc.Goods))
	items := make([]id.ID, len(doc.Goods))
	for i, l := range doc.Goods {
		items[i], chars[i], series[i], from[i], to[i], quantity[i] = l.ItemID, l.CharacteristicID, l.SeriesID, l.FromBinID, l.ToBinID, &l.Quantity
	}
	return fillSheet(ctx, policy, sheet{
		title: StockTransferForm.Label, number: doc.Number, date: doc.Date,
		header: [][]sheetReference{
			{{"Организация", "organization_id", "cat_organizations", doc.OrganizationID}},
			{{"Склад-отправитель", "from_warehouse_id", "cat_warehouses", &doc.FromWarehouseID}, {"Склад-получатель", "to_warehouse_id", "cat_warehouses", &doc.ToWarehouseID}},
		},
		items:           items,
		characteristics: chars,
		series:          series,
		bins:            []sheetBins{{"Из ячейки", "from_bin_id", from}, {"В ячейку", "to_bin_id", to}},
		quantities:      []sheetQuantities{{"Количество", "quantity", quantity}},
		signatures:      []string{"Отпустил", "Получил"},
	})
}

// StockWriteOff fills the write-off's form.
func StockWriteOff(ctx context.Context, doc *stock_write_off.StockWriteOff, policy *security.FieldPolicy) (*printing.PrintData, error) {
	places, quantity := make([]*id.ID, len(doc.Goods)), make([]*types.Quantity, len(doc.Goods))
	chars, series := make([]*id.ID, len(doc.Goods)), make([]*id.ID, len(doc.Goods))
	items := make([]id.ID, len(doc.Goods))
	for i, l := range doc.Goods {
		items[i], chars[i], series[i], places[i], quantity[i] = l.ItemID, l.CharacteristicID, l.SeriesID, l.BinID, &l.Quantity
	}
	return fillSheet(ctx, policy, sheet{
		title: StockWriteOffForm.Label, number: doc.Number, date: doc.Date, reason: doc.Description,
		header: [][]sheetReference{
			{{"Организация", "organization_id", "cat_organizations", doc.OrganizationID}, {"Склад", "warehouse_id", "cat_warehouses", &doc.WarehouseID}},
		},
		items:           items,
		characteristics: chars,
		series:          series,
		bins:            []sheetBins{{"Ячейка", "bin_id", places}},
		quantities:      []sheetQuantities{{"Количество", "quantity", quantity}},
		signatures:      []string{"Материально ответственный", "Утвердил"},
	})
}

// WorkshopIssue fills the issue's form.
func WorkshopIssue(ctx context.Context, doc *workshop_issue.WorkshopIssue, policy *security.FieldPolicy) (*printing.PrintData, error) {
	places, quantity := make([]*id.ID, len(doc.Goods)), make([]*types.Quantity, len(doc.Goods))
	chars, series := make([]*id.ID, len(doc.Goods)), make([]*id.ID, len(doc.Goods))
	items := make([]id.ID, len(doc.Goods))
	for i, l := range doc.Goods {
		items[i], chars[i], series[i], places[i], quantity[i] = l.ItemID, l.CharacteristicID, l.SeriesID, l.BinID, &l.Quantity
	}
	return fillSheet(ctx, policy, sheet{
		title: WorkshopIssueForm.Label, number: doc.Number, date: doc.Date,
		header:          workshopHeader(doc.OrganizationID, doc.WorkOrderID, &doc.WarehouseID, sheetReference{"Получил", "recipient_id", "cat_employees", doc.RecipientID}),
		items:           items,
		characteristics: chars,
		series:          series,
		bins:            []sheetBins{{"Из ячейки", "bin_id", places}},
		quantities:      []sheetQuantities{{"Количество", "quantity", quantity}},
		signatures:      []string{"Отпустил", "Получил"},
	})
}

// WorkshopReturn fills the return's form.
func WorkshopReturn(ctx context.Context, doc *workshop_return.WorkshopReturn, policy *security.FieldPolicy) (*printing.PrintData, error) {
	places, quantity := make([]*id.ID, len(doc.Goods)), make([]*types.Quantity, len(doc.Goods))
	chars, series := make([]*id.ID, len(doc.Goods)), make([]*id.ID, len(doc.Goods))
	items := make([]id.ID, len(doc.Goods))
	for i, l := range doc.Goods {
		items[i], chars[i], series[i], places[i], quantity[i] = l.ItemID, l.CharacteristicID, l.SeriesID, l.BinID, &l.Quantity
	}
	return fillSheet(ctx, policy, sheet{
		title: WorkshopReturnForm.Label, number: doc.Number, date: doc.Date,
		header:          workshopHeader(doc.OrganizationID, doc.WorkOrderID, &doc.WarehouseID, sheetReference{"Сдал", "returned_by_id", "cat_employees", doc.ReturnedByID}),
		items:           items,
		characteristics: chars,
		series:          series,
		bins:            []sheetBins{{"В ячейку", "bin_id", places}},
		quantities:      []sheetQuantities{{"Количество", "quantity", quantity}},
		signatures:      []string{"Сдал", "Принял"},
	})
}

func workshopHeader(organization, workOrder, warehouse *id.ID, person sheetReference) [][]sheetReference {
	return [][]sheetReference{
		{{"Организация", "organization_id", "cat_organizations", organization}, person},
		{{"Заказ-наряд", "work_order_id", "doc_work_orders", workOrder}, {"Склад", "warehouse_id", "cat_warehouses", warehouse}},
	}
}

// StockCount fills the count sheet.
func StockCount(ctx context.Context, doc *stock_count.StockCount, policy *security.FieldPolicy) (*printing.PrintData, error) {
	places, items := make([]*id.ID, len(doc.Goods)), make([]id.ID, len(doc.Goods))
	chars, series := make([]*id.ID, len(doc.Goods)), make([]*id.ID, len(doc.Goods))
	book, actual, difference := make([]*types.Quantity, len(doc.Goods)), make([]*types.Quantity, len(doc.Goods)), make([]*types.Quantity, len(doc.Goods))
	for i, l := range doc.Goods {
		items[i], chars[i], series[i], places[i], book[i], actual[i], difference[i] = l.ItemID, l.CharacteristicID, l.SeriesID, l.BinID, &l.Book, l.Actual, l.Difference
	}
	return fillSheet(ctx, policy, sheet{
		title: StockCountForm.Label, number: doc.Number, date: doc.Date,
		header: [][]sheetReference{
			{{"Организация", "organization_id", "cat_organizations", doc.OrganizationID}, {"Склад", "warehouse_id", "cat_warehouses", &doc.WarehouseID}},
		},
		items:           items,
		characteristics: chars,
		series:          series,
		bins:            []sheetBins{{"Ячейка", "bin_id", places}},
		quantities:      []sheetQuantities{{"По учёту", "book", book}, {"Факт", "actual", actual}, {"Отклонение", "difference", difference}},
		signatures:      []string{"Считал", "Проверил"},
	})
}

// sheet is a warehouse document as it is printed: goods with quantities, and
// with their bins when a line names one.
type sheet struct {
	title, number, reason string
	date                  time.Time
	header                [][]sheetReference
	items                 []id.ID
	characteristics       []*id.ID
	series                []*id.ID
	bins                  []sheetBins
	quantities            []sheetQuantities
	signatures            []string
}

type sheetReference struct {
	label, column, table string
	ref                  *id.ID
}

// sheetBins and sheetQuantities are a column of the table, a value per line.
type sheetBins struct {
	label, column string
	refs          []*id.ID
}

type sheetQuantities struct {
	label, column string
	values        []*types.Quantity
}

func fillSheet(ctx context.Context, policy *security.FieldPolicy, s sheet) (*printing.PrintData, error) {
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return nil, apperror.NewForbidden("Печать недоступна: не удалось проверить права на чтение справочников")
	}
	visible := func(column string) bool { return policy == nil || policy.IsFieldAllowed(column) }
	lineVisible := func(column string) bool { return policy == nil || policy.IsTablePartFieldAllowed("goods", column) }

	byTable := map[string][]id.ID{}
	add := func(table string, allowed bool, ref *id.ID) {
		if allowed && ref != nil && !id.IsNil(*ref) {
			byTable[table] = append(byTable[table], *ref)
		}
	}
	for _, row := range s.header {
		for _, r := range row {
			add(r.table, visible(r.column), r.ref)
		}
	}
	for i := range s.items {
		add("cat_items", lineVisible("item_id"), &s.items[i])
	}
	showChar := lineVisible("characteristic_id") && hasAnyPtr(s.characteristics)
	if showChar {
		for _, ref := range s.characteristics {
			add("cat_item_characteristics", true, ref)
		}
	}
	showSeries := lineVisible("series_id") && hasAnyPtr(s.series)
	if showSeries {
		for _, ref := range s.series {
			add("cat_item_series", true, ref)
		}
	}
	var bins []sheetBins
	for _, column := range s.bins {
		named := false
		for _, ref := range column.refs {
			named = named || ref != nil
			add("cat_storage_bins", lineVisible(column.column), ref)
		}
		if named {
			bins = append(bins, column)
		}
	}
	names, err := readNames(ctx, reads, byTable)
	if err != nil {
		return nil, err
	}
	name := func(allowed bool, ref *id.ID) string {
		if !allowed {
			return hidden
		}
		if ref == nil || id.IsNil(*ref) {
			return notSet
		}
		if known, ok := names[*ref]; ok {
			return text(true, known)
		}
		return hidden
	}
	location, err := postgres.TenantLocation(ctx)
	if err != nil {
		return nil, err
	}
	subtitle := "№ " + text(visible("number"), s.number)
	if visible("date") && !s.date.IsZero() {
		subtitle += " от " + s.date.In(location).Format("02.01.2006")
	}
	var header [][]printing.PrintHeaderField
	for _, row := range s.header {
		fields := make([]printing.PrintHeaderField, len(row))
		for i, r := range row {
			fields[i] = printing.PrintHeaderField{Label: r.label, Value: name(visible(r.column), r.ref)}
		}
		header = append(header, fields)
	}
	if s.reason != "" {
		header = append(header, []printing.PrintHeaderField{{Label: "Причина", Value: text(visible("description"), s.reason)}})
	}

	columns := []printing.PrintColumn{{Label: "№"}, {Label: "Номенклатура"}}
	if showChar {
		columns = append(columns, printing.PrintColumn{Label: "Характеристика"})
	}
	if showSeries {
		columns = append(columns, printing.PrintColumn{Label: "Серия (партия)"})
	}
	for _, column := range bins {
		columns = append(columns, printing.PrintColumn{Label: column.label})
	}
	for _, column := range s.quantities {
		columns = append(columns, printing.PrintColumn{Label: column.label, Number: true})
	}
	rows := make([]printing.PrintTableRow, len(s.items))
	for i := range s.items {
		values := []string{strconv.Itoa(i + 1), name(lineVisible("item_id"), &s.items[i])}
		if showChar {
			values = append(values, name(true, s.characteristics[i]))
		}
		if showSeries {
			values = append(values, name(true, s.series[i]))
		}
		for _, column := range bins {
			values = append(values, name(lineVisible(column.column), column.refs[i]))
		}
		for _, column := range s.quantities {
			value := ""
			switch {
			case !lineVisible(column.column):
				value = hidden
			case column.values[i] != nil:
				value = formatQuantity(*column.values[i])
			}
			values = append(values, value)
		}
		rows[i] = printing.PrintTableRow{Values: values}
	}
	return &printing.PrintData{
		FormLabel: s.title,
		Table: &printing.PrintTable{
			Title: s.title, Subtitle: subtitle, HeaderRows: header, Columns: columns, Rows: rows,
			SignatureBlock: printing.HorizontalSignatures(s.signatures...),
		},
	}, nil
}

func hasAnyPtr(refs []*id.ID) bool {
	for _, r := range refs {
		if r != nil && !id.IsNil(*r) {
			return true
		}
	}
	return false
}
