package content

import (
	"slices"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/inventory_cost"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/purchases"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/sales"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/stock_operations"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/work_in_progress"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/workshop_cost_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/reports/contract"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/reports/registerreport"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/reports/schema"
)

// costReport is a report of a period over work orders and the movements of the
// registers. Any cost in it can tell what the goods were bought for, so every
// row takes the right to all the registers.
func costReport(key, title string, registers ...registerreport.Register) *schema.Dataset {
	ds := &schema.Dataset{
		Key: key, ExecutorKey: key, Name: title, Permission: "report:" + key + ":read",
		Sources:        []schema.Source{{Key: "work_order", Entity: "work_order", Alias: "d"}},
		ImplicitAccess: workAccess("deletion_mark"),
		ExportFormats:  []string{"csv", "xlsx"},
	}
	for _, register := range registers {
		view := registerreport.Dataset(key, title, register, schema.ViewMovements)
		register := view.Sources[0].Entity
		ds.Sources = append(ds.Sources, schema.Source{Key: register, Entity: register, Alias: register, View: schema.ViewMovements})
		disclosed := map[string]int{}
		for _, field := range view.Fields {
			for _, access := range field.Access {
				at, known := disclosed[access.Entity]
				if !known {
					at = len(ds.ImplicitAccess)
					disclosed[access.Entity] = at
					ds.ImplicitAccess = append(ds.ImplicitAccess, schema.FieldAccess{Entity: access.Entity})
				}
				for _, name := range access.Fields {
					if fields := &ds.ImplicitAccess[at].Fields; !slices.Contains(*fields, name) {
						*fields = append(*fields, name)
					}
				}
			}
		}
		ds.Filters = view.Filters
	}
	ds.Fields = []schema.Field{workRef("work_order_id", "Заказ-наряд", "work_order", "id", "number")}
	return ds
}

// costFields are read under one policy: that of the register that keeps the
// quantities, or the cost, of the report.
type costFields struct{ register registerreport.Register }

func (c costFields) access(fields ...string) []schema.FieldAccess {
	return []schema.FieldAccess{{Entity: c.register.Schema().Key, Fields: fields}}
}

func (c costFields) dimension(name, label string, kind schema.FieldType, ref string) schema.Field {
	return schema.Field{Name: name, Label: label, Kind: schema.FieldDimension, Type: kind, RefEntity: ref, Sortable: true, Access: c.access(name)}
}

func (c costFields) quantity(name, label string) schema.Field {
	return schema.Field{Name: name, Label: label, Kind: schema.FieldMeasure, Type: schema.TypeQuantity, Agg: schema.AggSum, Sortable: true, Access: c.access("quantity")}
}

func (c costFields) amount(name, label string) schema.Field {
	return schema.Field{Name: name, Label: label, Kind: schema.FieldMeasure, Type: schema.TypeMoney, Agg: schema.AggSum, Sortable: true, Access: c.access("amount", "currency_id"),
		Money: &contract.MoneySources{CurrencyID: "currency_id", CurrencyCode: "currency", DecimalPlaces: "currency_decimal_places"}}
}

func (c costFields) status(label string, values ...schema.EnumValue) schema.Field {
	return schema.Field{Name: "status", Label: label, Kind: schema.FieldDimension, Type: schema.TypeEnum, EnumValues: values, Access: c.access("quantity", "amount", "period")}
}

func (c costFields) currency() []schema.Field {
	return []schema.Field{
		{Name: "currency_id", Label: "Валюта учёта", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "currency", Access: c.access("currency_id"), Hidden: true},
		{Name: "currency", Label: "Валюта", Kind: schema.FieldAttribute, Type: schema.TypeString, Access: c.access("currency_id"), Hidden: true},
		{Name: "currency_decimal_places", Label: "Точность валюты", Kind: schema.FieldDimension, Type: schema.TypeInteger, Access: c.access("currency_id"), Hidden: true},
	}
}

// workshopCostReport shows what the workshop has at the start and at the end of
// a period and what moved in between, in quantity and in cost
// (workshop_cost_repo.Balances).
func workshopCostReport() *schema.Dataset {
	ds := costReport(WorkshopCostReport, "Стоимость деталей в цехе", work_in_progress.Register, inventory_cost.Register, purchases.Register, stock_operations.Register)
	goods, cost := costFields{work_in_progress.Register}, costFields{inventory_cost.Register}
	ds.Fields = append(ds.Fields,
		goods.dimension("line_code", "Строка наряда", schema.TypeString, ""),
		goods.dimension("item_id", "Номенклатура", schema.TypeRef, "item"),
		schema.Field{
			Name: "characteristic_id", Label: "Характеристика", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "item_characteristic", Sortable: true,
			Access: []schema.FieldAccess{
				{Entity: work_in_progress.Register.Key(), Fields: []string{"characteristic_id"}},
				{Entity: inventory_cost.Register.Key(), Fields: []string{"characteristic_id"}},
				{Entity: purchases.Register.Key(), Fields: []string{"characteristic_id"}},
				{Entity: stock_operations.Register.Key(), Fields: []string{"characteristic_id"}},
			},
		},
		goods.dimension("warehouse_id", "Склад выдачи", schema.TypeRef, "warehouse"),
		goods.dimension("organization_id", "Организация", schema.TypeRef, "organization"),
		cost.status("Оценка", schema.EnumValue{Value: workshop_cost_repo.Final, Label: "Окончательная"},
			schema.EnumValue{Value: workshop_cost_repo.Preliminary, Label: "Предварительная"}, schema.EnumValue{Value: workshop_cost_repo.Unknown, Label: "Нет данных"}))
	for _, part := range []struct{ name, label string }{
		{"opening", "На начало"}, {"issue", "Выдано"}, {"return", "Возвращено"}, {"consumption", "Израсходовано"}, {"closing", "На конец"},
	} {
		ds.Fields = append(ds.Fields, goods.quantity(part.name+"_quantity", part.label+", кол-во"), cost.amount(part.name+"_cost", part.label+", сумма"))
	}
	ds.Fields = append(ds.Fields, cost.currency()...)
	return ds
}

// workshopReconciliationReport compares, by month and work order, what left the
// workshop with what the sales of the work order bear
// (workshop_cost_repo.Reconciliation).
func workshopReconciliationReport() *schema.Dataset {
	ds := costReport(WorkshopReconciliationReport, "Сверка цеха с продажами", work_in_progress.Register, inventory_cost.Register, sales.Register, stock_operations.Register)
	goods, cost := costFields{work_in_progress.Register}, costFields{inventory_cost.Register}
	month := goods.dimension("month", "Месяц", schema.TypeDate, "")
	month.Access = goods.access("period")
	ds.Fields = append([]schema.Field{month}, ds.Fields...)
	ds.Fields = append(ds.Fields,
		goods.dimension("organization_id", "Организация", schema.TypeRef, "organization"),
		cost.status("Сверка", schema.EnumValue{Value: workshop_cost_repo.Matches, Label: "Сходится"},
			schema.EnumValue{Value: workshop_cost_repo.Differs, Label: "Расхождение"}, schema.EnumValue{Value: workshop_cost_repo.NotCosted, Label: "Месяц не закрыт"}),
		goods.quantity("written_off", "Списано по наряду, кол-во"),
		goods.quantity("consumed", "Из цеха, кол-во"),
		goods.quantity("direct", "Прямо со склада, кол-во"),
		cost.amount("sales_cost", "Себестоимость в продажах"),
		cost.amount("consumed_cost", "Из цеха, сумма"),
		cost.amount("direct_cost", "Прямо со склада, сумма"),
		cost.amount("difference", "Расхождение"))
	ds.Fields = append(ds.Fields, cost.currency()...)
	ds.DefaultSort = &schema.SortDef{Column: "month", Direction: "desc"}
	return ds
}
