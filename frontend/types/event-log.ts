import type * as Wire from "@/types/generated/http-contracts"
/** Single event log entry from API */
export type EventLogEntry = Wire.EventLogResponse & { category: EventCategory; severity: EventSeverity }

export type EventCategory =
  | "session"
  | "data"
  | "security"
  | "background"
  | "system"
  | "api"

export type EventSeverity = "info" | "warning" | "error" | "critical"

/** Aggregated statistics */
export type EventLogStats = Wire.EventLogStatsResponse

/** Category metadata for UI filters */
export const EVENT_CATEGORIES: { value: EventCategory; label: string }[] = [
  { value: "session", label: "Сессии" },
  { value: "data", label: "Данные" },
  { value: "security", label: "Безопасность" },
  { value: "background", label: "Фоновые" },
  { value: "system", label: "Система" },
  { value: "api", label: "API" },
]

/** Severity metadata for UI filters */
export const EVENT_SEVERITIES: {
  value: EventSeverity
  label: string
  color: string
}[] = [
    { value: "info", label: "Информация", color: "text-blue-600" },
    { value: "warning", label: "Предупреждение", color: "text-yellow-600" },
    { value: "error", label: "Ошибка", color: "text-red-600" },
    { value: "critical", label: "Критическое", color: "text-red-800" },
  ]

/** Event type metadata for UI filters */
export const EVENT_TYPES: { value: string; label: string; category: EventCategory }[] = [
  // Session events
  { value: "session.login", label: "Вход в систему", category: "session" },
  { value: "session.login_failed", label: "Неудачный вход", category: "session" },
  { value: "session.logout", label: "Выход из системы", category: "session" },
  { value: "session.token_refresh", label: "Обновление токена", category: "session" },
  { value: "session.impersonate", label: "Вход от имени пользователя", category: "session" },
  // Data events — documents
  { value: "document.create", label: "Создание документа", category: "data" },
  { value: "document.update", label: "Изменение документа", category: "data" },
  { value: "document.delete", label: "Удаление документа", category: "data" },
  { value: "document.set_deletion_mark", label: "Пометка документа на удаление", category: "data" },
  { value: "document.clear_deletion_mark", label: "Снятие пометки удаления документа", category: "data" },
  { value: "document.post", label: "Проведение", category: "data" },
  { value: "document.unpost", label: "Отмена проведения", category: "data" },
  // Data events — catalogs
  { value: "catalog.create", label: "Создание элемента", category: "data" },
  { value: "catalog.update", label: "Изменение элемента", category: "data" },
  { value: "catalog.delete", label: "Удаление элемента", category: "data" },
  { value: "catalog.set_deletion_mark", label: "Пометка элемента на удаление", category: "data" },
  { value: "catalog.clear_deletion_mark", label: "Снятие пометки удаления", category: "data" },
  // Data events — files kept with an object
  { value: "file.add", label: "Добавление файла", category: "data" },
  { value: "file.remove", label: "Удаление файла", category: "data" },
  { value: "file.restore", label: "Восстановление файла", category: "data" },
  // Data events — information registers changed by hand
  { value: "register.create", label: "Добавление записи регистра", category: "data" },
  { value: "register.update", label: "Изменение записи регистра", category: "data" },
  { value: "register.delete", label: "Удаление записи регистра", category: "data" },
  // Security events
  { value: "security.permission_denied", label: "Доступ запрещён", category: "security" },
  { value: "security.profile_changed", label: "Профиль безопасности изменён", category: "security" },
  { value: "security.admin_ip_denied", label: "Вход администратора с чужого адреса запрещён", category: "security" },
  { value: "security.admin_ip_warn", label: "Вход администратора с чужого адреса", category: "security" },
  { value: "security.password_denied", label: "Неверный пароль", category: "security" },
  { value: "security.mfa_required", label: "Запрошен второй фактор", category: "security" },
  { value: "security.mfa_denied", label: "Второй фактор отклонён", category: "security" },
  { value: "security.mfa_bruteforce_suspected", label: "Подбор второго фактора", category: "security" },
  { value: "security.mfa_enrolled", label: "Второй фактор подключён", category: "security" },
  { value: "security.mfa_reset", label: "Второй фактор сброшен", category: "security" },
  { value: "security.step_up_required", label: "Запрошено подтверждение действия", category: "security" },
  { value: "security.step_up_verified", label: "Действие подтверждено", category: "security" },
  { value: "security.step_up_denied", label: "Подтверждение действия отклонено", category: "security" },
  // API events
  { value: "api.slow_request", label: "Медленный запрос", category: "api" },
  { value: "api.error_500", label: "Ошибка 500", category: "api" },
  // System events
  { value: "system.option_changed", label: "Функциональная опция изменена", category: "system" },
  { value: "system.settings_changed", label: "Настройки конфигурации изменены", category: "system" },
  { value: "system.query_cancelled", label: "Запрос к базе прерван", category: "system" },
  { value: "system.balances_rebuilt", label: "Остатки пересчитаны", category: "system" },
  { value: "system.tables_analyzed", label: "Статистика таблиц обновлена", category: "system" },
  { value: "system.print_template_changed", label: "Печатный шаблон изменён", category: "system" },
  { value: "system.panic", label: "Сбой сервера", category: "system" },
]

/** What browsers do on their own every few minutes: the journal leaves it out unless asked. */
export const ROUTINE_EVENT_TYPE = "session.token_refresh"

/** The filter value that asks for every event, the routine ones too. */
export const EVERY_EVENT_TYPE = "all"

/** An event type in words; one the interface does not know keeps its code. */
export const eventTypeLabel = (type: string) => EVENT_TYPES.find((t) => t.value === type)?.label ?? type

/** Who did it. A failed sign-in has no user, but names the email it was tried with. */
export function eventUser(event: EventLogEntry): string | undefined {
  const email = event.details?.email
  return event.userEmail || event.userId || (typeof email === "string" ? email : undefined)
}

/** Source metadata for UI filters */
export const EVENT_SOURCES: { value: string; label: string }[] = [
  { value: "api", label: "API" },
  { value: "background", label: "Фоновое задание" },
  { value: "system", label: "Система" },
]
