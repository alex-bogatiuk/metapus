/** The add-on's part of the navigation. */
import { BarChart3, BellRing, CalendarClock, Clock, FolderOpen, PackageSearch, Percent, ClipboardCheck, ClipboardList, ListChecks, MessageSquareText, MessageSquareX, BadgeCheck, Building2, ClipboardPen, Factory, Repeat2, UserX, Warehouse, Wrench, Car, CarFront, FileDown, History, ListTree, Settings2, SpellCheck } from "lucide-react"
import { registerIcons } from "@/lib/entity-icon"
import { registerRouteEntities } from "@/lib/entity-url"
import { registerNavigation, type NavigationContribution } from "@/lib/navigation"
import { registerRouteLabels } from "@/lib/tab-utils"

/** Added to the areas of the base's menu. */
export const automotiveNavigation: NavigationContribution = {
  sections: [
    {
      section: "Продажи",
      groups: [
        {
          label: "Клиенты",
          items: [
            { entityKey: "processing:client_dossier", fallback: "Досье клиента" },
          ],
        },
        {
          label: "Запчасти",
          items: [
            { entityKey: "processing:part_pick", fallback: "Подбор автозапчастей" },
            { entityKey: "processing:order_desk", fallback: "Стол заказов" },
            { entityKey: "part_markups", fallback: "Матрица наценок на запчасти", url: "/registers/part_markups", permission: "register:part_markups:read" },
            { entityKey: "processing:part_lookup", fallback: "Проверка замен" },
            { entityKey: "part_crosses", fallback: "Кроссы артикулов", url: "/registers/part_crosses", permission: "register:part_crosses:read" },
            { entityKey: "part_fitments", fallback: "Применяемость запчастей", url: "/registers/part_fitments", permission: "register:part_fitments:read" },
          ],
        },
        {
          label: "Приёмка",
          items: [
            { entityKey: "processing:service_appointments", fallback: "Запись в сервис", option: "auto_service" },
            { entityKey: "processing:service_reminders", fallback: "Напоминания сервиса", option: "auto_service" },
            { entityKey: "repair_request", fallback: "Заявки на ремонт", option: "auto_service" },
            { entityKey: "vehicle_inspection", fallback: "Акты осмотра", option: "auto_service" },
            { entityKey: "express_visit", fallback: "Экспресс-заезд", url: "/documents/work-orders/new?draft=express", option: "auto_service", permission: "document:work_order:create" },
            { entityKey: "processing:work_sheet", fallback: "Рабочий лист механика", option: "auto_service" },
            { entityKey: "processing:car_recommendations", fallback: "Рекомендации автомобилям", option: "auto_service" },
            { entityKey: "repair_reason", fallback: "Причины обращения", option: "auto_service" },
            { entityKey: "refusal_reason", fallback: "Причины отказа", option: "auto_service" },
            { entityKey: "vehicle_equipment", fallback: "Комплектность автомобиля", option: "auto_service" },
            { entityKey: "repair_kind", fallback: "Виды ремонта", option: "auto_service" },
            { entityKey: "department", fallback: "Подразделения", option: "auto_service" },
            { entityKey: "workshop", fallback: "Цеха", option: "auto_service" },
            { entityKey: "service_bay", fallback: "Посты", option: "auto_service" },
          ],
        },
        {
          label: "Расчёт ремонта",
          items: [
            { entityKey: "work_class", fallback: "Классы работ", option: "auto_service" },
            { entityKey: "work_norms", fallback: "Нормы времени работ", option: "auto_service", url: "/registers/work_norms", permission: "register:work_norms:read" },
            { entityKey: "work_tariffs", fallback: "Тарифы нормо-часа", option: "auto_service", url: "/registers/work_tariffs", permission: "register:work_tariffs:read" },
            { entityKey: "work_package", fallback: "Пакеты ТО", option: "auto_service" },
            { entityKey: "maintenance_components", fallback: "Состав ТО и сопутствующие позиции", option: "auto_service", url: "/registers/maintenance_components", permission: "register:maintenance_components:read" },
          ],
        },
        {
          label: "Отчёты",
          items: [
            { entityKey: "report-automotive-service-conversion", fallback: "Конверсия автосервиса", url: "/reports/automotive-service-conversion", permission: "report:automotive-service-conversion:read", option: "auto_service" },
            { entityKey: "report-automotive-repeat-clients", fallback: "Повторные клиенты СТО", url: "/reports/automotive-repeat-clients", permission: "report:automotive-repeat-clients:read", option: "auto_service" },
            { entityKey: "report-automotive-lost-clients", fallback: "Потерянные клиенты СТО", url: "/reports/automotive-lost-clients", permission: "report:automotive-lost-clients:read", option: "auto_service" },
            { entityKey: "report-automotive-refusal-reasons", fallback: "Причины отказов СТО", url: "/reports/automotive-refusal-reasons", permission: "report:automotive-refusal-reasons:read", option: "auto_service" },
            { entityKey: "report-automotive-time-in-states", fallback: "Время в состояниях СТО", url: "/reports/automotive-time-in-states", permission: "report:automotive-time-in-states:read", option: "auto_service" },
          ],
        },
        {
          label: "Автомобили",
          items: [
            { entityKey: "vehicle", fallback: "Автомобили" },
            { entityKey: "vehicle_history", fallback: "История автомобилей", url: "/registers/vehicle_history", permission: "catalog:vehicle:read" },
            { entityKey: "vehicle_make", fallback: "Марки автомобилей" },
            { entityKey: "vehicle_model", fallback: "Модели автомобилей" },
            { entityKey: "vehicle_trim", fallback: "Комплектации" },
          ],
        },
      ],
    },
    {
      section: "Закупки и склад",
      groups: [
        { label: "Документы", items: [{ entityKey: "container_opening", fallback: "Вскрытия тары", create: true }, { entityKey: "price_list_load", fallback: "Загрузки прайс-листов" }] },
        { label: "Действия", items: [{ entityKey: "processing:load_price_list", fallback: "Загрузка прайсов поставщиков" }, { entityKey: "processing:load_part_rules", fallback: "Загрузка кроссов и применяемости" }] },
        // Synonyms are a section of their brand's card.
        { label: "Справочники", items: [{ entityKey: "part_brand", fallback: "Бренды запчастей" }] },
      ],
    },
  ],
  commands: [
    { id: "nav:client-dossier", label: "Досье клиента и автомобиля", url: "/processings/client_dossier", keywords: "досье клиент автомобиль доверенные лица документы оборудование следующее то история работ поиск vin госномер dossier", section: "navigate", permission: "processing:client_dossier:run" },
    { id: "nav:service-appointments", label: "Запись в сервис", url: "/processings/service_appointments", keywords: "запись сервис подбор механики монитор цеха обеспеченность посты оборудование календарь приёмка перенос отмена неявка appointments", section: "navigate", option: "auto_service", permission: "processing:service_appointments:run" },
    { id: "nav:service-reminders", label: "Напоминания сервиса", url: "/processings/service_reminders", keywords: "напоминания визит то отложенные работы рассылка согласия smtp очередь журнал reminders", section: "navigate", option: "auto_service", permission: "processing:service_reminders:run" },
    { id: "nav:report-automotive-conversion", label: "Конверсия автосервиса", url: "/reports/automotive-service-conversion", keywords: "отчёт воронка конверсия обращения заявки записи визиты ремонты сто", section: "navigate", option: "auto_service", permission: "report:automotive-service-conversion:read" },
    { id: "nav:report-automotive-repeat", label: "Повторные клиенты СТО", url: "/reports/automotive-repeat-clients", keywords: "отчёт повторные клиенты визиты интервалы возвраты сто", section: "navigate", option: "auto_service", permission: "report:automotive-repeat-clients:read" },
    { id: "nav:report-automotive-lost", label: "Потерянные клиенты СТО", url: "/reports/automotive-lost-clients", keywords: "отчёт потерянные клиенты отток порог дней последний визит сто", section: "navigate", option: "auto_service", permission: "report:automotive-lost-clients:read" },
    { id: "nav:report-automotive-refusals", label: "Причины отказов СТО", url: "/reports/automotive-refusal-reasons", keywords: "отчёт причины отказов отмены неявки сметы рекомендации сто", section: "navigate", option: "auto_service", permission: "report:automotive-refusal-reasons:read" },
    { id: "nav:report-automotive-states", label: "Время в состояниях СТО", url: "/reports/automotive-time-in-states", keywords: "отчёт время длительность состояния этапы заказ-наряд заявка запись сто", section: "navigate", option: "auto_service", permission: "report:automotive-time-in-states:read" },
    { id: "nav:order-desk", label: "Стол заказов", url: "/processings/order_desk", keywords: "стол заказов отказ перезаказ замена готовность этикетка выдача", section: "navigate", permission: "processing:order_desk:run" },
    { id: "nav:part-markups", label: "Матрица наценок на запчасти", url: "/registers/part_markups", keywords: "цена наценка округление", section: "navigate", permission: "register:part_markups:read" },
    { id: "nav:part-crosses", label: "Кроссы артикулов", url: "/registers/part_crosses", keywords: "артикул замена бренд аналог", section: "navigate", permission: "register:part_crosses:read" },
    { id: "nav:part-fitments", label: "Применяемость запчастей", url: "/registers/part_fitments", keywords: "артикул модель комплектация", section: "navigate", permission: "register:part_fitments:read" },
    { id: "nav:maintenance-components", label: "Состав ТО и сопутствующие позиции", url: "/registers/maintenance_components", keywords: "сто смета нормо-час", section: "navigate", option: "auto_service", permission: "register:maintenance_components:read" },
    { id: "nav:work-package", label: "Пакеты ТО", url: "/catalogs/work-packages", keywords: "сто смета нормо-час", section: "navigate", option: "auto_service", permission: "catalog:work_package:read" },
    { id: "nav:work-tariffs", label: "Тарифы нормо-часа", url: "/registers/work_tariffs", keywords: "сто смета нормо-час", section: "navigate", option: "auto_service", permission: "register:work_tariffs:read" },
    { id: "nav:work-norms", label: "Нормы времени работ", url: "/registers/work_norms", keywords: "сто смета нормо-час", section: "navigate", option: "auto_service", permission: "register:work_norms:read" },
    { id: "nav:work-class", label: "Классы работ", url: "/catalogs/work-classes", keywords: "сто смета нормо-час", section: "navigate", option: "auto_service", permission: "catalog:work_class:read" },
    { id: "nav:repair-requests", label: "Заявки на ремонт", url: "/documents/repair-requests", keywords: "сто приёмка смета предложение", section: "navigate", option: "auto_service", permission: "document:repair_request:read" },
    { id: "nav:vehicle-inspections", label: "Акты осмотра", url: "/documents/vehicle-inspections", keywords: "сто приёмка осмотр повреждения комплектность пробег топливо фото", section: "navigate", option: "auto_service", permission: "document:vehicle_inspection:read" },
    { id: "nav:vehicle-equipment", label: "Комплектность автомобиля", url: "/catalogs/vehicle-equipment", keywords: "сто осмотр запаска домкрат ключи", section: "navigate", option: "auto_service", permission: "catalog:vehicle_equipment:read" },
    { id: "nav:repair-reasons", label: "Причины обращения", url: "/catalogs/repair-reasons", keywords: "сто жалоба", section: "navigate", option: "auto_service", permission: "catalog:repair_reason:read" },
    { id: "nav:car-recommendations", label: "Рекомендации автомобилям", url: "/processings/car_recommendations", keywords: "сто рекомендации отложенные работы отказ клиента", section: "navigate", option: "auto_service", permission: "processing:car_recommendations:run" },
    { id: "nav:refusal-reasons", label: "Причины отказа", url: "/catalogs/refusal-reasons", keywords: "сто отказ клиента рекомендации", section: "navigate", option: "auto_service", permission: "catalog:refusal_reason:read" },
    { id: "nav:repair-kinds", label: "Виды ремонта", url: "/catalogs/repair-kinds", keywords: "сто вид ремонта разовый клиент экспресс", section: "navigate", option: "auto_service" },
    { id: "nav:departments", label: "Подразделения", url: "/catalogs/departments", keywords: "сто отдел филиал подразделение", section: "navigate", option: "auto_service" },
    { id: "nav:workshops", label: "Цеха", url: "/catalogs/workshops", keywords: "сто ремонт цех", section: "navigate", option: "auto_service" },
    { id: "nav:service-bays", label: "Посты", url: "/catalogs/service-bays", keywords: "сто пост место ремонта", section: "navigate", option: "auto_service" },
    { id: "nav:vehicles", label: "Автомобили", url: "/catalogs/vehicles", keywords: "автомобили машины вин vin госномер", section: "navigate" },
    { id: "nav:vehicle-history", label: "История автомобилей", url: "/registers/vehicle_history", keywords: "владельцы госномер пробег история", section: "navigate", permission: "catalog:vehicle:read" },
    { id: "nav:vehicle-makes", label: "Марки автомобилей", url: "/catalogs/vehicle-makes", keywords: "марки автомобилей производители", section: "navigate" },
    { id: "nav:vehicle-models", label: "Модели автомобилей", url: "/catalogs/vehicle-models", keywords: "модели автомобилей поколения", section: "navigate" },
    { id: "nav:vehicle-trims", label: "Комплектации", url: "/catalogs/vehicle-trims", keywords: "комплектации автомобилей", section: "navigate" },
    { id: "nav:part-brands", label: "Бренды запчастей", url: "/catalogs/part-brands", keywords: "бренды запчастей производители марки brands", section: "navigate" },
    { id: "nav:part-brand-synonyms", label: "Синонимы брендов", url: "/catalogs/part-brand-synonyms", keywords: "синонимы брендов написания brand synonyms", section: "navigate" },
    { id: "nav:price-list-loads", label: "Загрузки прайс-листов", url: "/documents/price-list-loads", keywords: "загрузки прайс листов прайсы поставщиков price list", section: "navigate" },
  ],
}

export function registerAutomotiveNavigation(): void {
  registerIcons({
    entities: {
      "processing:client_dossier": FolderOpen,
      "processing:service_appointments": CalendarClock,
      "processing:service_reminders": BellRing,
      "report-automotive-service-conversion": BarChart3,
      "report-automotive-repeat-clients": Repeat2,
      "report-automotive-lost-clients": UserX,
      "report-automotive-refusal-reasons": MessageSquareX,
      "report-automotive-time-in-states": Clock,
      "processing:part_pick": PackageSearch, "processing:order_desk": ClipboardList, order_line_statuses: History, part_markups: Percent, part_crosses: ListTree, part_fitments: ListChecks,
      work_class: Wrench,
      work_norms: History,
      work_tariffs: ClipboardList,
      work_package: ListTree,
      maintenance_components: Settings2,
      repair_request: ClipboardList, repair_reason: MessageSquareText, refusal_reason: MessageSquareX, vehicle_inspection: ClipboardCheck, vehicle_equipment: ListChecks,
      express_visit: ClipboardPen, repair_kind: Wrench, department: Building2, workshop: Factory, service_bay: Warehouse,
      part_brand: BadgeCheck, part_brand_synonym: SpellCheck, price_list_load: FileDown,
      vehicle: Car, vehicle_history: History, vehicle_make: CarFront, vehicle_model: ListTree, vehicle_trim: Settings2,
    },
    pages: {
      "/processings/service_appointments": CalendarClock,
      "/processings/service_reminders": BellRing,
      "/processings/client_dossier": FolderOpen,
      "/reports/automotive-service-conversion": BarChart3,
      "/reports/automotive-repeat-clients": Repeat2,
      "/reports/automotive-lost-clients": UserX,
      "/reports/automotive-refusal-reasons": MessageSquareX,
      "/reports/automotive-time-in-states": Clock,
    },
  })

  registerRouteEntities({
    "container-openings": "container_opening",
    "work-packages": "work_package",
    "work-classes": "work_class",
    "part-brands": "part_brand", "part-brand-synonyms": "part_brand_synonym", "price-list-loads": "price_list_load",
    "repair-requests": "repair_request", "repair-reasons": "repair_reason", "refusal-reasons": "refusal_reason",
    "vehicle-inspections": "vehicle_inspection", "vehicle-equipment": "vehicle_equipment",
    "repair-kinds": "repair_kind", departments: "department", workshops: "workshop", "service-bays": "service_bay",
    vehicles: "vehicle", "vehicle-makes": "vehicle_make", "vehicle-models": "vehicle_model", "vehicle-trims": "vehicle_trim",
  })

  registerRouteLabels({
    entities: {
      order_line_statuses: "История статусов строк заказов",
      part_markups: "Матрица наценок на запчасти",
      part_crosses: "Кроссы артикулов",
      part_fitments: "Применяемость запчастей",
      "work-classes": "Классы работ",
      "work_norms": "Нормы времени работ",
      "work_tariffs": "Тарифы нормо-часа",
      "work-packages": "Пакеты ТО",
      "maintenance_components": "Состав ТО и сопутствующие позиции",
      "repair-requests": "Заявки на ремонт",
      "repair-reasons": "Причины обращения",
      "refusal-reasons": "Причины отказа",
      "vehicle-inspections": "Акты осмотра",
      "vehicle-equipment": "Комплектность автомобиля",
      "repair-kinds": "Виды ремонта",
      departments: "Подразделения",
      workshops: "Цеха",
      "service-bays": "Посты",
      vehicles: "Автомобили",
      vehicle: "Автомобили",
      vehicle_history: "История автомобилей",
      "vehicle-makes": "Марки автомобилей",
      "vehicle-make": "Марки автомобилей",
      "vehicle-models": "Модели автомобилей",
      "vehicle-model": "Модели автомобилей",
      "vehicle-trims": "Комплектации",
      "vehicle-trim": "Комплектации",
      "part-brands": "Бренды запчастей",
      "part-brand": "Бренды запчастей",
      "part-brand-synonyms": "Синонимы брендов",
      "part-brand-synonym": "Синонимы брендов",
      "price-list-loads": "Загрузки прайс-листов",
      "price-list-load": "Загрузки прайс-листов",
      "service_reminders": "Напоминания сервиса",
      "automotive-service-conversion": "Конверсия автосервиса",
      "automotive-repeat-clients": "Повторные клиенты СТО",
      "automotive-lost-clients": "Потерянные клиенты СТО",
      "automotive-refusal-reasons": "Причины отказов СТО",
      "automotive-time-in-states": "Время в состояниях СТО",
    },
  })

  registerNavigation(automotiveNavigation)
}
