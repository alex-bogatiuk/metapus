import { readFileSync } from "node:fs"
import { join } from "node:path"
import { expect, test } from "@playwright/test"
import {
  ANALYTICS_REPORTS,
  canCancelTask,
  canCompleteTask,
  canResolveUnknown,
  canRetryTask,
  isConsentBlocked,
  OverviewResponseSchema,
  ReminderRuleSchema,
  ReminderTaskSchema,
  RuleTestPreviewSchema,
  taskStatusTone,
  type TaskStatus,
} from "../../configuration/automotive/lib/service-reminders"
import { automotiveNavigation } from "../../configuration/automotive/lib/navigation"
import { buildNavigation } from "../../lib/navigation"
import { tradeNavigation } from "../../configuration/trade/lib/navigation"

test("consent-blocked task cannot be completed or retried from UI without resolving consent", () => {
  expect(isConsentBlocked("blocked_consent")).toBe(true)
  expect(canCompleteTask("blocked_consent")).toBe(false)
  expect(canRetryTask("blocked_consent")).toBe(false)
  expect(canResolveUnknown("blocked_consent")).toBe(false)
  expect(canCancelTask("blocked_consent")).toBe(true)
  expect(taskStatusTone("blocked_consent")).toBe("destructive")
})

test("outcome_unknown task can only be reconciled explicitly and never auto-retried", () => {
  expect(canResolveUnknown("outcome_unknown")).toBe(true)
  expect(canRetryTask("outcome_unknown")).toBe(false)
  expect(canCompleteTask("outcome_unknown")).toBe(false)
  expect(canCancelTask("outcome_unknown")).toBe(false)
  expect(taskStatusTone("outcome_unknown")).toBe("warning")
})

test("retry is allowed only for confirmed pre-send failure or blocked transport", () => {
  const allStatuses: TaskStatus[] = [
    "scheduled", "claimed", "sending", "retry_scheduled",
    "sent", "task_created", "completed",
    "blocked_consent", "blocked_no_client", "blocked_no_channel", "blocked_transport",
    "superseded", "cancelled", "failed", "outcome_unknown",
  ]
  const retryable = allStatuses.filter(canRetryTask)
  expect(retryable).toEqual(["blocked_transport", "failed"])
})

test("Zod schemas validate reminder overview, task, rule, and dry-run preview payloads", () => {
  const overview = OverviewResponseSchema.parse({
    counts: {
      scheduled: 4,
      overdue: 1,
      taskCreated: 2,
      sent: 5,
      completed: 3,
      blockedConsent: 2,
      blockedOther: 1,
      failed: 0,
      outcomeUnknown: 1,
      cancelled: 2,
    },
    schedulingEnabled: true,
    externalEmailOnly: true,
  })
  expect(overview.counts.blockedConsent).toBe(2)

  const task = ReminderTaskSchema.parse({
    id: "01960000-0000-7000-8000-000000000001",
    ruleId: "01960000-0000-7000-8000-000000000002",
    ruleName: "Напоминание о записи",
    ruleVersion: 1,
    organizationId: "01960000-0000-7000-8000-000000000003",
    organization: "ООО Автосервис",
    kind: "visit",
    kindLabel: "Запись на визит",
    basisType: "resource_booking",
    basisId: "01960000-0000-7000-8000-000000000004",
    basisUrl: "/documents/resource-bookings/01960000-0000-7000-8000-000000000004",
    customerId: "01960000-0000-7000-8000-000000000005",
    customer: "Иванов И.И.",
    dossierUrl: "/processings/client_dossier?customer=01960000-0000-7000-8000-000000000005",
    channel: "email",
    channelLabel: "Email",
    deliveryMode: "client_email",
    scheduledFor: "2026-04-15T11:00:00Z",
    overdue: false,
    status: "blocked_consent",
    statusLabel: "Запрещено согласием",
    reasonCode: "consent_revoked",
    reasonMessage: "Согласие на отправку по Email отозвано",
    nextStep: "Обновите согласие клиента в досье",
    recipientMask: "i***@example.com",
    attemptNo: 1,
    transportRetries: 0,
    version: 2,
  })
  expect(task.dossierUrl).toContain("?customer=")

  const rule = ReminderRuleSchema.parse({
    id: "01960000-0000-7000-8000-000000000002",
    organizationId: "01960000-0000-7000-8000-000000000003",
    kind: "next_service",
    name: "ТО за 14 дней или 1000 км",
    enabled: true,
    timeZone: "Europe/Moscow",
    leadHours: 0,
    minLeadMinutes: 0,
    leadDays: 14,
    leadMileageKm: 1000,
    triggerMode: "either",
    deferIntervalDays: 0,
    urgentIntervalDays: 0,
    sendHour: 10,
    channel: "email",
    deliveryMode: "client_email",
    allowFallbackChannel: false,
    maxAttempts: 2,
    repeatEveryDays: 7,
    maxTransportRetries: 3,
    stopOnBooked: true,
    responsibleMode: "organization_managers",
    version: 1,
  })
  expect(rule.leadMileageKm).toBe(1000)

  const preview = RuleTestPreviewSchema.parse({
    kind: "visit",
    wouldSchedule: true,
    scheduledFor: "2026-04-15T11:00:00Z",
    scheduledLocal: "15.04.2026 14:00 (Europe/Moscow)",
    timeZone: "Europe/Moscow",
    triggerReason: "before_visit",
    effectiveChannel: "email",
    deliveryMode: "client_email",
    consentStatus: "granted",
    transportReady: true,
    subject: "Напоминание о записи",
    body: "Ждём вас 16.04.2026",
    basisLabel: "Запись № RB-1",
    externalSent: false,
  })
  expect(preview.externalSent).toBe(false)
})

test("automotive navigation registers reminders processing and all 5 service analytics reports cleanly", () => {
  const { sections, commands } = buildNavigation([tradeNavigation, automotiveNavigation])
  const allItems = sections.flatMap((s) => s.groups).flatMap((g) => g.items)
  const allEntityKeys = allItems.map((i) => i.entityKey)
  const allUrls = allItems.map((i) => i.url)
  const cmdUrls = commands.map((c) => c.url)

  expect(allEntityKeys).toContain("processing:service_reminders")
  expect(cmdUrls).toContain("/processings/service_reminders")

  for (const report of ANALYTICS_REPORTS) {
    const url = `/reports/${report.key}`
    expect(allUrls, `navigation item for ${report.key}`).toContain(url)
    expect(cmdUrls, `command palette item for ${report.key}`).toContain(url)
  }

  for (const section of sections) {
    const urls = section.groups.flatMap((g) => g.items).map((i) => i.url ?? i.entityKey)
    const unique = new Set(urls)
    expect(urls.length, `no duplicate entries in section ${section.title}`).toBe(unique.size)
  }
})

test("QA regressions: reminder links check :run permission and dry-run uses singular /document/resource-booking", () => {
  const autoDir = join(__dirname, "..", "..", "configuration", "automotive", "components")
  for (const file of ["client-dossier.tsx", "service-appointments.tsx", "recommendation-list.tsx", "service-reminders.tsx"]) {
    const src = readFileSync(join(autoDir, file), "utf8")
    expect(src, `${file} must not check non-existent processing:service_reminders:overview`).not.toContain("service_reminders:overview")
    expect(src, `${file} must not check non-existent :overview via SERVICE_REMINDERS_KEY`).not.toContain("SERVICE_REMINDERS_KEY}:overview")
  }
  const remindersSrc = readFileSync(join(autoDir, "service-reminders.tsx"), "utf8")
  expect(remindersSrc).toContain('apiEndpoint="/document/resource-booking"')
  expect(remindersSrc).not.toContain('apiEndpoint="/document/resource-bookings"')
})
