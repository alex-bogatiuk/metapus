package content

import (
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/service_analytics_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/reports/contract"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/reports/schema"
)

const (
	ConversionReport     = service_analytics_repo.ConversionReport
	RepeatClientsReport  = service_analytics_repo.RepeatClientsReport
	LostClientsReport    = service_analytics_repo.LostClientsReport
	RefusalReasonsReport = service_analytics_repo.RefusalReasonsReport
	TimeInStatesReport   = service_analytics_repo.TimeInStatesReport
)

func registerAnalyticsReports(reg *registry.Registry) {
	guard := service_analytics_repo.OptionGuard{Enabled: registry.HoldOption(reg, AutoService)}

	reg.RegisterDataset(conversionDataset())
	reg.RegisterDatasetExecutor(ConversionReport, service_analytics_repo.Conversion{OptionGuard: guard})

	reg.RegisterDataset(repeatClientsDataset())
	reg.RegisterDatasetExecutor(RepeatClientsReport, service_analytics_repo.RepeatClients{OptionGuard: guard})

	reg.RegisterDataset(lostClientsDataset())
	reg.RegisterDatasetExecutor(LostClientsReport, service_analytics_repo.LostClients{OptionGuard: guard})

	reg.RegisterDataset(refusalReasonsDataset())
	reg.RegisterDatasetExecutor(RefusalReasonsReport, service_analytics_repo.RefusalReasons{OptionGuard: guard})

	reg.RegisterDataset(timeInStatesDataset())
	reg.RegisterDatasetExecutor(TimeInStatesReport, service_analytics_repo.TimeInStates{OptionGuard: guard})
}

func woAcc(fields ...string) []schema.FieldAccess {
	return []schema.FieldAccess{{Entity: "work_order", Fields: fields}}
}

func rrAcc(fields ...string) []schema.FieldAccess {
	return []schema.FieldAccess{{Entity: "repair_request", Fields: fields}}
}

func conversionDataset() *schema.Dataset {
	baseAcc := []schema.FieldAccess{
		{Entity: "work_order", Fields: []string{"id", "organization_id", "date", "status", "posted", "deletion_mark"}},
		{Entity: "repair_request", Fields: []string{"id", "organization_id", "date", "deletion_mark"}},
	}
	return &schema.Dataset{
		Key:         ConversionReport,
		ExecutorKey: ConversionReport,
		Name:        "Конверсия автосервиса",
		Description: "Воронка по фактическим связям: обращение → заявка → запись → фактический визит → завершённый ремонт. Прямые заезды и пропущенные этапы выделены отдельно от когорты обращений.",
		Permission:  "report:" + ConversionReport + ":read",
		Sources: []schema.Source{
			{Key: "work_order", Entity: "work_order", Alias: "wo"},
			{Key: "repair_request", Entity: "repair_request", Alias: "rr"},
			{Key: "resource_booking", Entity: "resource_booking", Alias: "rb", Optional: true},
		},
		ImplicitAccess: []schema.FieldAccess{
			{Entity: "work_order", Fields: []string{"id", "number", "date", "organization_id", "customer_id", "status", "posted", "deletion_mark"}},
			{Entity: "repair_request", Fields: []string{"id", "number", "date", "organization_id", "vehicle_id", "advisor_id", "posted", "basis", "deletion_mark"}},
			{Entity: "resource_booking", Fields: []string{"id", "number", "date", "starts_at", "organization_id", "customer_id", "work_order_id", "status", "posted", "deletion_mark"}},
		},
		Filters: []schema.FilterDef{
			{Key: schema.ParamFromDate, Label: "Период с", Type: schema.FilterDate, Access: woAcc("date")},
			{Key: schema.ParamToDate, Label: "Период по", Type: schema.FilterDate, Access: woAcc("date")},
			{Key: "entry_type", Label: "Вход (from_interaction / direct_*)", Type: schema.FilterString, Access: baseAcc},
			{Key: "channel", Label: "Канал обращения (phone/email/sms/chat/meeting)", Type: schema.FilterString, Access: baseAcc},
		},
		Fields: []schema.Field{
			{Name: "organization_id", Label: "Организация", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "organization", Sortable: true, Access: baseAcc},
			{Name: "entry_type", Label: "Вход в сервис", Kind: schema.FieldDimension, Type: schema.TypeEnum, Sortable: true, Access: baseAcc, EnumValues: service_analytics_repo.ConversionEntryTypes},
			{Name: "denominator", Label: "Знаменатель (цепочек)", Kind: schema.FieldMeasure, Type: schema.TypeInteger, Agg: schema.AggSum, Sortable: true, Access: baseAcc},
			{Name: "requests_count", Label: "Заявки", Kind: schema.FieldMeasure, Type: schema.TypeInteger, Agg: schema.AggSum, Sortable: true, Access: baseAcc},
			{Name: "requests_pct", Label: "Доля заявок, %", Kind: schema.FieldAttribute, Type: schema.TypeQuantity, Sortable: true, Access: baseAcc},
			{Name: "appointments_count", Label: "Записи", Kind: schema.FieldMeasure, Type: schema.TypeInteger, Agg: schema.AggSum, Sortable: true, Access: baseAcc},
			{Name: "appointments_pct", Label: "Доля записей, %", Kind: schema.FieldAttribute, Type: schema.TypeQuantity, Sortable: true, Access: baseAcc},
			{Name: "visits_count", Label: "Факт. визиты", Kind: schema.FieldMeasure, Type: schema.TypeInteger, Agg: schema.AggSum, Sortable: true, Access: baseAcc},
			{Name: "visits_pct", Label: "Доля визитов, %", Kind: schema.FieldAttribute, Type: schema.TypeQuantity, Sortable: true, Access: baseAcc},
			{Name: "completed_count", Label: "Завершённые ремонты", Kind: schema.FieldMeasure, Type: schema.TypeInteger, Agg: schema.AggSum, Sortable: true, Access: baseAcc},
			{Name: "completed_pct", Label: "Доля завершённых, %", Kind: schema.FieldAttribute, Type: schema.TypeQuantity, Sortable: true, Access: baseAcc},
			{Name: "refused_count", Label: "Отказы", Kind: schema.FieldMeasure, Type: schema.TypeInteger, Agg: schema.AggSum, Sortable: true, Access: baseAcc},
			{Name: "cancelled_count", Label: "Отмены", Kind: schema.FieldMeasure, Type: schema.TypeInteger, Agg: schema.AggSum, Sortable: true, Access: baseAcc},
			{Name: "no_show_count", Label: "Неявки", Kind: schema.FieldMeasure, Type: schema.TypeInteger, Agg: schema.AggSum, Sortable: true, Access: baseAcc},
		},
		DefaultSort:   &schema.SortDef{Column: "denominator", Direction: "desc"},
		ExportFormats: []string{"csv", "xlsx"},
	}
}

func repeatClientsDataset() *schema.Dataset {
	acc := woAcc("id", "date", "organization_id", "customer_id", "status", "posted", "deletion_mark")
	return &schema.Dataset{
		Key:         RepeatClientsReport,
		ExecutorKey: RepeatClientsReport,
		Name:        "Повторные клиенты СТО",
		Description: "Фактические визиты клиентов (отдельно от плательщика и автомобиля) с учётом истории до начала периода, интервалами между визитами и расшифровкой до заказ-нарядов.",
		Permission:  "report:" + RepeatClientsReport + ":read",
		Sources:     []schema.Source{{Key: "work_order", Entity: "work_order", Alias: "wo"}},
		ImplicitAccess: []schema.FieldAccess{
			{Entity: "work_order", Fields: []string{"id", "number", "date", "organization_id", "customer_id", "status", "posted", "deletion_mark"}},
		},
		Filters: []schema.FilterDef{
			{Key: schema.ParamFromDate, Label: "Период с", Type: schema.FilterDate, Access: woAcc("date")},
			{Key: schema.ParamToDate, Label: "Период по", Type: schema.FilterDate, Access: woAcc("date")},
			{Key: "only_repeat", Label: "Только повторные (≥ 2 визитов)", Type: schema.FilterBoolean, Access: acc},
		},
		Fields: []schema.Field{
			{Name: "organization_id", Label: "Организация", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "organization", Sortable: true, Access: woAcc("organization_id")},
			{Name: "customer_id", Label: "Клиент", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "counterparty", Sortable: true, Access: woAcc("customer_id")},
			{Name: "is_repeat", Label: "Повторный клиент", Kind: schema.FieldDimension, Type: schema.TypeBoolean, Sortable: true, Access: acc},
			{Name: "visits_in_period", Label: "Визитов в периоде", Kind: schema.FieldMeasure, Type: schema.TypeInteger, Agg: schema.AggSum, Sortable: true, Access: acc},
			{Name: "prior_visits", Label: "Визитов до периода", Kind: schema.FieldMeasure, Type: schema.TypeInteger, Agg: schema.AggSum, Sortable: true, Access: acc},
			{Name: "total_visits", Label: "Всего визитов", Kind: schema.FieldMeasure, Type: schema.TypeInteger, Agg: schema.AggSum, Sortable: true, Access: acc},
			{Name: "vehicles_count", Label: "Автомобилей", Kind: schema.FieldAttribute, Type: schema.TypeInteger, Sortable: true, Access: acc},
			{Name: "first_visit_date", Label: "Первый визит", Kind: schema.FieldDimension, Type: schema.TypeDate, Sortable: true, Access: woAcc("date")},
			{Name: "last_visit_date", Label: "Последний визит", Kind: schema.FieldDimension, Type: schema.TypeDate, Sortable: true, Access: woAcc("date")},
			{Name: "last_work_order_id", Label: "Последний заказ-наряд", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "work_order", Sortable: true, Access: woAcc("id", "number")},
			{Name: "last_vehicle_id", Label: "Последний автомобиль", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "vehicle", Sortable: true, Access: acc},
			{Name: "last_advisor_id", Label: "Последний мастер-приёмщик", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "employee", Sortable: true, Hidden: true, Access: acc},
			{Name: "avg_interval_days", Label: "Средний интервал, дн.", Kind: schema.FieldAttribute, Type: schema.TypeInteger, Sortable: true, Access: acc},
			{Name: "last_interval_days", Label: "Последний интервал, дн.", Kind: schema.FieldAttribute, Type: schema.TypeInteger, Sortable: true, Access: acc},
			{Name: "repeat_interactions_count", Label: "Повторных обращений", Kind: schema.FieldMeasure, Type: schema.TypeInteger, Agg: schema.AggSum, Sortable: true, Hidden: true, Access: acc},
		},
		DefaultSort:   &schema.SortDef{Column: "total_visits", Direction: "desc"},
		ExportFormats: []string{"csv", "xlsx"},
	}
}

func lostClientsDataset() *schema.Dataset {
	acc := woAcc("id", "date", "organization_id", "customer_id", "status", "posted", "deletion_mark")
	return &schema.Dataset{
		Key:         LostClientsReport,
		ExecutorKey: LostClientsReport,
		Name:        "Потерянные клиенты СТО",
		Description: "Клиенты с фактическими визитами, не возвращавшиеся не менее заданного порога дней на дату среза (граница включительно: days_absent >= порог). Порог настраивается в «Настройки системы → Конфигурация → Аналитика автосервиса» или параметром отчёта.",
		Permission:  "report:" + LostClientsReport + ":read",
		Sources:     []schema.Source{{Key: "work_order", Entity: "work_order", Alias: "wo"}},
		ImplicitAccess: []schema.FieldAccess{
			{Entity: "work_order", Fields: []string{"id", "number", "date", "organization_id", "customer_id", "status", "posted", "deletion_mark"}},
		},
		Filters: []schema.FilterDef{
			{Key: schema.ParamAsOfDate, Label: "На дату среза", Type: schema.FilterDate, Access: woAcc("date")},
			{Key: "lost_days", Label: "Период потери (дн., пусто — из настроек)", Type: schema.FilterString, Access: woAcc("date")},
			{Key: "include_active", Label: "Включать активных клиентов", Type: schema.FilterBoolean, Access: acc},
		},
		Fields: []schema.Field{
			{Name: "organization_id", Label: "Организация", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "organization", Sortable: true, Access: woAcc("organization_id")},
			{Name: "customer_id", Label: "Клиент", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "counterparty", Sortable: true, Access: woAcc("customer_id")},
			{Name: "last_visit_date", Label: "Дата последнего визита", Kind: schema.FieldDimension, Type: schema.TypeDate, Sortable: true, Access: woAcc("date")},
			{Name: "days_absent", Label: "Дней без визита", Kind: schema.FieldMeasure, Type: schema.TypeInteger, Agg: schema.AggSum, Sortable: true, Access: woAcc("date")},
			{Name: "threshold_days", Label: "Применённый порог, дн.", Kind: schema.FieldAttribute, Type: schema.TypeInteger, Sortable: true, Access: acc},
			{Name: "is_lost", Label: "Потерян", Kind: schema.FieldDimension, Type: schema.TypeBoolean, Sortable: true, Access: acc},
			{Name: "total_visits", Label: "Всего визитов", Kind: schema.FieldMeasure, Type: schema.TypeInteger, Agg: schema.AggSum, Sortable: true, Access: acc},
			{Name: "vehicles_count", Label: "Автомобилей", Kind: schema.FieldAttribute, Type: schema.TypeInteger, Sortable: true, Access: acc},
			{Name: "last_work_order_id", Label: "Последний визит (заказ-наряд)", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "work_order", Sortable: true, Access: woAcc("id", "number")},
			{Name: "last_vehicle_id", Label: "Последний автомобиль", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "vehicle", Sortable: true, Access: acc},
			{Name: "last_advisor_id", Label: "Мастер последнего визита", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "employee", Sortable: true, Hidden: true, Access: acc},
		},
		DefaultSort:   &schema.SortDef{Column: "days_absent", Direction: "desc"},
		ExportFormats: []string{"csv", "xlsx"},
	}
}

func refusalReasonsDataset() *schema.Dataset {
	baseAcc := []schema.FieldAccess{
		{Entity: "repair_request", Fields: []string{"id", "number", "date", "organization_id", "currency_id", "lines.decision", "lines.total", "deletion_mark"}},
		{Entity: "work_order", Fields: []string{"id", "organization_id", "deletion_mark"}},
	}
	return &schema.Dataset{
		Key:         RefusalReasonsReport,
		ExecutorKey: RefusalReasonsReport,
		Name:        "Причины отказов СТО",
		Description: "Раздельный анализ отказов от обращений, отмен и неявок на запись, отказов от строк сметы и ручных отказов от рекомендаций без дублирования и смешивания с отложенными работами или отказами поставщиков.",
		Permission:  "report:" + RefusalReasonsReport + ":read",
		Sources: []schema.Source{
			{
				Key: "repair_request", Entity: "repair_request", Alias: "rr",
				Relations: []schema.SourceRelation{{Entity: "currency", Alias: "rr_cur", Column: "currency_id", Required: true}},
			},
			{Key: "work_order", Entity: "work_order", Alias: "wo"},
			{Key: "resource_booking", Entity: "resource_booking", Alias: "rb", Optional: true},
		},
		ImplicitAccess: []schema.FieldAccess{
			{Entity: "repair_request", Fields: []string{"id", "number", "date", "organization_id", "vehicle_id", "advisor_id", "currency_id", "lines.decision", "lines.decided_at", "lines.refusal_reason_id", "lines.item_id", "lines.line_no", "lines.total", "deletion_mark"}},
			{Entity: "currency", Fields: []string{"iso_code", "decimal_places"}},
			{Entity: "work_order", Fields: []string{"id", "organization_id", "customer_id", "deletion_mark"}},
			{Entity: "resource_booking", Fields: []string{"id", "number", "date", "organization_id", "customer_id", "status", "cancel_reason", "deletion_mark"}},
		},
		Filters: []schema.FilterDef{
			{Key: schema.ParamFromDate, Label: "Период с", Type: schema.FilterDate, Access: rrAcc("date")},
			{Key: schema.ParamToDate, Label: "Период по", Type: schema.FilterDate, Access: rrAcc("date")},
			{Key: "refusal_kind", Label: "Вид события", Type: schema.FilterString, Access: baseAcc},
			{Key: "channel", Label: "Канал обращения", Type: schema.FilterString, Access: baseAcc},
		},
		Fields: []schema.Field{
			{Name: "decided_at", Label: "Время решения", Kind: schema.FieldDimension, Type: schema.TypeDatetime, Sortable: true, Access: baseAcc},
			{Name: "refusal_kind", Label: "Вид события", Kind: schema.FieldDimension, Type: schema.TypeEnum, Sortable: true, Access: baseAcc, EnumValues: service_analytics_repo.RefusalKinds},
			{Name: "organization_id", Label: "Организация", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "organization", Sortable: true, Access: baseAcc},
			{Name: "customer_id", Label: "Клиент", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "counterparty", Sortable: true, Access: baseAcc},
			{Name: "vehicle_id", Label: "Автомобиль", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "vehicle", Sortable: true, Access: baseAcc},
			{Name: "advisor_id", Label: "Ответственный", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "employee", Sortable: true, Hidden: true, Access: baseAcc},
			{Name: "channel", Label: "Канал обращения", Kind: schema.FieldDimension, Type: schema.TypeString, Sortable: true, Hidden: true, Access: baseAcc},
			{Name: "refusal_reason_id", Label: "Причина (справочник)", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "refusal_reason", Sortable: true, Access: rrAcc("lines.refusal_reason_id")},
			{Name: "reason_text", Label: "Причина", Kind: schema.FieldDimension, Type: schema.TypeString, Sortable: true, Access: baseAcc},
			{Name: "source_document_label", Label: "Документ-основание", Kind: schema.FieldDimension, Type: schema.TypeString, Sortable: true, Access: baseAcc},
			{Name: "repair_request_id", Label: "Заявка на ремонт", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "repair_request", Sortable: true, Hidden: true, Access: rrAcc("id", "number")},
			{Name: "resource_booking_id", Label: "Запись на визит", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "resource_booking", Sortable: true, Hidden: true, Access: []schema.FieldAccess{{Entity: "resource_booking", Fields: []string{"id", "number"}}}},
			{Name: "item_id", Label: "Работа / деталь", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "item", Sortable: true, Access: rrAcc("lines.item_id")},
			{Name: "line_no", Label: "Строка", Kind: schema.FieldAttribute, Type: schema.TypeInteger, Sortable: true, Hidden: true, Access: rrAcc("lines.line_no")},
			{Name: "events_count", Label: "Случаев", Kind: schema.FieldMeasure, Type: schema.TypeInteger, Agg: schema.AggSum, Sortable: true, Access: baseAcc},
			{
				Name: "declined_amount", Label: "Сумма отказа", Kind: schema.FieldMeasure, Type: schema.TypeMoney, Agg: schema.AggSum, Sortable: true,
				Access: rrAcc("lines.total", "currency_id"),
				Money:  &contract.MoneySources{CurrencyID: "currency_id", CurrencyCode: "currency", DecimalPlaces: "currency_decimal_places"},
			},
			{Name: "currency_id", Label: "Валюта документа", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "currency", Hidden: true, Access: rrAcc("currency_id")},
			{Name: "currency", Label: "Валюта", Kind: schema.FieldAttribute, Type: schema.TypeString, Access: rrAcc("currency_id")},
			{Name: "currency_decimal_places", Label: "Точность валюты", Kind: schema.FieldDimension, Type: schema.TypeInteger, Hidden: true, Access: rrAcc("currency_id")},
		},
		DefaultSort:   &schema.SortDef{Column: "decided_at", Direction: "desc"},
		ExportFormats: []string{"csv", "xlsx"},
	}
}

func timeInStatesDataset() *schema.Dataset {
	baseAcc := []schema.FieldAccess{
		{Entity: "work_order", Fields: []string{"id", "number", "organization_id", "status", "state_id", "deletion_mark"}},
		{Entity: "repair_request", Fields: []string{"id", "number", "organization_id", "deletion_mark"}},
	}
	return &schema.Dataset{
		Key:         TimeInStatesReport,
		ExecutorKey: TimeInStatesReport,
		Name:        "Время в состояниях СТО",
		Description: "Длительности пребывания в фактических состояниях заказ-нарядов, записей на визит, заявок на ремонт и обращений с учётом повторного входа, пересечения с периодом, переименований и открытых интервалов.",
		Permission:  "report:" + TimeInStatesReport + ":read",
		Sources: []schema.Source{
			{Key: "work_order", Entity: "work_order", Alias: "wo"},
			{Key: "repair_request", Entity: "repair_request", Alias: "rr"},
			{Key: "resource_booking", Entity: "resource_booking", Alias: "rb", Optional: true},
		},
		ImplicitAccess: []schema.FieldAccess{
			{Entity: "work_order", Fields: []string{"id", "number", "organization_id", "customer_id", "status", "state_id", "deletion_mark"}},
			{Entity: "repair_request", Fields: []string{"id", "number", "organization_id", "vehicle_id", "advisor_id", "deletion_mark"}},
			{Entity: "resource_booking", Fields: []string{"id", "number", "organization_id", "customer_id", "status", "deletion_mark"}},
		},
		Filters: []schema.FilterDef{
			{Key: schema.ParamFromDate, Label: "Период с", Type: schema.FilterDate, Access: woAcc("status")},
			{Key: schema.ParamToDate, Label: "Период по", Type: schema.FilterDate, Access: woAcc("status")},
			{Key: "entity_kind", Label: "Объект (work_order / resource_booking / repair_request / customer_event)", Type: schema.FilterString, Access: baseAcc},
			{Key: "state_key", Label: "Код или ID состояния", Type: schema.FilterString, Access: baseAcc},
			{Key: "include_missing_history", Label: "Показать документы без истории", Type: schema.FilterBoolean, Access: baseAcc},
		},
		Fields: []schema.Field{
			{Name: "organization_id", Label: "Организация", Kind: schema.FieldDimension, Type: schema.TypeRef, RefEntity: "organization", Sortable: true, Access: baseAcc},
			{Name: "entity_kind", Label: "Объект", Kind: schema.FieldDimension, Type: schema.TypeEnum, Sortable: true, Access: baseAcc, EnumValues: service_analytics_repo.StateEntityKinds},
			{Name: "state_key", Label: "Ключ состояния", Kind: schema.FieldDimension, Type: schema.TypeString, Sortable: true, Hidden: true, Access: baseAcc},
			{Name: "state_label", Label: "Состояние", Kind: schema.FieldDimension, Type: schema.TypeString, Sortable: true, Access: baseAcc},
			{Name: "stage_code", Label: "Этап", Kind: schema.FieldDimension, Type: schema.TypeString, Sortable: true, Access: baseAcc},
			{Name: "history_available", Label: "История доступна", Kind: schema.FieldDimension, Type: schema.TypeBoolean, Sortable: true, Hidden: true, Access: baseAcc},
			{Name: "entries_count", Label: "Входов в состояние", Kind: schema.FieldMeasure, Type: schema.TypeInteger, Agg: schema.AggSum, Sortable: true, Access: baseAcc},
			{Name: "documents_count", Label: "Документов", Kind: schema.FieldAttribute, Type: schema.TypeInteger, Sortable: true, Access: baseAcc},
			{Name: "duration_minutes", Label: "Время, мин.", Kind: schema.FieldMeasure, Type: schema.TypeInteger, Agg: schema.AggSum, Sortable: true, Access: baseAcc},
			{Name: "duration_seconds", Label: "Время, сек.", Kind: schema.FieldMeasure, Type: schema.TypeInteger, Agg: schema.AggSum, Sortable: true, Hidden: true, Access: baseAcc},
			{Name: "avg_minutes", Label: "Среднее на вход, мин.", Kind: schema.FieldAttribute, Type: schema.TypeInteger, Sortable: true, Access: baseAcc},
			{Name: "has_ongoing", Label: "Есть открытые", Kind: schema.FieldAttribute, Type: schema.TypeBoolean, Sortable: true, Access: baseAcc},
		},
		DefaultSort:   &schema.SortDef{Column: "duration_minutes", Direction: "desc"},
		ExportFormats: []string{"csv", "xlsx"},
	}
}
