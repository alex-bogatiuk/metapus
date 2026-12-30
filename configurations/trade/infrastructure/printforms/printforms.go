// Package printforms fills the print forms of the trade documents: the goods
// issue, the customer and the supplier order and the warehouse documents. A form shows what its reader may read: the
// document's fields by the read policy, referenced entities through readaccess.
package printforms

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	state "github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/work_order_state"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/customer_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/goods_issue"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/supplier_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/vat"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing/render"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

const (
	hidden = "скрыто"
	notSet = "—"
)

// GoodsIssueForm is the goods issue's printed form.
var GoodsIssueForm = printing.PrintFormDef{
	Name: "standard", Label: "Расходная накладная", Template: printing.TableTemplate, PaperSize: "A4", Category: printing.CategoryStandard,
}

// CustomerOrderForm is the customer order's printed form.
var CustomerOrderForm = printing.PrintFormDef{
	Name: "standard", Label: "Заказ покупателя", Template: printing.TableTemplate, PaperSize: "A4", Category: printing.CategoryStandard,
}

// SupplierOrderForm is the supplier order as it is sent to the supplier.
var SupplierOrderForm = printing.PrintFormDef{
	Name: "standard", Label: "Заказ поставщику", Template: printing.TableTemplate, PaperSize: "A4", Category: printing.CategoryStandard,
}

// GoodsIssue fills the goods issue's form.
func GoodsIssue(ctx context.Context, doc *goods_issue.GoodsIssue, policy *security.FieldPolicy) (*printing.PrintData, error) {
	lines := make([]line, len(doc.Goods))
	for i, l := range doc.Goods {
		lines[i] = line{item: l.ItemID, characteristic: l.CharacteristicID, series: l.SeriesID, quantity: l.Quantity, price: l.Price, amount: l.Amount, rate: l.VATRateID, vat: l.VATAmount, total: l.Total}
	}
	return fill(ctx, policy, header{
		title: GoodsIssueForm.Label, number: doc.Number, date: doc.Date,
		organization: doc.OrganizationID, customer: &doc.CustomerID, payer: doc.PayerID,
		contract: doc.ContractID, warehouse: doc.WarehouseID, currency: doc.CurrencyID,
		mode: doc.VATMode, total: doc.TotalAmount, signatures: []string{"Отпустил", "Получил"},
	}, lines)
}

// CustomerOrder fills the customer order's form.
func CustomerOrder(ctx context.Context, doc *customer_order.CustomerOrder, policy *security.FieldPolicy) (*printing.PrintData, error) {
	if doc.WorkOrderID != nil {
		return nil, apperror.NewValidation("Заказ обеспечивает заказ-наряд и цен не содержит. Для покупателя распечатайте заказ-наряд")
	}
	lines := make([]line, len(doc.Goods))
	for i, l := range doc.Goods {
		lines[i] = line{item: l.ItemID, characteristic: l.CharacteristicID, series: l.SeriesID, quantity: l.Quantity, price: l.Price, amount: l.Amount, rate: l.VATRateID, vat: l.VATAmount, total: l.Total}
	}
	return fill(ctx, policy, header{
		title: CustomerOrderForm.Label, number: doc.Number, date: doc.Date,
		organization: doc.OrganizationID, customer: &doc.CustomerID, payer: doc.PayerID,
		contract: doc.ContractID, warehouse: doc.WarehouseID, currency: doc.CurrencyID,
		mode: doc.VATMode, total: doc.TotalAmount, signatures: []string{"Менеджер", "Покупатель"},
	}, lines)
}

// SupplierOrder fills the supplier order's form. Whom the goods are bought for
// is not the supplier's to know.
func SupplierOrder(ctx context.Context, doc *supplier_order.SupplierOrder, policy *security.FieldPolicy) (*printing.PrintData, error) {
	lines := make([]line, len(doc.Goods))
	for i, l := range doc.Goods {
		lines[i] = line{item: l.ItemID, characteristic: l.CharacteristicID, quantity: l.Quantity, price: l.UnitPrice(), unpriced: l.Price == nil, amount: l.Amount, rate: l.VATRateID, vat: l.VATAmount, total: l.Total}
	}
	return fill(ctx, policy, header{
		title: SupplierOrderForm.Label, number: doc.Number, date: doc.Date,
		organization: doc.OrganizationID, supplier: &doc.SupplierID, expected: doc.ExpectedDate,
		contract: doc.ContractID, warehouse: &doc.WarehouseID, currency: doc.CurrencyID,
		mode: doc.VATMode, total: doc.TotalAmount, signatures: []string{"Менеджер"},
	}, lines)
}

var WorkOrderForm = printing.PrintFormDef{Name: "standard", Label: "Заказ-наряд", Template: printing.TableTemplate, PaperSize: "A4", Category: printing.CategoryStandard}
var WorkActForm = printing.PrintFormDef{Name: "act", Label: "Акт выполненных работ", Template: printing.TableTemplate, PaperSize: "A4", Category: printing.CategoryStandard}

func WorkOrder(ctx context.Context, doc *work_order.WorkOrder, policy *security.FieldPolicy) (*printing.PrintData, error) {
	return workForm(ctx, doc, policy, WorkOrderForm.Label, []string{"Исполнитель", "Заказчик"})
}

func WorkAct(ctx context.Context, doc *work_order.WorkOrder, policy *security.FieldPolicy) (*printing.PrintData, error) {
	if !doc.IsPosted() || doc.Status != state.Completed && doc.Status != state.Closed {
		return nil, apperror.NewValidation("Проведите заказ-наряд и завершите работы для печати акта")
	}
	return workForm(ctx, doc, policy, WorkActForm.Label, []string{"Работы сдал", "Работы принял"})
}

func workForm(ctx context.Context, doc *work_order.WorkOrder, policy *security.FieldPolicy, title string, signatures []string) (*printing.PrintData, error) {
	lines := make([]line, 0, len(doc.Works)+len(doc.Goods))
	for _, l := range doc.Works {
		lines = append(lines, line{prefix: "Работа · ", item: l.ItemID, quantity: l.Quantity, price: l.Price, amount: l.Amount, rate: l.VATRateID, vat: l.VATAmount, total: l.Total})
	}
	for _, l := range doc.Goods {
		lines = append(lines, line{prefix: "Товар · ", item: l.ItemID, characteristic: l.CharacteristicID, series: l.SeriesID, quantity: l.Quantity, price: l.Price, amount: l.Amount, rate: l.VATRateID, vat: l.VATAmount, total: l.Total})
	}
	return fill(ctx, policy, header{workOrder: true, title: title, number: doc.Number, date: doc.Date, organization: doc.OrganizationID, customer: &doc.CustomerID, payer: doc.PayerID, contract: doc.ContractID, warehouse: doc.WarehouseID, currency: doc.CurrencyID, mode: doc.VATMode, total: doc.TotalAmount, signatures: signatures}, lines)
}

type header struct {
	workOrder                               bool
	title, number                           string
	date                                    time.Time
	organization, customer, payer, contract *id.ID
	supplier                                *id.ID // instead of the customer
	expected                                *types.Date
	warehouse                               *id.ID
	currency                                id.ID
	mode                                    vat.Mode
	total                                   types.MinorUnits
	signatures                              []string
	invoice                                 invoice // the one a return or a correction changes
	totalLabel                              string  // «Итого» when empty
}

type line struct {
	number         int  // the row's own when zero
	before         bool // what a correction changed: not part of the tax
	prefix         string
	item           id.ID
	characteristic *id.ID
	series         *id.ID
	quantity       types.Quantity
	price, amount  types.MinorUnits
	unpriced       bool
	rate           *id.ID
	vat, total     types.MinorUnits
}

func fill(ctx context.Context, policy *security.FieldPolicy, h header, lines []line) (*printing.PrintData, error) {
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return nil, apperror.NewForbidden("Печать недоступна: не удалось проверить права на чтение справочников")
	}
	visible := func(column string) bool { return policy == nil || policy.IsFieldAllowed(column) }
	lineVisible := func(column string) bool {
		return policy == nil || policy.IsTablePartFieldAllowed("goods", column) && (!h.workOrder || policy.IsTablePartFieldAllowed("works", column))
	}
	goodsOnlyVisible := func(column string) bool {
		return policy == nil || policy.IsTablePartFieldAllowed("goods", column)
	}
	showChar := goodsOnlyVisible("characteristic_id") && hasRef(lines, func(l line) *id.ID { return l.characteristic })
	showSeries := goodsOnlyVisible("series_id") && hasRef(lines, func(l line) *id.ID { return l.series })

	names, err := referenceNames(ctx, reads, visible, h, lines, lineVisible, showChar, showSeries)
	if err != nil {
		return nil, err
	}
	location, err := postgres.TenantLocation(ctx)
	if err != nil {
		return nil, err
	}
	units, err := postgres.CurrencyUnits(ctx, []id.ID{h.currency})
	if err != nil {
		return nil, err
	}
	unit, scaled := units[h.currency]
	scaled = scaled && visible("currency_id")
	money := func(allowed bool, v types.MinorUnits) string {
		switch {
		case !allowed:
			return hidden
		case !scaled:
			return strconv.FormatInt(v.MinorUnitsValue(), 10) + " мин. ед."
		default:
			return render.FormatMoney(v, unit.DecimalPlaces)
		}
	}

	subtitle := "№ " + text(visible("number"), h.number)
	if visible("date") && !h.date.IsZero() {
		subtitle += " от " + h.date.In(location).Format("02.01.2006")
	}
	ref := func(column string, ref *id.ID) string {
		if !visible(column) {
			return hidden
		}
		if ref == nil || id.IsNil(*ref) {
			return notSet
		}
		name, ok := names[*ref]
		if !ok {
			return hidden
		}
		return text(true, name)
	}
	party := printing.PrintHeaderField{Label: "Покупатель", Value: ref("customer_id", h.customer)}
	if h.supplier != nil {
		party = printing.PrintHeaderField{Label: "Поставщик", Value: ref("supplier_id", h.supplier)}
	}
	headerRows := [][]printing.PrintHeaderField{
		{{Label: "Организация", Value: ref("organization_id", h.organization)}, party},
		{{Label: "Склад", Value: ref("warehouse_id", h.warehouse)}, {Label: "Договор", Value: ref("contract_id", h.contract)}},
	}
	if h.payer != nil && !id.IsNil(*h.payer) {
		headerRows = append(headerRows, []printing.PrintHeaderField{{Label: "Плательщик", Value: ref("payer_id", h.payer)}})
	}
	if h.invoice.id != nil {
		headerRows = append(headerRows, []printing.PrintHeaderField{{Label: "По накладной", Value: ref(h.invoice.column, h.invoice.id)}})
	}
	if h.expected != nil {
		headerRows = append(headerRows, []printing.PrintHeaderField{{Label: "Ожидаемая дата", Value: text(visible("expected_date"), h.expected.Format("02.01.2006"))}})
	}

	// A document without VAT prints as one amount; the others also print the
	// rate, the tax and the total of each line.
	// The tax and the total tell the amount, so they are hidden with it.
	amounts := lineVisible("amount") && lineVisible("total")
	taxed := h.mode != vat.None && h.mode != "" || !visible("vat_mode")
	columns := []printing.PrintColumn{
		{Label: "№"}, {Label: "Номенклатура"},
	}
	if showChar {
		columns = append(columns, printing.PrintColumn{Label: "Характеристика"})
	}
	if showSeries {
		columns = append(columns, printing.PrintColumn{Label: "Серия (партия)"})
	}
	columns = append(columns, printing.PrintColumn{Label: "Количество", Number: true}, printing.PrintColumn{Label: "Цена", Number: true}, printing.PrintColumn{Label: "Сумма", Number: true})
	if taxed {
		columns = append(columns, printing.PrintColumn{Label: "Ставка НДС"}, printing.PrintColumn{Label: "НДС", Number: true}, printing.PrintColumn{Label: "Всего", Number: true})
	}
	rows := make([]printing.PrintTableRow, len(lines))
	var tax int64
	for i, l := range lines {
		item := hidden
		if lineVisible("item_id") {
			if name, ok := names[l.item]; ok {
				item = l.prefix + text(true, name)
			}
		}
		quantity := hidden
		if lineVisible("quantity") {
			quantity = formatQuantity(l.quantity)
		}
		unitPrice := money(lineVisible("price"), l.price)
		if l.unpriced && lineVisible("price") {
			unitPrice = notSet
		}
		number := i + 1
		if l.number > 0 {
			number = l.number
		}
		values := []string{strconv.Itoa(number), item}
		if showChar {
			values = append(values, refName(names, l.characteristic))
		}
		if showSeries {
			values = append(values, refName(names, l.series))
		}
		values = append(values, quantity, unitPrice, money(lineVisible("amount"), l.amount))
		if taxed {
			rate := hidden
			switch {
			case !lineVisible("vat_rate_id"):
			case l.rate == nil:
				rate = notSet
			default:
				if name, ok := names[*l.rate]; ok {
					rate = text(true, name)
				}
			}
			values = append(values, rate, money(amounts && lineVisible("vat_amount"), l.vat), money(amounts, l.total))
		}
		rows[i] = printing.PrintTableRow{Values: values}
		if l.before {
			tax -= l.vat.MinorUnitsValue()
		} else {
			tax += l.vat.MinorUnitsValue() // never more than the total
		}
	}
	sum := func(allowed bool, v types.MinorUnits) string {
		value := money(allowed, v)
		if allowed && scaled {
			value += " " + unit.Code
		}
		return value
	}
	totalLabel := "Итого"
	if h.totalLabel != "" {
		totalLabel = h.totalLabel
	}
	totals := []printing.PrintTotalLine{{Label: totalLabel, Value: sum(amounts && visible("total_amount"), h.total), Grand: true}}
	if taxed {
		totals = append(totals, printing.PrintTotalLine{Label: "В том числе НДС", Value: sum(amounts && lineVisible("vat_amount"), types.MinorUnits(tax))})
	}
	return &printing.PrintData{
		FormLabel: h.title,
		Table: &printing.PrintTable{
			Title: h.title, Subtitle: subtitle, HeaderRows: headerRows,
			Columns:        columns,
			Rows:           rows,
			Totals:         totals,
			SignatureBlock: printing.HorizontalSignatures(h.signatures...),
		},
	}, nil
}

// referenceNames reads the names of the entities the form shows, each table
// once, as the reader may: a reference they may not read stays without name.
func referenceNames(ctx context.Context, reads *readaccess.Service, visible func(string) bool, h header, lines []line, lineVisible func(string) bool, showChar, showSeries bool) (map[id.ID]string, error) {
	byTable := map[string][]id.ID{}
	add := func(table, column string, ref *id.ID) {
		if ref != nil && !id.IsNil(*ref) && visible(column) {
			byTable[table] = append(byTable[table], *ref)
		}
	}
	add("cat_organizations", "organization_id", h.organization)
	add("cat_counterparties", "customer_id", h.customer)
	add("cat_counterparties", "supplier_id", h.supplier)
	add("cat_counterparties", "payer_id", h.payer)
	add("cat_contracts", "contract_id", h.contract)
	add("cat_warehouses", "warehouse_id", h.warehouse)
	add(h.invoice.table, h.invoice.column, h.invoice.id)
	for _, l := range lines {
		if lineVisible("item_id") && !id.IsNil(l.item) {
			byTable["cat_items"] = append(byTable["cat_items"], l.item)
		}
		if showChar && l.characteristic != nil && !id.IsNil(*l.characteristic) {
			byTable["cat_item_characteristics"] = append(byTable["cat_item_characteristics"], *l.characteristic)
		}
		if showSeries && l.series != nil && !id.IsNil(*l.series) {
			byTable["cat_item_series"] = append(byTable["cat_item_series"], *l.series)
		}
		if lineVisible("vat_rate_id") && l.rate != nil {
			byTable["cat_vat_rates"] = append(byTable["cat_vat_rates"], *l.rate)
		}
	}
	return readNames(ctx, reads, byTable)
}

func hasRef(lines []line, pick func(line) *id.ID) bool {
	for _, l := range lines {
		if r := pick(l); r != nil && !id.IsNil(*r) {
			return true
		}
	}
	return false
}

func refName(names map[id.ID]string, ref *id.ID) string {
	if ref == nil || id.IsNil(*ref) {
		return notSet
	}
	if n, ok := names[*ref]; ok {
		return text(true, n)
	}
	return hidden
}

// readNames reads the names of the entities of each table that the reader may
// see; without the right to read a table its entities stay without names.
func readNames(ctx context.Context, reads *readaccess.Service, byTable map[string][]id.ID) (map[id.ID]string, error) {
	names := map[id.ID]string{}
	for table, ids := range byTable {
		rows, err := reads.ReadIDs(ctx, table, unique(ids))
		if err != nil {
			if apperror.GetHTTPStatus(err) == http.StatusForbidden {
				continue
			}
			return nil, err
		}
		for _, row := range rows {
			if name, ok := row.Fields["name"].(string); ok {
				names[row.ID] = name
			} else if number, ok := row.Fields["number"].(string); ok {
				names[row.ID] = number
			}
		}
	}
	return names, nil
}

func unique(ids []id.ID) []id.ID {
	seen := make(map[id.ID]bool, len(ids))
	out := ids[:0:0]
	for _, v := range ids {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

func text(allowed bool, value string) string {
	switch {
	case !allowed:
		return hidden
	case value == "":
		return notSet
	default:
		return value
	}
}

// formatQuantity writes a quantity without trailing zeros: 2, 1,5, 0,125.
func formatQuantity(q types.Quantity) string {
	s := q.String()
	if whole, fraction, ok := strings.Cut(s, "."); ok {
		fraction = strings.TrimRight(fraction, "0")
		if fraction == "" {
			return whole
		}
		return whole + "," + fraction
	}
	return s
}
