package content

import (
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/customer_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/registers/supplier_settlements"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/settlements"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/reports/contract"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/reports/schema"
)

func customerDebtAgingReport() *schema.Dataset {
	return debtAgingReport(CustomerDebtAgingReport, "Возраст задолженности покупателей", false)
}

func supplierDebtAgingReport() *schema.Dataset {
	return debtAgingReport(SupplierDebtAgingReport, "Возраст задолженности поставщикам", true)
}

func debtAgingReport(key, title string, suppliers bool) *schema.Dataset {
	regKey := customer_settlements.Register.Key()
	partyLabel := "Плательщик"
	if suppliers {
		regKey = supplier_settlements.Register.Key()
		partyLabel = "Поставщик"
	}

	regAccess := func(fields ...string) []schema.FieldAccess {
		return []schema.FieldAccess{{Entity: regKey, Fields: fields}}
	}
	money := func(name, label string, hidden bool) schema.Field {
		return schema.Field{
			Name: name, Label: label, Kind: schema.FieldMeasure, Type: schema.TypeMoney, Agg: schema.AggSum,
			Sortable: true, Hidden: hidden, Access: regAccess("amount", "currency_id", "kind", "period"),
			Money: &contract.MoneySources{CurrencyID: "currency_id", CurrencyCode: "currency", DecimalPlaces: "currency_decimal_places"},
		}
	}

	sources := []schema.Source{
		{Key: regKey, Entity: regKey, Alias: regKey, View: schema.ViewMovements},
	}
	implicit := []schema.FieldAccess{
		{Entity: regKey, Fields: []string{"organization_id", "counterparty_id", "contract_id", "currency_id", "kind", "settlement_document", "amount", "period", "record_type", "recorder"}},
		{Entity: "currency", Fields: []string{"iso_code", "decimal_places"}},
	}

	var docFields []schema.Field
	if suppliers {
		sources = append(sources,
			schema.Source{Key: "goods_receipt", Entity: "goods_receipt", Alias: "gr"},
			schema.Source{Key: "supplier_order", Entity: "supplier_order", Alias: "so"},
		)
		implicit = append(implicit,
			schema.FieldAccess{Entity: "goods_receipt", Fields: []string{"id", "number", "date", "due_date", "deletion_mark"}},
			schema.FieldAccess{Entity: "supplier_order", Fields: []string{"id", "number", "date", "deletion_mark"}},
		)
		docFields = []schema.Field{
			{Name: "goods_receipt_id", Label: "Приходная накладная", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "goods_receipt", Sortable: true, Hidden: true,
				Access: []schema.FieldAccess{{Entity: regKey, Fields: []string{"settlement_document"}}, {Entity: "goods_receipt", Fields: []string{"id", "number"}}}},
			{Name: "supplier_order_id", Label: "Заказ поставщику", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "supplier_order", Sortable: true, Hidden: true,
				Access: []schema.FieldAccess{{Entity: regKey, Fields: []string{"settlement_document"}}, {Entity: "supplier_order", Fields: []string{"id", "number"}}}},
		}
	} else {
		sources = append(sources,
			schema.Source{Key: "goods_issue", Entity: "goods_issue", Alias: "gi"},
			schema.Source{Key: "customer_order", Entity: "customer_order", Alias: "co"},
			schema.Source{
				Key: "work_order", Entity: "work_order", Alias: "wo", Optional: true,
				Relations: []schema.SourceRelation{{Entity: "contract", Alias: "wo_ct", Column: "contract_id", Required: false}},
			},
		)
		implicit = append(implicit,
			schema.FieldAccess{Entity: "goods_issue", Fields: []string{"id", "number", "date", "due_date", "deletion_mark"}},
			schema.FieldAccess{Entity: "customer_order", Fields: []string{"id", "number", "date", "deletion_mark"}},
			schema.FieldAccess{Entity: "work_order", Fields: []string{"id", "number", "date", "contract_id", "deletion_mark"}},
		)
		docFields = []schema.Field{
			{Name: "goods_issue_id", Label: "Расходная накладная", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "goods_issue", Sortable: true, Hidden: true,
				Access: []schema.FieldAccess{{Entity: regKey, Fields: []string{"settlement_document"}}, {Entity: "goods_issue", Fields: []string{"id", "number"}}}},
			{Name: "work_order_id", Label: "Заказ-наряд", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "work_order", Sortable: true, Hidden: true,
				Access: []schema.FieldAccess{{Entity: regKey, Fields: []string{"settlement_document"}}, {Entity: "work_order", Fields: []string{"id", "number"}}, {Entity: "contract", Fields: []string{"payment_term_days"}}}},
			{Name: "customer_order_id", Label: "Заказ покупателя", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "customer_order", Sortable: true, Hidden: true,
				Access: []schema.FieldAccess{{Entity: regKey, Fields: []string{"settlement_document"}}, {Entity: "customer_order", Fields: []string{"id", "number"}}}},
		}
	}

	fields := []schema.Field{
		{Name: "organization_id", Label: "Организация", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "organization", Sortable: true, Access: regAccess("organization_id")},
		{Name: "counterparty_id", Label: partyLabel, Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "counterparty", Sortable: true, Access: regAccess("counterparty_id")},
		{Name: "contract_id", Label: "Договор", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "contract", Sortable: true, Access: regAccess("contract_id")},
		{Name: "settlement_document_label", Label: "Документ расчётов", Kind: schema.FieldDimension, Type: schema.TypeString, Sortable: true, Access: regAccess("settlement_document")},
	}
	fields = append(fields, docFields...)
	fields = append(fields,
		schema.Field{
			Name: "kind", Label: "Тип расчётов", Kind: schema.FieldDimension, Type: schema.TypeEnum, Sortable: true, Hidden: true,
			Access: regAccess("kind"),
			EnumValues: []schema.EnumValue{
				{Value: string(settlements.Debt), Label: "Долг"},
				{Value: string(settlements.Advance), Label: "Аванс"},
			},
		},
		schema.Field{Name: "document_date", Label: "Дата документа", Kind: schema.FieldDimension, Type: schema.TypeDate, Sortable: true, Access: regAccess("period")},
		schema.Field{Name: "due_date", Label: "Срок оплаты", Kind: schema.FieldDimension, Type: schema.TypeDate, Sortable: true, Access: regAccess("period")},
		schema.Field{Name: "age_days", Label: "Возраст, дн.", Kind: schema.FieldAttribute, Type: schema.TypeInteger, Sortable: true, Hidden: true, Access: regAccess("period")},
		schema.Field{Name: "overdue_days", Label: "Просрочка, дн.", Kind: schema.FieldAttribute, Type: schema.TypeInteger, Sortable: true, Access: regAccess("period")},
		schema.Field{Name: "aging_bucket", Label: "Интервал", Kind: schema.FieldDimension, Type: schema.TypeString, Sortable: true, Access: regAccess("period", "kind")},
		schema.Field{Name: "currency_id", Label: "Валюта расчётов", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "currency", Hidden: true, Access: regAccess("currency_id")},
		schema.Field{Name: "currency", Label: "Валюта", Kind: schema.FieldAttribute, Type: schema.TypeString, Access: regAccess("currency_id")},
		schema.Field{Name: "currency_decimal_places", Label: "Точность валюты", Kind: schema.FieldDimension, Type: schema.TypeInteger, Hidden: true, Access: regAccess("currency_id")},
		money("debt", "Долг", false),
		money("not_due_debt", "В срок", false),
		money("overdue_debt", "Просрочено", false),
		money("advance", "Аванс", true),
		money("balance", "Сальдо", true),
	)

	return &schema.Dataset{
		Key:            key,
		ExecutorKey:    key,
		Name:           title,
		Description:    "Остатки задолженности по документам и договорам с разбивкой по настраиваемым интервалам просрочки или возраста. Для таблицы по интервалам переключите вид на «Сводная таблица».",
		Permission:     "report:" + key + ":read",
		Sources:        sources,
		ImplicitAccess: implicit,
		Filters: []schema.FilterDef{
			{Key: schema.ParamAsOfDate, Label: "На дату", Type: schema.FilterDate, Access: regAccess("period")},
			{Key: "intervals", Label: "Интервалы (дн.)", Type: schema.FilterString, Access: regAccess("period")},
			{Key: "by_document_date", Label: "От даты документа", Type: schema.FilterBoolean, Access: regAccess("period")},
			{Key: "include_advances", Label: "Включать авансы", Type: schema.FilterBoolean, Access: regAccess("kind", "amount")},
		},
		Fields:        fields,
		DefaultSort:   &schema.SortDef{Column: "overdue_days", Direction: "desc"},
		ExportFormats: []string{"csv", "xlsx"},
	}
}
