import { expect, test, type Locator, type Page } from "@playwright/test"
import { INITIAL_RULE_STATE } from "@/lib/automation-rule-form"
import type { EntityMetadata, EntitySummary } from "@/lib/schemas/metadata"
import { commonAPIResponse, erpUser, ids, installSession, json } from "./helpers"

const admin = { ...erpUser, isAdmin: true }
const timestamp = "2026-01-01T00:00:00Z"
const receipt = {
  key: "goods_receipt", name: "GoodsReceipt", type: "document", routePrefix: "goods-receipts",
  presentation: { singular: "Поступление", plural: "Поступления" },
} satisfies EntitySummary
const receiptMeta = {
  ...receipt,
  fields: [{ name: "totalAmount", label: "Сумма", type: "money" }, { name: "posted", label: "Проведён", type: "boolean" }],
  tableParts: [{ name: "lines", label: "Товары", columns: [] }],
} satisfies EntityMetadata
const rule = {
  id: ids.wallet, name: "Rule", triggerType: "entity_event", eventType: "posted", targetEntities: [receipt.key],
  reactionType: "notify", messageFormat: "text", notifSeverity: "info", actionTemplate: "<b>{{ .action }}</b>",
  conditionCel: INITIAL_RULE_STATE.conditionCel, priority: 50, maxRetries: 3, cooldownSeconds: 0, isActive: true,
  executionCount: 0, errorCount: 0, deletionMark: false, version: 1, createdAt: timestamp, updatedAt: timestamp, subscribers: [],
}
const profile = {
  id: ids.wallet, code: "PROFILE", name: "Profile", description: "", isSystem: false,
  createdAt: timestamp, updatedAt: timestamp, userCount: 0, dimensions: {}, fieldPolicies: [], policyRules: [],
}

/** Serves the pages and records what an editor must never cause. */
async function setup(page: Page) {
  const foreign: string[] = []
  const problems: string[] = []
  page.on("request", request => {
    const url = new URL(request.url())
    if (url.protocol.startsWith("http") && url.hostname !== "localhost") foreign.push(request.url())
  })
  page.on("console", message => {
    // Monaco warns when it has to run a language service on the main thread.
    if (/Content Security Policy|web worker/i.test(message.text())) problems.push(message.text())
  })
  page.on("pageerror", error => problems.push(error.message))
  await installSession(page, admin)
  await page.route("**/api/v1/**", async route => {
    const path = new URL(route.request().url()).pathname
    if (path === "/api/v1/auth/me/permissions") return json(route, { items: ["system:admin"] })
    if (path === "/api/v1/meta/entities") return json(route, [receipt])
    if (path === `/api/v1/meta/${receipt.key}`) return json(route, receiptMeta)
    if (path === `/api/v1/security/rules/fields/${receipt.key}`) return json(route, { fields: receiptMeta.fields, sample: { posted: true } })
    if (path === `/api/v1/security/profiles/${ids.wallet}`) return json(route, profile)
    if (path === `/api/v1/system/automation-rules/${ids.wallet}`) return json(route, rule)
    if (/^\/api\/v1\/system\/(automation-channels|automation-meta\/datasets)$/.test(path)) return json(route, [])
    return json(route, commonAPIResponse(path, admin) ?? { items: [] })
  })
  return { foreign, problems }
}

async function typeInto(page: Page, editor: Locator, text: string) {
  await editor.locator(".view-lines").click()
  await page.keyboard.press("Control+a")
  await page.keyboard.type(text)
}

/** Monaco colours a token only when the grammar and the theme are loaded. */
async function expectHighlighted(editor: Locator, keyword: string) {
  const token = editor.locator(".view-line span[class^=mtk]").filter({ hasText: new RegExp(`^${keyword}$`) })
  await expect(token).toHaveCSS("color", "rgb(0, 0, 255)")
}

test("the automation rule editors run from our origin with workers and completions", async ({ page }) => {
  const seen = await setup(page)
  await page.goto(`/admin/automation-rules/${ids.wallet}`)
  const condition = page.locator(".monaco-editor").filter({ has: page.getByLabel(/Условие выполнения \(CEL\)/) })
  await typeInto(page, condition, "true && doc.")
  await expectHighlighted(condition, "true")
  await expect(page.locator(".suggest-widget").getByText("totalAmount", { exact: true })).toBeVisible()
  await expect(page.locator(".suggest-widget").getByText("lines", { exact: true })).toBeVisible()
  await page.keyboard.press("Escape")

  // The HTML language service completes the tag, so its worker answers.
  const template = page.locator(".monaco-editor").filter({ has: page.getByLabel(/Текст сообщения/) })
  await typeInto(page, template, "<stron")
  await expect(page.locator(".suggest-widget").getByText("strong", { exact: true })).toBeVisible()

  expect(page.workers().length).toBeGreaterThanOrEqual(2)
  expect(seen).toEqual({ foreign: [], problems: [] })
})

test("the CEL editor of a security profile loads on demand and completes fields", async ({ page }) => {
  const seen = await setup(page)
  await page.goto(`/admin/security-profiles/${ids.wallet}`)
  await page.getByRole("tab", { name: /Бизнес правила/ }).click()
  await expect(page.getByRole("button", { name: "Проверка выражения" })).toBeVisible()
  expect(page.workers()).toEqual([])

  await page.getByRole("button", { name: "Проверка выражения" }).click()
  const editor = page.locator(".monaco-editor").first()
  await typeInto(page, editor, "d")
  await expect(page.locator(".suggest-widget").getByText("doc", { exact: true })).toBeVisible()
  await page.keyboard.press("Escape")

  await page.getByRole("combobox").filter({ hasText: "Выберите сущность" }).click()
  await page.getByRole("option", { name: "Поступление" }).click()
  await typeInto(page, editor, "true && doc.")
  await expectHighlighted(editor, "true")
  await expect(page.locator(".suggest-widget").getByText("totalAmount", { exact: true })).toBeVisible()

  await expect.poll(() => page.workers().length).toBeGreaterThanOrEqual(1)
  expect(seen).toEqual({ foreign: [], problems: [] })
})
