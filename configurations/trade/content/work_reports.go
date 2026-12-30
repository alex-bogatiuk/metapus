package content

import (
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_orders"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/work_in_progress"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/work_supply_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/reports/contract"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/reports/schema"
)

func workAccess(fields ...string) []schema.FieldAccess {
	return []schema.FieldAccess{{Entity: "work_order", Fields: fields}}
}

func workRef(name, label, target string, fields ...string) schema.Field {
	return schema.Field{Name: name, Label: label, Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: target, Access: workAccess(fields...), Sortable: true}
}

func workReport(key, title string) *schema.Dataset {
	return &schema.Dataset{
		Key: key, ExecutorKey: key, Name: title, Permission: "report:" + key + ":read",
		Sources:        []schema.Source{{Key: "work_order", Entity: "work_order", Alias: "d", Relations: []schema.SourceRelation{{Entity: "currency", Alias: "cur", Column: "currency_id", Required: true}}}},
		ImplicitAccess: []schema.FieldAccess{{Entity: "work_order", Fields: []string{"deletion_mark", "currency_id"}}, {Entity: "currency", Fields: []string{"iso_code", "decimal_places"}}},
		Fields: []schema.Field{
			workRef("work_order_id", "Заказ-наряд", "work_order", "id", "number"),
			{Name: "date", Label: "Дата наряда", Kind: schema.FieldDimension, Type: schema.TypeDate, Access: workAccess("date"), Sortable: true},
			workRef("organization_id", "Организация", "organization", "organization_id"),
			{Name: "currency_id", Label: "Валюта документа", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "currency", Access: workAccess("currency_id"), Hidden: true},
			{Name: "currency", Label: "Валюта", Kind: schema.FieldAttribute, Type: schema.TypeString, Access: workAccess("currency_id")},
			{Name: "currency_decimal_places", Label: "Точность валюты", Kind: schema.FieldDimension, Type: schema.TypeInteger, Access: workAccess("currency_id"), Hidden: true},
		},
		DefaultSort: &schema.SortDef{Column: "date", Direction: "desc"}, ExportFormats: []string{"csv", "xlsx"},
	}
}

func workAmount(name, label string, fields ...string) schema.Field {
	return schema.Field{Name: name, Label: label, Kind: schema.FieldMeasure, Type: schema.TypeMoney, Agg: schema.AggSum, Sortable: true, Access: workAccess(fields...),
		Money: &contract.MoneySources{CurrencyID: "currency_id", CurrencyCode: "currency", DecimalPlaces: "currency_decimal_places"}}
}

func workOrdersReport() *schema.Dataset {
	ds := workReport(WorkOrdersReport, "Реестр заказ-нарядов")
	ds.Sources = append(ds.Sources, schema.Source{Key: "customer_settlements", Entity: "customer_settlements", Alias: "customer_settlements", View: schema.ViewBalances})
	ds.ImplicitAccess = append(ds.ImplicitAccess, schema.FieldAccess{Entity: "customer_settlements", Fields: []string{"kind", "settlement_document", "amount", "organization_id", "counterparty_id", "contract_id", "currency_id"}})
	ds.Fields = append(ds.Fields,
		schema.Field{Name: "status", Label: "Этап", Kind: schema.FieldDimension, Type: schema.TypeString, Sortable: true, Access: workAccess("status")},
		schema.Field{Name: "posted", Label: "Проведён", Kind: schema.FieldDimension, Type: schema.TypeBoolean, Sortable: true, Access: workAccess("posted")},
		workRef("customer_id", "Покупатель", "counterparty", "customer_id"),
		workRef("payer_id", "Плательщик", "counterparty", "customer_id", "payer_id"),
		workRef("contract_id", "Договор", "contract", "contract_id"),
		workAmount("total_amount", "Сумма наряда", "total_amount"),
		workAmount("advance", "Остаток аванса", "total_amount"),
		workAmount("applied_advance", "Зачтено аванса", "applied_advance"),
		workAmount("paid", "Оплачено", "total_amount", "status"),
		workAmount("debt", "Долг", "total_amount"))
	return ds
}

func workOutputReport() *schema.Dataset {
	ds := workReport(WorkOutputReport, "Выработка исполнителей")
	ds.ImplicitAccess = append(ds.ImplicitAccess, workAccess("status", "posted", "works.work_code", "performers.work_code", "performers.share", "performers.line_no")...)
	ds.Fields = append(ds.Fields,
		schema.Field{Name: "closed_at", Label: "Дата закрытия", Kind: schema.FieldDimension, Type: schema.TypeDate, Sortable: true, Access: workAccess("closed_at")},
		workRef("employee_id", "Сотрудник", "employee", "performers.employee_id"),
		workRef("crew_id", "Бригада", "crew", "performers.crew_id"),
		workRef("item_id", "Работа", "item", "works.item_id"),
		schema.Field{Name: "work_code", Label: "Код работы", Kind: schema.FieldDimension, Type: schema.TypeInteger, Sortable: true, Access: workAccess("works.work_code")},
		schema.Field{Name: "share", Label: "Доля, %", Kind: schema.FieldDimension, Type: schema.TypeQuantity, Sortable: true, Access: workAccess("performers.share")},
		schema.Field{Name: "hours", Label: "Нормо-часы", Kind: schema.FieldMeasure, Type: schema.TypeQuantity, Agg: schema.AggSum, Sortable: true, Access: workAccess("works.time_norm", "works.quantity")},
		workAmount("output", "Сумма по доле", "works.total"))
	return ds
}

func pieceworkReport() *schema.Dataset {
	ds := workOutputReport()
	ds.Key, ds.ExecutorKey, ds.Name, ds.Permission = PieceworkReport, PieceworkReport, "Время и сдельные начисления", "report:"+PieceworkReport+":read"
	ds.ImplicitAccess = append(ds.ImplicitAccess, workAccess("performers.employee_id", "performers.crew_id", "works.item_id")...)
	hours := func(name, label string) schema.Field {
		return schema.Field{Name: name, Label: label, Kind: schema.FieldMeasure, Type: schema.TypeQuantity, Agg: schema.AggSum, Sortable: true, Access: workAccess("performers.share")}
	}
	ds.Fields = append(ds.Fields, hours("actual_hours", "Работа, ч"), hours("idle_hours", "Простой, ч"), hours("pause_hours", "Пауза, ч"), workAmount("accrued", "Начислено", "works.total"))
	return ds
}

// workOrderSupplyReport shows, now, how the goods and materials of work orders
// are supplied, line by line (work_supply_repo.Report).
func workOrderSupplyReport() *schema.Dataset {
	required := workAccess("goods.code", "goods.item_id", "goods.quantity", "materials.code", "materials.item_id", "materials.quantity", "status")
	inWorkshop := append([]schema.FieldAccess{
		{Entity: work_in_progress.Register.Key(), Fields: []string{"organization_id", "work_order_id", "line_code", "item_id", "characteristic_id", "series_id", "warehouse_id", "customer_order_id", "quantity"}},
	}, required...)
	ordered := append([]schema.FieldAccess{
		{Entity: "customer_order", Fields: []string{"work_order_id", "goods.code", "goods.work_order_line"}},
		{Entity: customer_orders.Register.Key(), Fields: []string{"organization_id", "customer_order_id", "order_line", "item_id", "characteristic_id", "quantity"}},
	}, required...)
	reserved := append([]schema.FieldAccess{
		{Entity: stock.Register.Key(), Fields: []string{"organization_id", "warehouse_id", "customer_order_id", "item_id", "characteristic_id", "series_id", "quantity"}},
	}, ordered...)
	placed := append([]schema.FieldAccess{
		{Entity: supplier_orders.Register.Key(), Fields: []string{"organization_id", "supplier_id", "warehouse_id", "supplier_order_id", "order_line", "customer_order_id", "item_id", "characteristic_id", "quantity"}},
	}, reserved...)
	characteristic := []schema.FieldAccess{
		{Entity: "work_order", Fields: []string{"goods.characteristic_id", "materials.characteristic_id"}},
		{Entity: customer_orders.Register.Key(), Fields: []string{"characteristic_id"}},
		{Entity: stock.Register.Key(), Fields: []string{"characteristic_id"}},
		{Entity: supplier_orders.Register.Key(), Fields: []string{"characteristic_id"}},
	}
	quantity := func(name, label string, access []schema.FieldAccess) schema.Field {
		return schema.Field{Name: name, Label: label, Kind: schema.FieldMeasure, Type: schema.TypeQuantity, Agg: schema.AggSum, Sortable: true, Access: access}
	}
	// Without the option of the workshop the report has neither its source nor
	// its column. With it the rest is computed from the workshop too, and
	// ImplicitAccess asks for that.
	return &schema.Dataset{
		Key: WorkOrderSupplyReport, ExecutorKey: WorkOrderSupplyReport, Name: "Обеспечение заказ-нарядов", Permission: "report:" + WorkOrderSupplyReport + ":read",
		Sources: []schema.Source{
			{Key: "work_order", Entity: "work_order", Alias: "d"},
			{Key: "customer_order", Entity: "customer_order", Alias: "o"},
			{Key: customer_orders.Register.Key(), Entity: customer_orders.Register.Key(), Alias: customer_orders.Register.Key(), View: schema.ViewBalances},
			{Key: stock.Register.Key(), Entity: stock.Register.Key(), Alias: stock.Register.Key(), View: schema.ViewBalances},
			{Key: supplier_orders.Register.Key(), Entity: supplier_orders.Register.Key(), Alias: supplier_orders.Register.Key(), View: schema.ViewBalances},
			{Key: work_in_progress.Register.Key(), Entity: work_in_progress.Register.Key(), Alias: work_in_progress.Register.Key(), View: schema.ViewBalances, Optional: true},
		},
		// Which rows there are depends on all of it.
		ImplicitAccess: append(workAccess("deletion_mark", "warehouse_id", "organization_id"),
			append(append(placed, inWorkshop[0]), schema.FieldAccess{Entity: "customer_order", Fields: []string{"deletion_mark", "posted", "status", "organization_id"}})...),
		Fields: []schema.Field{
			workRef("work_order_id", "Заказ-наряд", "work_order", "id", "number"),
			{Name: "date", Label: "Дата наряда", Kind: schema.FieldDimension, Type: schema.TypeDate, Access: workAccess("date"), Sortable: true, Hidden: true},
			{Name: "line_code", Label: "Код строки", Kind: schema.FieldDimension, Type: schema.TypeInteger, Access: required, Sortable: true},
			{Name: "work_code", Label: "Код работы", Kind: schema.FieldDimension, Type: schema.TypeInteger, Access: workAccess("materials.work_code"), Sortable: true},
			{Name: "item_id", Label: "Номенклатура", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "item", Access: required, Sortable: true},
			{Name: "characteristic_id", Label: "Характеристика", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "item_characteristic", Access: characteristic, Sortable: true},
			{Name: "customer_order_id", Label: "Обеспечивающий заказ", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "customer_order",
				Access: []schema.FieldAccess{{Entity: "customer_order", Fields: []string{"id", "number", "work_order_id"}}}, Sortable: true},
			{Name: "organization_id", Label: "Организация", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "organization", Access: workAccess("organization_id"), Sortable: true, Hidden: true},
			quantity(work_supply_repo.ColumnRequired, "Нужно", required),
			quantity(work_supply_repo.ColumnInWorkshop, "В цехе", inWorkshop),
			quantity(work_supply_repo.ColumnNotOrdered, "Не заказано", ordered),
			quantity(work_supply_repo.ColumnOrdered, "Ждёт заказ", ordered),
			quantity(work_supply_repo.ColumnReserved, "Зарезервировано", reserved),
			quantity(work_supply_repo.ColumnInWarehouse, "На складе наряда", reserved),
			quantity(work_supply_repo.ColumnPlaced, "Едет от поставщиков", placed),
			quantity(work_supply_repo.ColumnLacking, "Осталось закупить", placed),
		},
		DefaultSort: &schema.SortDef{Column: "date", Direction: "desc"}, ExportFormats: []string{"csv", "xlsx"},
	}
}
