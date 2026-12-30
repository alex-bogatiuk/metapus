import { z } from "zod"
import { processingsApi } from "@/lib/api/processings"
import type { JsonObject, JsonValue } from "@/lib/json-value"

export const SERVICE_REMINDERS_KEY = "service_reminders"

export const ANALYTICS_REPORTS = [
  {
    key: "automotive-service-conversion",
    label: "Конверсия автосервиса",
    description: "Обращения → заявки → записи → визиты → завершённые ремонты",
    permission: "report:automotive-service-conversion:read",
  },
  {
    key: "automotive-repeat-clients",
    label: "Повторные клиенты СТО",
    description: "Число визитов, первый/последний визит и интервалы",
    permission: "report:automotive-repeat-clients:read",
  },
  {
    key: "automotive-lost-clients",
    label: "Потерянные клиенты СТО",
    description: "Отсутствие дольше порога с переходом к последнему визиту",
    permission: "report:automotive-lost-clients:read",
  },
  {
    key: "automotive-refusal-reasons",
    label: "Причины отказов СТО",
    description: "Отказы обращений, смет, рекомендаций, отмены и неявки",
    permission: "report:automotive-refusal-reasons:read",
  },
  {
    key: "automotive-time-in-states",
    label: "Время в состояниях СТО",
    description: "Длительность этапов с повторным входом и обрезкой периода",
    permission: "report:automotive-time-in-states:read",
  },
] as const

export const ReminderKindSchema = z.enum(["visit", "next_service", "deferred_work"])
export type ReminderKind = z.infer<typeof ReminderKindSchema>

export const ReminderChannelSchema = z.enum(["email", "phone", "sms", "internal"])
export type ReminderChannel = z.infer<typeof ReminderChannelSchema>

export const DeliveryModeSchema = z.enum(["internal_task", "client_email", "client_email_and_internal"])
export type DeliveryMode = z.infer<typeof DeliveryModeSchema>

export const TriggerModeSchema = z.enum(["either", "date_only", "mileage_only", "both"])
export type TriggerMode = z.infer<typeof TriggerModeSchema>

export const ResponsibleModeSchema = z.enum(["document_advisor", "fixed_employee", "organization_managers"])
export type ResponsibleMode = z.infer<typeof ResponsibleModeSchema>

export const TaskStatusSchema = z.enum([
  "scheduled", "claimed", "sending", "retry_scheduled",
  "sent", "task_created", "completed",
  "blocked_consent", "blocked_no_client", "blocked_no_channel", "blocked_transport",
  "superseded", "cancelled", "failed", "outcome_unknown",
])
export type TaskStatus = z.infer<typeof TaskStatusSchema>

export const SummaryCountsSchema = z.object({
  scheduled: z.number(),
  overdue: z.number(),
  taskCreated: z.number(),
  sent: z.number(),
  completed: z.number(),
  blockedConsent: z.number(),
  blockedOther: z.number(),
  failed: z.number(),
  outcomeUnknown: z.number(),
  cancelled: z.number(),
})

export const OverviewResponseSchema = z.object({
  counts: SummaryCountsSchema,
  schedulingEnabled: z.boolean(),
  externalEmailOnly: z.boolean(),
})
export type RemindersOverview = z.infer<typeof OverviewResponseSchema>

export const ReminderTaskSchema = z.object({
  id: z.string().uuid(),
  ruleId: z.string().uuid(),
  ruleName: z.string().default(""),
  ruleVersion: z.number(),
  organizationId: z.string().uuid(),
  organization: z.string().default(""),
  kind: ReminderKindSchema,
  kindLabel: z.string(),
  basisType: z.enum(["resource_booking", "vehicle", "car_recommendation"]),
  basisId: z.string().uuid(),
  basisUrl: z.string().default(""),
  triggerReason: z.string().default(""),
  customerId: z.string().uuid().optional(),
  customer: z.string().default(""),
  dossierUrl: z.string().default(""),
  vehicleId: z.string().uuid().optional(),
  vehicle: z.string().default(""),
  responsibleEmployeeId: z.string().uuid().optional(),
  responsibleEmployee: z.string().default(""),
  channel: ReminderChannelSchema,
  channelLabel: z.string(),
  deliveryMode: DeliveryModeSchema,
  scheduledFor: z.string(),
  overdue: z.boolean(),
  status: TaskStatusSchema,
  statusLabel: z.string(),
  reasonCode: z.string().default(""),
  reasonMessage: z.string().default(""),
  nextStep: z.string().default(""),
  recipientMask: z.string().default(""),
  snapshotSummary: z.string().default(""),
  attemptNo: z.number(),
  transportRetries: z.number(),
  dispatchedAt: z.string().optional(),
  sentAt: z.string().optional(),
  resolvedAt: z.string().optional(),
  version: z.number(),
})
export type ReminderTask = z.infer<typeof ReminderTaskSchema>

export const TasksResponseSchema = z.object({
  rows: z.array(ReminderTaskSchema),
  total: z.number(),
})

export const ReminderAttemptSchema = z.object({
  id: z.string().uuid(),
  taskId: z.string().uuid(),
  organizationId: z.string().uuid(),
  organization: z.string().default(""),
  attemptSeq: z.number(),
  channel: ReminderChannelSchema,
  transport: z.string(),
  status: z.string(),
  reasonCode: z.string().default(""),
  reasonMessage: z.string().default(""),
  recipientMask: z.string().default(""),
  emailAccountId: z.string().uuid().optional(),
  startedAt: z.string(),
  finishedAt: z.string().optional(),
  actorId: z.string().uuid().optional(),
  actor: z.string().default(""),
  taskSummary: z.string().default(""),
})
export type ReminderAttempt = z.infer<typeof ReminderAttemptSchema>

export const AttemptsResponseSchema = z.object({
  rows: z.array(ReminderAttemptSchema),
  total: z.number(),
})

export const ReminderRuleSchema = z.object({
  id: z.string().uuid(),
  organizationId: z.string().uuid(),
  organization: z.string().default(""),
  kind: ReminderKindSchema,
  name: z.string(),
  enabled: z.boolean(),
  timeZone: z.string().default(""),
  leadHours: z.number(),
  minLeadMinutes: z.number(),
  leadDays: z.number(),
  leadMileageKm: z.number(),
  triggerMode: TriggerModeSchema,
  deferIntervalDays: z.number(),
  urgentIntervalDays: z.number(),
  sendHour: z.number(),
  channel: ReminderChannelSchema,
  deliveryMode: DeliveryModeSchema,
  emailAccountId: z.string().uuid().optional(),
  emailAccountName: z.string().default(""),
  allowFallbackChannel: z.boolean(),
  fallbackChannel: z.string().default(""),
  maxAttempts: z.number(),
  repeatEveryDays: z.number(),
  maxTransportRetries: z.number(),
  stopOnBooked: z.boolean(),
  responsibleMode: ResponsibleModeSchema,
  responsibleEmployeeId: z.string().uuid().optional(),
  responsibleEmployee: z.string().default(""),
  responsibleUserId: z.string().uuid().optional(),
  subjectTemplate: z.string().default(""),
  bodyTemplate: z.string().default(""),
  version: z.number(),
})
export type ReminderRule = z.infer<typeof ReminderRuleSchema>

export const RulesResponseSchema = z.object({
  rows: z.array(ReminderRuleSchema),
})

export const EmailAccountSchema = z.object({
  id: z.string().uuid(),
  name: z.string(),
  from: z.string().default(""),
  isActive: z.boolean(),
  status: z.string().default(""),
})
export type EmailAccount = z.infer<typeof EmailAccountSchema>

export const EmailAccountsResponseSchema = z.object({
  rows: z.array(EmailAccountSchema),
})

export const RuleTestPreviewSchema = z.object({
  ruleId: z.string().uuid().optional(),
  kind: ReminderKindSchema,
  wouldSchedule: z.boolean(),
  scheduledFor: z.string().optional(),
  scheduledLocal: z.string().default(""),
  timeZone: z.string(),
  triggerReason: z.string().default(""),
  skipCode: z.string().default(""),
  skipMessage: z.string().default(""),
  effectiveChannel: ReminderChannelSchema,
  deliveryMode: DeliveryModeSchema,
  consentStatus: z.string(),
  consentMessage: z.string().default(""),
  recipientMask: z.string().default(""),
  transportReady: z.boolean(),
  transportMessage: z.string().default(""),
  subject: z.string(),
  body: z.string(),
  basisLabel: z.string(),
  externalSent: z.boolean(),
})
export type RuleTestPreview = z.infer<typeof RuleTestPreviewSchema>

export const KIND_LABELS: Record<ReminderKind, string> = {
  visit: "Запись на визит",
  next_service: "Следующее ТО",
  deferred_work: "Отложенные работы",
}

export const CHANNEL_LABELS: Record<ReminderChannel, string> = {
  email: "Email",
  phone: "Телефон (задача)",
  sms: "SMS (задача, транспорт I03)",
  internal: "Внутреннее уведомление",
}

export const DELIVERY_MODE_LABELS: Record<DeliveryMode, string> = {
  internal_task: "Задача сотруднику на разрешённый контакт",
  client_email: "Отправка клиенту (Email)",
  client_email_and_internal: "Email клиенту + уведомление сотруднику",
}

export const TRIGGER_MODE_LABELS: Record<TriggerMode, string> = {
  either: "По дате или пробегу (что раньше)",
  date_only: "Только по дате",
  mileage_only: "Только по пробегу",
  both: "Только при выполнении обоих условий",
}

export const RESPONSIBLE_MODE_LABELS: Record<ResponsibleMode, string> = {
  document_advisor: "Мастер-приёмщик документа",
  fixed_employee: "Назначенный сотрудник",
  organization_managers: "Менеджеры организации",
}

export const TRANSPORT_LABELS: Record<string, string> = {
  smtp_email: "SMTP Email",
  internal_notification: "Внутреннее уведомление",
  none: "Без внешней отправки",
}

export const ATTEMPT_STATUS_LABELS: Record<string, string> = {
  sending: "Передаётся",
  sent: "Передано в SMTP",
  task_created: "Задача сотруднику",
  blocked: "Заблокировано",
  cancelled: "Отменено",
  failed_before_send: "Сбой до отправки",
  outcome_unknown: "Исход неизвестен",
  completed: "Обработано",
}

export type BadgeTone = "default" | "secondary" | "destructive" | "outline" | "success" | "warning" | "info"

export function taskStatusTone(status: TaskStatus): BadgeTone {
  switch (status) {
    case "sent":
    case "completed":
      return "success"
    case "task_created":
    case "scheduled":
    case "claimed":
    case "sending":
      return "info"
    case "retry_scheduled":
    case "outcome_unknown":
    case "blocked_no_client":
    case "blocked_no_channel":
    case "blocked_transport":
      return "warning"
    case "blocked_consent":
    case "failed":
      return "destructive"
    default:
      return "secondary"
  }
}

export function isConsentBlocked(status: TaskStatus): boolean {
  return status === "blocked_consent"
}

export function canCompleteTask(status: TaskStatus): boolean {
  return (
    status === "scheduled" ||
    status === "retry_scheduled" ||
    status === "task_created" ||
    status === "failed" ||
    status === "blocked_no_client" ||
    status === "blocked_no_channel" ||
    status === "blocked_transport"
  )
}

export function canCancelTask(status: TaskStatus): boolean {
  return (
    status === "scheduled" ||
    status === "retry_scheduled" ||
    status === "task_created" ||
    status === "failed" ||
    status === "blocked_consent" ||
    status === "blocked_no_client" ||
    status === "blocked_no_channel" ||
    status === "blocked_transport"
  )
}

export function canRetryTask(status: TaskStatus): boolean {
  return status === "failed" || status === "blocked_transport"
}

export function canResolveUnknown(status: TaskStatus): boolean {
  return status === "outcome_unknown"
}

export function formatDateTimeRu(iso?: string): string {
  if (!iso) return "—"
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString("ru-RU", {
    day: "2-digit",
    month: "2-digit",
    year: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  })
}

type OptionalParams = Record<string, JsonValue | undefined>

function cleanParams(params: OptionalParams): JsonObject {
  const out: JsonObject = {}
  for (const [key, value] of Object.entries(params)) {
    if (value !== undefined && value !== null && value !== "") {
      out[key] = value
    }
  }
  return out
}

export async function fetchRemindersOverview(organizationId?: string): Promise<RemindersOverview> {
  const res = await processingsApi.preview(
    SERVICE_REMINDERS_KEY,
    "overview",
    cleanParams({ organizationId }),
  )
  return OverviewResponseSchema.parse(res.data)
}

export async function fetchReminderTasks(params: OptionalParams): Promise<{ rows: ReminderTask[]; total: number }> {
  const res = await processingsApi.preview(SERVICE_REMINDERS_KEY, "tasks", cleanParams(params))
  return TasksResponseSchema.parse(res.data)
}

export async function fetchReminderAttempts(params: OptionalParams): Promise<{ rows: ReminderAttempt[]; total: number }> {
  const res = await processingsApi.preview(SERVICE_REMINDERS_KEY, "attempts", cleanParams(params))
  return AttemptsResponseSchema.parse(res.data)
}

export async function fetchReminderRules(organizationId?: string, kind?: string): Promise<ReminderRule[]> {
  const res = await processingsApi.preview(
    SERVICE_REMINDERS_KEY,
    "rules",
    cleanParams({ organizationId, kind }),
  )
  return RulesResponseSchema.parse(res.data).rows
}

export async function fetchReminderEmailAccounts(): Promise<EmailAccount[]> {
  const res = await processingsApi.preview(SERVICE_REMINDERS_KEY, "email_accounts", {})
  return EmailAccountsResponseSchema.parse(res.data).rows
}

export async function saveReminderRule(payload: OptionalParams): Promise<void> {
  await processingsApi.run(SERVICE_REMINDERS_KEY, "save_rule", cleanParams(payload))
}

export async function testReminderRule(payload: OptionalParams): Promise<RuleTestPreview> {
  const res = await processingsApi.preview(SERVICE_REMINDERS_KEY, "test_rule", cleanParams(payload))
  return RuleTestPreviewSchema.parse(res.data)
}

export async function syncRemindersQueue(organizationId?: string): Promise<void> {
  await processingsApi.run(SERVICE_REMINDERS_KEY, "sync", cleanParams({ organizationId }))
}

export async function completeReminderTask(taskId: string, version: number, note?: string): Promise<void> {
  await processingsApi.run(SERVICE_REMINDERS_KEY, "complete", cleanParams({ taskId, version, note }))
}

export async function cancelReminderTask(taskId: string, version: number, note?: string): Promise<void> {
  await processingsApi.run(SERVICE_REMINDERS_KEY, "cancel", cleanParams({ taskId, version, note }))
}

export async function retryReminderTask(taskId: string, version: number): Promise<void> {
  await processingsApi.run(SERVICE_REMINDERS_KEY, "retry", { taskId, version })
}

export async function resolveUnknownReminderTask(
  taskId: string,
  version: number,
  resolution: "confirm_sent" | "cancel" | "requeue_after_check",
  note: string,
): Promise<void> {
  await processingsApi.run(SERVICE_REMINDERS_KEY, "resolve_unknown", { taskId, version, resolution, note })
}

export async function setRecommendationRemindDate(
  recommendationId: string,
  remindOn: string | null,
  note?: string,
): Promise<void> {
  await processingsApi.run(SERVICE_REMINDERS_KEY, "set_recommendation_remind", {
    recommendationId,
    ...(remindOn ? { remindOn } : {}),
    ...(note ? { note } : {}),
  })
}

export async function completeVehicleService(payload: {
  vehicleId: string
  completedMileageKm?: number
  nextServiceDate?: string
  nextServiceMileage?: number
  nextServiceNote?: string
  note?: string
}): Promise<void> {
  await processingsApi.run(SERVICE_REMINDERS_KEY, "complete_service", cleanParams(payload))
}
