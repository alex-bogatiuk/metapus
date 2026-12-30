import { expect, test, type Page } from "@playwright/test"
import { commonAPIResponse, erpUser, ids, installSession, json } from "./helpers"
import type { JsonObject } from "@/lib/json-value"
import type { ProcessingMetadataResponse } from "@/types/generated/http-contracts"

const REMINDERS_KEY = "service_reminders"
const REMINDERS_PATH = "/processings/" + REMINDERS_KEY

const remindersMeta: ProcessingMetadataResponse = {
  key: REMINDERS_KEY,
  label: "Напоминания сервиса",
  description: "Правила, очередь и журнал доставки напоминаний СТО.",
  subsystem: "Продажи",
  url: REMINDERS_PATH,
  fields: [],
  tableParts: [],
  type: "processing",
  permission: `processing:${REMINDERS_KEY}:run`,
  commands: [
    "overview",
    "tasks",
    "attempts",
    "rules",
    "email_accounts",
    "test_rule",
    "save_rule",
    "sync",
    "complete",
    "cancel",
    "retry",
    "resolve_unknown",
    "set_recommendation_remind",
    "complete_service",
  ].map((key) => {
    const preview = ["overview", "tasks", "attempts", "rules", "email_accounts", "test_rule"].includes(key)
    return {
      key,
      label: key,
      mode: preview ? "view" : "sync",
      preview,
      sensitive: false,
      permission: `processing:${REMINDERS_KEY}:${preview ? "run" : key}`,
    }
  }),
}

const ORG_ID = "01960000-0000-7000-8000-000000000010"
const RULE_ID = "01960000-0000-7000-8000-000000000020"
const ACCOUNT_ID = "01960000-0000-7000-8000-000000000030"
const BOOKING_ID = "01960000-0000-7000-8000-000000000040"
const TASK_CONSENT_ID = "01960000-0000-7000-8000-000000000051"
const TASK_UNKNOWN_ID = "01960000-0000-7000-8000-000000000052"
const TASK_SCHED_ID = "01960000-0000-7000-8000-000000000053"
const CUSTOMER_OK = "01960000-0000-7000-8000-000000000061"
const CUSTOMER_BLK = "01960000-0000-7000-8000-000000000062"
const VEHICLE_ID = "01960000-0000-7000-8000-000000000071"

async function setupRemindersApp(page: Page) {
  const permissions = [
    `processing:${REMINDERS_KEY}:run`,
    `processing:${REMINDERS_KEY}:save_rule`,
    `processing:${REMINDERS_KEY}:sync`,
    `processing:${REMINDERS_KEY}:complete`,
    `processing:${REMINDERS_KEY}:cancel`,
    `processing:${REMINDERS_KEY}:retry`,
    `processing:${REMINDERS_KEY}:resolve_unknown`,
    `processing:${REMINDERS_KEY}:set_recommendation_remind`,
    `processing:${REMINDERS_KEY}:complete_service`,
    "report:automotive-service-conversion:read",
    "report:automotive-repeat-clients:read",
    "report:automotive-lost-clients:read",
    "report:automotive-refusal-reasons:read",
    "report:automotive-time-in-states:read",
  ]
  const user = {
    ...erpUser,
    isAdmin: false,
    roles: [{ id: ids.user, name: "Менеджер", isSystem: true, code: "manager" }],
  }
  const calls: Array<{ command: string; body: JsonObject }> = []
  const errors: string[] = []
  page.on("pageerror", (e) => errors.push(e.message))
  await installSession(page, user)

  let unknownResolved = false

  await page.route("**/api/v1/**", async (route) => {
    const req = route.request()
    const url = new URL(req.url())
    const path = url.pathname.replace(/^\/api\/v1/, "")

    if (path === "/auth/me/permissions") return json(route, { items: permissions })
    if (path === "/options") return json(route, [{ key: "auto_service", enabled: true }, { key: "resource_scheduling", enabled: true }, { key: "work_orders", enabled: true }])
    if (path === "/processings") return json(route, [remindersMeta])
    if (path === `/processings/${REMINDERS_KEY}`) return json(route, remindersMeta)
    if (path === "/document/resource-booking/lookup") {
      return json(route, { items: [{ id: BOOKING_ID, name: "БР-2026-00001" }] })
    }

    if (path === `/processings/${REMINDERS_KEY}/commands/overview/preview`) {
      return json(route, {
        message: "Сводка",
        data: {
          counts: {
            scheduled: 1,
            overdue: 0,
            taskCreated: 0,
            sent: 1,
            completed: 0,
            blockedConsent: 1,
            blockedOther: 0,
            failed: 0,
            outcomeUnknown: unknownResolved ? 0 : 1,
            cancelled: 0,
          },
          schedulingEnabled: true,
          externalEmailOnly: true,
        },
      })
    }

    if (path === `/processings/${REMINDERS_KEY}/commands/tasks/preview`) {
      return json(route, {
        message: "Очередь",
        data: {
          total: 3,
          rows: [
            {
              id: TASK_CONSENT_ID,
              ruleId: RULE_ID,
              ruleName: "Напоминание о записи за 24 ч",
              ruleVersion: 1,
              organizationId: ORG_ID,
              organization: "ООО Автосервис",
              kind: "visit",
              kindLabel: "Запись на визит",
              basisType: "resource_booking",
              basisId: BOOKING_ID,
              basisUrl: `/processings/service_appointments?bookingId=${BOOKING_ID}`,
              customerId: CUSTOMER_BLK,
              customer: "Морозов Пётр (без согласия)",
              dossierUrl: `/processings/client_dossier?customer=${CUSTOMER_BLK}`,
              vehicleId: VEHICLE_ID,
              vehicle: "Kia Rio · В202ВВ77",
              channel: "email",
              channelLabel: "Email",
              deliveryMode: "client_email",
              scheduledFor: "2027-01-01T09:00:00Z",
              overdue: false,
              status: "blocked_consent",
              statusLabel: "Запрещено согласием",
              reasonCode: "consent_missing",
              reasonMessage: "Нет согласия клиента на отправку по Email",
              nextStep: "Получите согласие клиента в досье",
              recipientMask: "mo***@example.test",
              snapshotSummary: "Запись № БР-2026-00002",
              attemptNo: 1,
              transportRetries: 0,
              version: 1,
            },
            {
              id: TASK_UNKNOWN_ID,
              ruleId: RULE_ID,
              ruleName: "Напоминание о записи за 24 ч",
              ruleVersion: 1,
              organizationId: ORG_ID,
              organization: "ООО Автосервис",
              kind: "visit",
              kindLabel: "Запись на визит",
              basisType: "resource_booking",
              basisId: BOOKING_ID,
              basisUrl: `/processings/service_appointments?bookingId=${BOOKING_ID}`,
              customerId: CUSTOMER_OK,
              customer: "Соколов Иван",
              dossierUrl: `/processings/client_dossier?customer=${CUSTOMER_OK}`,
              vehicleId: VEHICLE_ID,
              vehicle: "VW Golf VII · А101АА77",
              channel: "email",
              channelLabel: "Email",
              deliveryMode: "client_email",
              scheduledFor: "2027-01-01T11:00:00Z",
              overdue: false,
              status: unknownResolved ? "sent" : "outcome_unknown",
              statusLabel: unknownResolved ? "Передано в SMTP" : "Требует сверки",
              reasonCode: unknownResolved ? "confirmed_sent" : "smtp_outcome_unknown",
              reasonMessage: unknownResolved ? "Подтверждено сверкой" : "Потерян ответ SMTP после передачи DATA",
              nextStep: unknownResolved ? "" : "Сверьте факт отправки на почтовом сервере",
              recipientMask: "so***@example.test",
              snapshotSummary: "Запись № БР-2026-00001",
              attemptNo: 1,
              transportRetries: 0,
              version: unknownResolved ? 2 : 1,
            },
            {
              id: TASK_SCHED_ID,
              ruleId: RULE_ID,
              ruleName: "Напоминание о записи за 24 ч",
              ruleVersion: 1,
              organizationId: ORG_ID,
              organization: "ООО Автосервис",
              kind: "visit",
              kindLabel: "Запись на визит",
              basisType: "resource_booking",
              basisId: BOOKING_ID,
              basisUrl: `/processings/service_appointments?bookingId=${BOOKING_ID}`,
              customerId: CUSTOMER_OK,
              customer: "Соколов Иван",
              dossierUrl: `/processings/client_dossier?customer=${CUSTOMER_OK}`,
              vehicleId: VEHICLE_ID,
              vehicle: "VW Golf VII · А101АА77",
              channel: "email",
              channelLabel: "Email",
              deliveryMode: "client_email",
              scheduledFor: "2027-01-02T11:00:00Z",
              overdue: false,
              status: "scheduled",
              statusLabel: "Запланировано",
              recipientMask: "so***@example.test",
              snapshotSummary: "Запись № БР-2026-00001 (перенос)",
              attemptNo: 1,
              transportRetries: 0,
              version: 1,
            },
          ],
        },
      })
    }

    if (path === `/processings/${REMINDERS_KEY}/commands/attempts/preview`) {
      return json(route, {
        message: "Журнал",
        data: {
          total: 1,
          rows: [
            {
              id: "01960000-0000-7000-8000-000000000081",
              taskId: TASK_SCHED_ID,
              organizationId: ORG_ID,
              organization: "ООО Автосервис",
              attemptSeq: 1,
              channel: "email",
              transport: "smtp_email",
              status: "sent",
              reasonCode: "smtp_ok",
              reasonMessage: "Письмо передано почтовому серверу (SMTP 250 OK)",
              recipientMask: "so***@example.test",
              emailAccountId: ACCOUNT_ID,
              startedAt: "2026-12-30T10:00:00Z",
              finishedAt: "2026-12-30T10:00:01Z",
              taskSummary: "ТО: VW Golf VII (А101АА77)",
            },
          ],
        },
      })
    }

    if (path === `/processings/${REMINDERS_KEY}/commands/rules/preview`) {
      return json(route, {
        message: "Правила",
        data: {
          rows: [
            {
              id: RULE_ID,
              organizationId: ORG_ID,
              organization: "ООО Автосервис",
              kind: "visit",
              name: "Напоминание о записи за 24 ч",
              enabled: true,
              timeZone: "Europe/Moscow",
              leadHours: 24,
              minLeadMinutes: 15,
              leadDays: 0,
              leadMileageKm: 0,
              triggerMode: "either",
              deferIntervalDays: 0,
              urgentIntervalDays: 0,
              sendHour: 10,
              channel: "email",
              deliveryMode: "client_email",
              emailAccountId: ACCOUNT_ID,
              emailAccountName: "СТО Почта (STARTTLS)",
              allowFallbackChannel: false,
              fallbackChannel: "",
              maxAttempts: 1,
              repeatEveryDays: 0,
              maxTransportRetries: 3,
              stopOnBooked: true,
              responsibleMode: "document_advisor",
              subjectTemplate: "",
              bodyTemplate: "",
              version: 1,
            },
          ],
        },
      })
    }

    if (path === `/processings/${REMINDERS_KEY}/commands/email_accounts/preview`) {
      return json(route, {
        message: "Аккаунты",
        data: { rows: [{ id: ACCOUNT_ID, name: "СТО Почта (STARTTLS)", from: "service@sto.local", isActive: true, status: "active" }] },
      })
    }

    if (path === `/processings/${REMINDERS_KEY}/commands/test_rule/preview`) {
      const body = (req.postDataJSON() ?? {}) as JsonObject
      calls.push({ command: "test_rule", body })
      return json(route, {
        message: "Проверка",
        data: {
          ruleId: RULE_ID,
          kind: "visit",
          wouldSchedule: true,
          scheduledFor: "2027-01-02T11:00:00Z",
          scheduledLocal: "02.01.2027 14:00 (Europe/Moscow)",
          timeZone: "Europe/Moscow",
          triggerReason: "before_visit",
          effectiveChannel: "email",
          deliveryMode: "client_email",
          consentStatus: "allowed",
          recipientMask: "so***@example.test",
          transportReady: true,
          subject: "Напоминание о визите в сервис 03.01.2027 в 14:00",
          body: "Здравствуйте, Соколов Иван! Напоминаем о записи БР-2026-00001.",
          basisLabel: body.bookingId ? "Запись № БР-2026-00001" : "Синтетический пример через 48 ч",
          externalSent: false,
        },
      })
    }

    if (path === `/processings/${REMINDERS_KEY}/commands/resolve_unknown/run`) {
      const body = (req.postDataJSON() ?? {}) as JsonObject
      calls.push({ command: "resolve_unknown", body })
      unknownResolved = true
      return json(route, { result: { message: "Сверка сохранена" } })
    }

    const common = commonAPIResponse(path)
    if (common !== undefined) return json(route, common)
    return json(route, { items: [] })
  })

  return { calls, errors }
}

test("service reminders UI enforces consent block without bypass, supports dry-run test and outcome_unknown reconciliation", async ({ page }) => {
  const { calls, errors } = await setupRemindersApp(page)

  await page.goto(REMINDERS_PATH)
  await expect(page.getByRole("heading", { name: "Напоминания сервиса" }).last()).toBeVisible()

  // All 5 analytics report shortcuts are visible for manager.
  for (const label of [
    "Конверсия автосервиса",
    "Повторные клиенты СТО",
    "Потерянные клиенты СТО",
    "Причины отказов СТО",
    "Время в состояниях СТО",
  ]) {
    await expect(page.getByRole("link", { name: label })).toBeVisible()
  }

  // Consent-blocked row shows clear reason + dossier link and NO complete/retry/send bypass buttons.
  const consentRow = page.getByRole("row", { name: /Морозов Пётр/ })
  await expect(consentRow).toContainText("Запрещено согласием")
  await expect(consentRow.getByRole("link", { name: /Проверить согласия в досье/ })).toBeVisible()
  await expect(consentRow.getByRole("button", { name: /Обработано|Повторить/ })).toHaveCount(0)

  // outcome_unknown row has explicit "Сверить" workflow (never blind retry).
  const unknownRow = page.getByRole("row", { name: /Потерян ответ SMTP/ })
  await expect(unknownRow.getByRole("button", { name: /Повторить/ })).toHaveCount(0)
  await unknownRow.getByRole("button", { name: /Сверить/ }).click()
  const reconcileDialog = page.getByRole("dialog")
  await expect(reconcileDialog).toContainText("Сверка отправки с неизвестным исходом")
  await reconcileDialog.getByLabel(/Основание сверки/).fill("Проверено на SMTP сервере: письмо ушло")
  await reconcileDialog.getByRole("button", { name: /Зафиксировать сверку|Подтвердить/ }).click()
  await expect(reconcileDialog).toBeHidden()
  expect(calls.some((c) => c.command === "resolve_unknown" && c.body.resolution === "confirm_sent")).toBe(true)

  // Delivery attempts tab masks recipient email address.
  await page.getByRole("tab", { name: /Журнал доставки/ }).click()
  await expect(page.getByText("so***@example.test")).toBeVisible()
  await expect(page.getByText("sokolov.ok@example.test")).toHaveCount(0)

  // Rules tab dry-run preview does not send externally.
  await page.getByRole("tab", { name: /Правила и проверка/ }).click()
  await page.getByRole("button", { name: /Проверить/ }).click()
  const testDialog = page.getByRole("dialog")
  await expect(testDialog).toContainText("Внешняя отправка не выполнялась")
  await expect(testDialog).toContainText("Напоминание о визите в сервис 03.01.2027")
  await testDialog.getByRole("button", { name: "Закрыть" }).first().click()

  expect(errors).toEqual([])
})
