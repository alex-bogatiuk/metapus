import { expect, test, type Page, type Route } from "@playwright/test"
import { commonAPIResponse, erpUser, ids, installSession, json, refreshForm, tokenRecord, tokenRequiredFields } from "./helpers"

const uiPath = `/catalogs/tokens/${ids.token}`
const apiPath = `/api/v1/catalog/tokens/${ids.token}`
const metadata = { key: "token", name: "Token", type: "catalog", routePrefix: "tokens",
  presentation: { singular: "Тестовая карточка", plural: "Тестовые карточки" },
  fields: [...tokenRequiredFields, { name: "name", label: "Наименование", type: "string" }, { name: "code", label: "Комментарий", type: "string" }, { name: "version", type: "integer", readOnly: true }] }
function field(page: Page, name: string) { return page.locator(`label[for="${name}"]`).locator("..").locator("input") }
async function setup(page: Page) {
  await installSession(page)
  let record = { ...tokenRecord, name: "Сервер А", code: "Исходный", version: 1 }
  const writes: { name: string; code: string; version: number }[] = []
  let holdRead = false
  let holdWrite = false
  let pendingRead: Route | null = null
  let pendingWrite: Route | null = null
  await page.route("**/api/v1/**", async route => {
    const url = new URL(route.request().url())
    if (url.pathname === "/api/v1/meta/entities") return json(route, [metadata])
    if (url.pathname.startsWith("/api/v1/meta/")) return json(route, metadata)
    const common = commonAPIResponse(url.pathname)
    if (common !== undefined) return json(route, common)
    if (url.pathname === apiPath) {
      if (route.request().method() === "PUT") {
        const body = route.request().postDataJSON()
        writes.push(body)
        if (body.version !== record.version) return json(route, { code: "CONCURRENT_MODIFICATION", message: "Документ изменен другим пользователем. Обновите страницу." }, 409)
        record = { ...record, name: body.name, code: body.code, version: record.version + 1 }
        if (holdWrite) { pendingWrite = route; return }
      } else if (holdRead) { pendingRead = route; return }
      return json(route, record)
    }
    return json(route, { items: [], total: 0 })
  })
  await page.goto(uiPath)
  await expect(field(page, "name")).toHaveValue(record.name)
  return {
    writes,
    holdRead: () => { holdRead = true },
    holdWrite: () => { holdWrite = true },
    hasRead: () => pendingRead !== null,
    hasWrite: () => pendingWrite !== null,
    releaseRead: async (name = "Сервер изменился") => { record = { ...record, name, version: record.version + 1 }; if (pendingRead) await json(pendingRead, record); holdRead = false; pendingRead = null },
    saveElsewhere: (name: string) => { record = { ...record, name, version: record.version + 1 } },
    releaseWrite: async () => { if (pendingWrite) await json(pendingWrite, record); holdWrite = false; pendingWrite = null },
  }
}

test("AutoForm keeps input made during GET and confirms destructive reload", async ({ page }) => {
  const server = await setup(page)
  server.holdRead()
  await refreshForm(page)
  await expect.poll(server.hasRead).toBe(true)
  await field(page, "name").fill("Мой ввод во время GET")
  await server.releaseRead()
  await expect(field(page, "name")).toHaveValue("Мой ввод во время GET")
  await expect(page.getByText("Данные на сервере изменились", { exact: true })).toBeVisible()
  await page.getByRole("alert").getByRole("button", { name: "Обновить", exact: true }).click()
  const dialog = page.getByRole("alertdialog")
  await expect(dialog).toBeVisible()
  await dialog.getByRole("button", { name: "Отмена", exact: true }).click()
  await expect(dialog).toBeHidden()
  await expect(field(page, "name")).toHaveValue("Мой ввод во время GET")
  await page.getByRole("alert").getByRole("button", { name: "Обновить", exact: true }).click()
  await dialog.getByRole("button", { name: "Обновить", exact: true }).click()
  await expect(field(page, "name")).toHaveValue("Сервер изменился")
})

test("a save over someone else's keeps the input and offers to refresh", async ({ page }) => {
  const server = await setup(page)
  const warning = page.getByRole("alert").filter({ hasText: "Данные на сервере изменились" })
  const save = page.getByRole("button", { name: "Записать", exact: true })
  await field(page, "code").fill("Мой ввод")
  server.saveElsewhere("Чужая запись")
  await save.click()
  await expect(warning).toBeVisible()
  await expect(field(page, "code")).toHaveValue("Мой ввод")
  // The warning says it all: no message about reloading the page beside it.
  await expect(page.locator("[data-sonner-toast]")).toHaveCount(0)
  // Saving again cannot help, and says why.
  await save.click()
  await expect(page.locator("[data-sonner-toast]")).toContainText("Сначала обновите карточку")

  await warning.getByRole("button", { name: "Обновить", exact: true }).click()
  await page.getByRole("alertdialog").getByRole("button", { name: "Обновить", exact: true }).click()
  await expect(field(page, "name")).toHaveValue("Чужая запись")
  await expect(field(page, "code")).toHaveValue("Исходный")
  await expect(warning).toHaveCount(0)
  await field(page, "code").fill("Мой ввод")
  await save.click()
  await expect.poll(() => server.writes.at(-1)).toMatchObject({ name: "Чужая запись", code: "Мой ввод", version: 2 })
})

test("a form without edits takes what someone else saved", async ({ page }) => {
  const server = await setup(page)
  server.saveElsewhere("Чужая запись")
  await page.getByRole("button", { name: "Записать", exact: true }).click()
  await expect(field(page, "name")).toHaveValue("Чужая запись")
  await expect(page.locator("[data-sonner-toast]")).toContainText("Показаны новые")
  await expect(page.getByText("Данные на сервере изменились")).toHaveCount(0)
})

test("AutoForm keeps edits during save-and-close and sends the acknowledged version on retry", async ({ page }) => {
  const server = await setup(page)
  await field(page, "name").fill("Отправленное")
  server.holdWrite()
  await page.getByRole("button", { name: "Записать и закрыть", exact: true }).click()
  await expect.poll(server.hasWrite).toBe(true)
  await expect(field(page, "code")).toBeEnabled()
  await field(page, "code").fill("Ввод после отправки")
  await server.releaseWrite()
  await expect(field(page, "code")).toHaveValue("Ввод после отправки")
  await expect(page).toHaveURL(new RegExp(ids.token))
  await page.getByRole("button", { name: "Записать", exact: true }).click()
  await expect.poll(() => server.writes.length).toBe(2)
  expect(server.writes[1]).toMatchObject({ name: "Отправленное", code: "Ввод после отправки", version: 2 })
})

test("AutoForm sends null when an optional reference is cleared", async ({ page }) => {
  await installSession(page)
  const currency = {
    id: ids.adjustment, code: "USD", name: "Доллар США", isoCode: "USD", symbol: "$",
    version: 1, deletionMark: false, decimalPlaces: 2, isBase: false,
  }
  const tokenMeta = { ...metadata, fields: [
    ...metadata.fields, { name: "currencyId", label: "Валюта", type: "reference", referenceType: "currency" },
  ] }
  const currencyMeta = { key: "currency", name: "Currency", type: "catalog", routePrefix: "currencies",
    presentation: { singular: "Валюта", plural: "Валюты" }, fields: [] }
  await page.route("**/api/v1/**", route => {
    const path = new URL(route.request().url()).pathname
    if (path === "/api/v1/meta/entities") return json(route, [tokenMeta, currencyMeta])
    if (path.startsWith("/api/v1/meta/")) return json(route, tokenMeta)
    if (path === `/api/v1/catalog/currencies/${currency.id}`) return json(route, currency)
    if (path === apiPath) {
      if (route.request().method() === "PUT") return json(route, { ...tokenRecord, version: 2 })
      return json(route, { ...tokenRecord, currencyId: currency.id })
    }
    return json(route, commonAPIResponse(path) ?? { items: [], total: 0 })
  })

  await page.goto(uiPath)
  const picker = page.locator('[data-field="currencyId"]').getByRole("combobox")
  await expect(picker).toHaveText(currency.name)
  await picker.locator('div[role="button"]:not([title])').click()
  await expect(picker).not.toHaveAttribute("data-has-value")
  const save = page.waitForRequest(request => request.method() === "PUT" && new URL(request.url()).pathname === apiPath)
  await page.getByRole("button", { name: "Записать", exact: true }).click()
  expect((await save).postDataJSON()).toMatchObject({ currencyId: null })
})

test("switching application tabs restores dirty draft while the remount GET is pending", async ({ page }) => {
  const server = await setup(page)
  await field(page, "name").fill("Черновик при переключении")
  await page.locator('[data-tab-id="/"]').click()
  await expect(page).toHaveURL(/\/$/)
  server.holdRead()
  await page.locator(`[data-tab-id="${uiPath}"]`).click()
  await expect.poll(server.hasRead).toBe(true)
  await expect(field(page, "name")).toHaveValue("Черновик при переключении")
  await server.releaseRead()
  await expect(field(page, "name")).toHaveValue("Черновик при переключении")
  await expect(page.locator(`[data-tab-id="${uiPath}"]`)).toHaveAttribute("data-dirty", "true")
})

test("AutoForm restores an unsaved copy without reloading its source on tab switches", async ({ page }) => {
  const server = await setup(page)
  const copyPath = "/catalogs/tokens/new"
  const copyUrl = `${copyPath}?copyFrom=${ids.token}`
  await page.goto(copyUrl)
  await expect(field(page, "name")).toHaveValue("Сервер А")
  await field(page, "name").fill("Незаписанная копия токена")
  server.holdRead()

  for (let visit = 0; visit < 2; visit++) {
    await page.locator('[data-tab-id="/"]').click()
    await expect(page).toHaveURL(/\/$/)
    await page.locator(`[data-tab-id="${copyPath}"]`).click()
    await expect(page).toHaveURL(copyUrl)
    await expect(field(page, "name")).toHaveValue("Незаписанная копия токена")
    await expect(field(page, "name")).toBeEditable()
    await expect(page.locator(`[data-tab-id="${copyPath}"]`)).toHaveAttribute("data-dirty", "true")
  }

  expect(server.hasRead()).toBe(false)
  expect(server.writes).toHaveLength(0)
})

test("another browser tab switches identity without showing cached drafts or old tab names", async ({ page, context }) => {
  await setup(page)
  await field(page, "name").fill("Секретный черновик А")
  const peer = await context.newPage()
  await peer.goto("/login")
  const nextUser = { ...erpUser, id: ids.merchant, fullName: "Пользователь Б" }
  // Real storage event from another page (no direct access to application stores).
  await page.route("**/api/v1/auth/me", route => json(route, nextUser))
  await page.route("**" + apiPath, route => json(route, { ...tokenRecord, name: "Данные Б", code: "", version: 5 }))
  await peer.evaluate(({ user, sessionId }) => {
    const cacheScope = { tenantId: "e2e-tenant", principalId: user.id, sessionId, userVersion: "1", policyVersion: "1" }
    localStorage.setItem("metapus-auth", JSON.stringify({ state: {
      tokens: { accessToken: "token-B", expiresAt: "2099-01-01T00:00:00Z", tokenType: "Bearer", cacheScope },
      user, cacheScope, isAuthenticated: true, originalSession: null, isImpersonating: false,
    }, version: 0 }))
  }, { user: nextUser, sessionId: ids.wallet })
  await expect(field(page, "name")).toHaveValue("Данные Б")
  await expect(page.getByText("Секретный черновик А", { exact: true })).toHaveCount(0)
  const persisted = await page.evaluate(() => localStorage.getItem("metapus-tabs"))
  expect(persisted).not.toContain("Секретный черновик А")
  await peer.evaluate(() => localStorage.removeItem("metapus-auth"))
  await expect(page).toHaveURL(/\/login$/)
})
