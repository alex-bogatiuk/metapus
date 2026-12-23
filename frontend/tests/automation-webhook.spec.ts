import { expect, test, type Page } from "@playwright/test"
import { resolve } from "node:path"
import { INITIAL_RULE_STATE } from "@/lib/automation-rule-form"
import { jsonObjectSchema, type JsonObject } from "@/lib/json-value"
import { commonAPIResponse, erpUser, ids, installSession, json } from "./helpers"

const admin = { ...erpUser, isAdmin: true }
const timestamp = "2026-01-01T00:00:00Z"
const token = "mwh_" + "a".repeat(43)
const nextToken = "mwh_" + "b".repeat(43)
const rulePath = `/admin/automation-rules/${ids.wallet}`
const channel = {
  id: ids.address, name: "Test channel", accountId: ids.merchant, accountType: "telegram", destination: { chat_id: "123" },
  isActive: true, deletionMark: false, version: 1, ruleCount: 1, createdAt: timestamp, updatedAt: timestamp,
}

async function setup(page: Page, savedWebhook = false) {
  await installSession(page, admin)
  // Exercise the real Monaco editors without depending on the external CDN.
  const monaco = resolve(process.cwd(), "node_modules/monaco-editor/min/vs")
  await page.route("https://cdn.jsdelivr.net/npm/monaco-editor@*/min/vs/**", async route => {
    const path = new URL(route.request().url()).pathname.split("/min/vs/")[1]
    await route.fulfill({ path: resolve(monaco, path), headers: { "Access-Control-Allow-Origin": "*" } })
  })
  let rule: JsonObject = {
    id: ids.wallet, name: "Webhook example", triggerType: "entity_event", eventType: "posted", targetEntities: [],
    reactionType: "generate_report", messageFormat: "text", notifSeverity: "info", actionTemplate: INITIAL_RULE_STATE.actionTemplate,
    conditionCel: INITIAL_RULE_STATE.conditionCel, priority: 50, maxRetries: 3, cooldownSeconds: 0,
    isActive: true, executionCount: 0, errorCount: 0, deletionMark: false, version: 1, createdAt: timestamp, updatedAt: timestamp,
    reportConfig: { executorUserId: ids.user, datasetKey: "journal", periodType: "today" },
    subscribers: [{ id: ids.token, ruleId: ids.wallet, subscriberType: "channel", channelId: channel.id, deliveryMethod: "push", idx: 1 }],
  }
  if (savedWebhook) {
    rule.triggerType = "incoming_webhook"
    rule.eventType = "incoming_webhook"
    rule.reactionType = "notify"
    rule.webhookTokenIssuedAt = timestamp
    rule.actionTemplate = "{{ json .doc }}"
    delete rule.conditionCel
    delete rule.reportConfig
  }
  let issues = 0
  let updates = 0
  let rejectNextUpdate = false
  let tested: JsonObject | null = null
  await page.route("**/api/v1/**", async route => {
    const path = new URL(route.request().url()).pathname
    const method = route.request().method()
    if (path === "/api/v1/auth/me/permissions") return json(route, { items: ["system:admin"] })
    if (path === "/api/v1/system/automation-channels") return json(route, [channel])
    if (path === "/api/v1/system/automation-meta/datasets") return json(route, [{ key: "journal", name: "Журнал" }])
    if (path === "/api/v1/system/automation-rules") {
      if (method === "GET") return json(route, [rule])
    }
    if (path === "/api/v1/system/automation-rules/test") {
      tested = jsonObjectSchema.parse(route.request().postDataJSON())
      return json(route, { conditionMatched: true, renderedPayload: "Rendered" })
    }
    if (path === `/api/v1/system/automation-rules/${ids.wallet}/webhook-token`) {
      expect(rule.triggerType).toBe("incoming_webhook")
      rule.webhookTokenIssuedAt = timestamp
      issues++
      return json(route, { token: issues === 1 ? token : nextToken, issuedAt: timestamp })
    }
    if (path === `/api/v1/system/automation-rules/${ids.wallet}`) {
      if (method === "GET") return json(route, rule)
      if (method === "PUT") {
        const body = jsonObjectSchema.parse(route.request().postDataJSON())
        expect(body).not.toHaveProperty("webhookTokenIssuedAt")
        expect(JSON.stringify(body)).not.toContain("mwh_")
        updates++
        if (rejectNextUpdate) {
          rejectNextUpdate = false
          return json(route, { code: "CONCURRENT_MODIFICATION", message: "Правило изменено другим пользователем" }, 409)
        }
        const subscribers = Array.isArray(body.subscribers) ? body.subscribers.map(sub => ({
          ...Object.fromEntries(Object.entries(jsonObjectSchema.parse(sub)).filter(([, value]) => value !== null)),
          id: ids.token, ruleId: ids.wallet,
        })) : []
        rule = { ...rule, ...body, subscribers, version: Number(rule.version) + 1 }
        if (body.triggerType !== "incoming_webhook") delete rule.webhookTokenIssuedAt
        if (body.reactionType !== "generate_report") delete rule.reportConfig
        else rule.reportConfig = { ...jsonObjectSchema.parse(body.reportConfig), executorUserId: ids.user }
        if (!body.conditionCel) delete rule.conditionCel
        return json(route, rule)
      }
    }
    const common = commonAPIResponse(path, admin)
    return json(route, common ?? { items: [] })
  })
  return {
    issues: () => issues,
    updates: () => updates,
    rejectNextUpdate: () => { rejectNextUpdate = true },
    tested: () => tested,
  }
}

async function trigger(page: Page, name: string) {
  await page.getByLabel("Тип триггера *").click()
  await page.getByRole("option", { name: new RegExp(name) }).click()
}

async function testTemplate(page: Page, read: () => JsonObject | null, condition: string | undefined, template: string, webhook: boolean) {
  const response = page.waitForResponse(r => r.url().endsWith("/system/automation-rules/test") && r.request().method() === "POST")
  await page.getByRole("button", { name: "Тест шаблона" }).click()
  await response
  const actual = read()
  expect(actual?.conditionCel).toBe(condition)
  expect(actual?.actionTemplate).toBe(template)
  if (webhook) expect(actual?.payload).toMatchObject({ action: "incoming_webhook", entityType: "automation_webhook", doc: { alert: "example" } })
  await expect(page.getByRole("button", { name: "Тест шаблона" })).toBeEnabled()
}

test("webhook trigger, issuance, rotation and save", async ({ page }) => {
  test.setTimeout(60_000)
  const fixture = await setup(page)
  await page.goto(rulePath)
  await expect(page.getByLabel("Наименование *")).toHaveValue("Webhook example")
  await expect(page.getByLabel("Тип действия *")).toContainText("Сформировать отчёт")
  await trigger(page, "Входящий webhook")
  await expect(page.getByLabel("Тип действия *")).toContainText("Уведомление")
  await expect(page.getByText("Сохраните правило, чтобы получить адрес и токен")).toBeVisible()
  await expect(page.getByLabel("Адрес webhook")).toHaveCount(0)
  await testTemplate(page, fixture.tested, undefined, "{{ json .doc }}", true)
  await page.getByLabel("Тип действия *").click()
  await expect(page.getByRole("option", { name: /Сформировать отчёт/ })).toHaveAttribute("data-disabled", "")
  await page.keyboard.press("Escape")
  await trigger(page, "По событию документа")
  await testTemplate(page, fixture.tested, undefined, INITIAL_RULE_STATE.actionTemplate, false)
  const condition = page.locator(".monaco-editor").filter({ has: page.getByLabel(/Условие выполнения \(CEL\)/) })
  await condition.locator(".view-lines").click()
  await page.keyboard.press("Control+a")
  await page.keyboard.insertText("doc.alert == 'firing'")
  await trigger(page, "Входящий webhook")
  await testTemplate(page, fixture.tested, "doc.alert == 'firing'", "{{ json .doc }}", true)
  await page.getByRole("button", { name: "Записать", exact: true }).click()
  await expect(page.getByLabel("Адрес webhook")).toHaveValue(`${new URL(page.url()).origin}/api/v1/hooks/automations/e2e-tenant/${ids.wallet}`)
  await expect(page.getByText("Токен не выпущен")).toBeVisible()
  await page.getByRole("button", { name: "Выпустить токен", exact: true }).click()
  await expect(page.getByLabel("Токен webhook")).toHaveValue(token)
  await expect(page.getByText(/Токен выпущен/)).toBeVisible()
  const name = page.getByLabel("Наименование *")
  const save = page.getByRole("button", { name: "Записать", exact: true })
  const updatesBefore = fixture.updates()
  await name.fill("")
  await save.click()
  await expect(page.getByText("Укажите наименование", { exact: true })).toBeVisible()
  await expect(page.getByLabel("Токен webhook")).toHaveValue(token)
  expect(fixture.updates()).toBe(updatesBefore)

  await name.fill("Webhook example")
  fixture.rejectNextUpdate()
  const conflict = page.waitForResponse(r => r.url().endsWith(`/system/automation-rules/${ids.wallet}`) && r.request().method() === "PUT" && r.status() === 409)
  await save.click()
  await conflict
  await expect(page.getByText("Правило изменено другим пользователем", { exact: true })).toBeVisible()
  await expect(save).toBeEnabled()
  await expect(page.getByLabel("Токен webhook")).toHaveValue(token)
  expect(fixture.updates()).toBe(updatesBefore + 1)

  await save.click()
  await expect(save).toBeEnabled()
  await expect(page.getByLabel("Токен webhook")).toHaveCount(0)
  expect(fixture.updates()).toBe(updatesBefore + 2)
  await page.getByRole("button", { name: "Выпустить новый токен", exact: true }).click()
  const confirm = page.getByRole("alertdialog")
  await expect(confirm.getByText(/будет получать 401/)).toBeVisible()
  expect(fixture.issues()).toBe(1)
  await confirm.getByRole("button", { name: "Выпустить новый токен" }).click()
  await expect(page.getByLabel("Токен webhook")).toHaveValue(nextToken)
  const storage = await page.evaluate(() => JSON.stringify([Object.entries(localStorage), Object.entries(sessionStorage)]))
  expect(storage).not.toContain(token)
  expect(storage).not.toContain(nextToken)
  expect(page.url()).not.toContain(nextToken)
  await trigger(page, "По событию документа")
  await trigger(page, "Входящий webhook")
  await expect(page.getByLabel("Токен webhook")).toHaveCount(0)
  await expect(page.getByText(/Токен выпущен/)).toBeVisible()
  await page.reload()
  await expect(page.getByLabel("Адрес webhook")).toBeVisible()
  await expect(page.getByText(/Токен выпущен/)).toBeVisible()
  await expect(page.getByLabel("Токен webhook")).toHaveCount(0)
  await trigger(page, "По событию документа")
  await page.getByRole("button", { name: "Записать", exact: true }).click()
  await expect(page.getByRole("button", { name: "Записать", exact: true })).toBeEnabled()
  await expect(page.getByLabel("Адрес webhook")).toHaveCount(0)
  await trigger(page, "Входящий webhook")
  await expect(page.getByText("Сохраните правило, чтобы получить адрес и токен")).toBeVisible()
  await page.getByRole("button", { name: "Записать", exact: true }).click()
  await expect(page.getByText("Токен не выпущен")).toBeVisible()
})

test("new and copied incoming webhook rules have no saved credentials", async ({ page }) => {
  await setup(page, true)
  await page.goto(`/admin/automation-rules/new?copyFrom=${ids.wallet}`)
  await expect(page.getByLabel("Наименование *")).toHaveValue("Webhook example")
  await expect(page.getByText("Сохраните правило, чтобы получить адрес и токен")).toBeVisible()
  await expect(page.getByLabel("Адрес webhook")).toHaveCount(0)
  await expect(page.getByText(/Токен выпущен/)).toHaveCount(0)
})

test("unsaved new rule shows the save hint", async ({ page }) => {
  await setup(page)
  await page.goto("/admin/automation-rules/new")
  await trigger(page, "Входящий webhook")
  await expect(page.getByText("Сохраните правило, чтобы получить адрес и токен")).toBeVisible()
  await expect(page.getByLabel("Адрес webhook")).toHaveCount(0)
  await expect(page.getByRole("button", { name: "Выпустить токен" })).toHaveCount(0)
})

test("the schedule dialog saves its dates and day step", async ({ page }) => {
  await setup(page)
  await page.goto(rulePath)
  await trigger(page, "По расписанию")
  const schedule = page.getByRole("button", { name: /каждый день; в 09:00:00/ })
  await schedule.click()
  const dialog = page.getByRole("dialog", { name: "Расписание" })
  await dialog.getByLabel("Повторять каждые:").fill("3")
  await expect(dialog.getByLabel("Дата начала:")).not.toHaveValue("")
  await dialog.getByLabel("Дата начала:").fill("20.12.2026")
  await dialog.getByLabel("Дата окончания:").fill("19.12.2026")
  await dialog.getByLabel("Дата окончания:").press("Tab")
  await expect(dialog.getByRole("alert")).toHaveText("Дата окончания раньше даты начала")
  await expect(dialog.getByRole("button", { name: "OK" })).toBeDisabled()
  await dialog.getByLabel("Дата окончания:").fill("31.12.2099")
  await dialog.getByLabel("Дата окончания:").press("Tab")
  await dialog.getByRole("button", { name: "OK" }).click()
  await expect(dialog).toBeHidden()

  const saved = page.waitForResponse(r => r.url().endsWith(`/system/automation-rules/${ids.wallet}`) && r.request().method() === "PUT")
  await page.getByRole("button", { name: "Записать", exact: true }).click()
  expect((await saved).request().postDataJSON()).toMatchObject({
    eventType: "cron:0 0 9 * * *", schedulePeriod: { startDate: "2026-12-20", endDate: "2099-12-31", everyDays: 3 },
    actionTemplate: "{{ .doc.ruleName }}: {{ .doc.date }} {{ .doc.time }}",
  })
  await expect(page.getByRole("button", { name: "Записать", exact: true })).toBeEnabled()
  await page.reload()
  await page.getByRole("button", { name: /каждые 3 дн.; в 09:00:00; начиная с 20.12.2026; до 31.12.2099 включительно/ }).click()
  await expect(dialog.getByLabel("Дата окончания:")).toHaveValue("31.12.2099")
  await expect(dialog.getByLabel("Повторять каждые:")).toHaveValue("3")
})

test("the schedule dialog saves a repeat within the day", async ({ page }) => {
  await setup(page)
  await page.goto(rulePath)
  await trigger(page, "По расписанию")
  await page.getByRole("button", { name: /каждый день; в 09:00:00/ }).click()
  const dialog = page.getByRole("dialog", { name: "Расписание" })
  await dialog.getByRole("tab", { name: "Дневное" }).click()
  await dialog.getByLabel("Повторять в течение дня").click()
  await dialog.getByLabel("Начало повтора: минуты").fill("30")
  await dialog.getByLabel("Интервал повтора, минут").fill("90")
  await dialog.getByLabel("Конец повтора: часы").fill("9")
  await expect(dialog.getByText("Время окончания должно быть позже времени начала")).toBeVisible()
  await expect(dialog.getByRole("button", { name: "OK" })).toBeDisabled()
  await dialog.getByLabel("Конец повтора: часы").fill("18")
  await dialog.getByRole("button", { name: "OK" }).click()

  const saved = page.waitForResponse(r => r.url().endsWith(`/system/automation-rules/${ids.wallet}`) && r.request().method() === "PUT")
  await page.getByRole("button", { name: "Записать", exact: true }).click()
  expect((await saved).request().postDataJSON()).toMatchObject({
    eventType: "cron:0 30 9 * * *", schedulePeriod: { everyDays: 1, dayRepeat: { everyMinutes: 90, until: "18:00:00" } },
  })
  await expect(page.getByRole("button", { name: "Записать", exact: true })).toBeEnabled()
  await page.reload()
  await page.getByRole("button", { name: /каждый день; с 09:30:00 по 18:00:00; каждые 90 мин./ }).click()
  await dialog.getByRole("tab", { name: "Дневное" }).click()
  await expect(dialog.getByLabel("Интервал повтора, минут")).toHaveValue("90")
  await expect(dialog.getByLabel("Начало повтора: минуты")).toHaveValue("30")
})
