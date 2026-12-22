import { expect, test, type Page } from "@playwright/test"
import type { DocumentCapabilities } from "../types/metadata"
import type { CryptoInvoiceResponse } from "../configuration/crypto/types/generated/http-contracts"
import { choose, commonAPIResponse, counterpartyMeta, ids, installSession, json } from "./helpers"

const readOnlyCapabilities: DocumentCapabilities = {
  list: true, read: true, create: false, update: false, delete: false, setDeletionMark: false,
  post: false, unpost: false, repost: false, copy: false, batchAction: false, batchActionByFilter: false,
  exportList: false, printForms: false, relatedDocuments: false, movements: false,
}
const day = "2026-01-02T10:00:00Z"
const windowed = { hasMore: false, hasPrev: false, totalCount: 1 }
const invoicePath = "/api/v1/document/crypto-invoice"
const invoiceRoute = "/documents/crypto-invoices"
const invoiceMeta = {
  key: "crypto_invoice", name: "CryptoInvoice", type: "document", routePrefix: "crypto-invoice",
  presentation: { singular: "Инвойс", plural: "Инвойсы" },
  fields: [
    { name: "number", label: "Номер", type: "string" },
    { name: "description", label: "Комментарий", type: "string" },
  ],
}
const invoice: CryptoInvoiceResponse = {
  id: ids.outflow, number: "INV-001", date: day, posted: false, merchantId: ids.merchant, tokenId: ids.token,
  expectedAmount: "100", receivedAmount: "0", overpaidAmount: "0", status: "pending", statusName: "Ожидает",
  expiresAt: day, description: "Данные карточки", version: 1, deletionMark: false, createdAt: day, updatedAt: day,
}

function holdSummary() {
  let release!: () => void
  const pending = new Promise<void>(resolve => { release = resolve })
  return { pending, release }
}

for (const failed of [false, true]) {
  test(failed
    ? "document list keeps operations unavailable after a metadata error"
    : "open document list enables only the declared export when metadata arrives", async ({ page }) => {
    await installSession(page)
    const listRoute = "/documents/withdrawal-requests"
    const listPath = "/api/v1/document/withdrawal-request"
    const meta = {
      key: "withdrawal_request", name: "WithdrawalRequest", type: "document", routePrefix: "withdrawal-request",
      presentation: { singular: "Заявка на вывод", plural: "Заявки на вывод" },
      fields: [{ name: "number", label: "Номер", type: "string" }],
    }
    const row = {
      id: ids.outflow, number: "WD-001", date: day, status: "pending_approval", merchantId: ids.merchant,
      merchantName: "Мерчант", tokenId: ids.token, symbol: "TOKEN", network: "Network", amount: "100",
      decimalPlaces: 2, destAddress: "destination", riskAccepted: false, createdAt: day, posted: false, deletionMark: false,
    }
    const summary = holdSummary()
    const writes: string[] = []
    await page.route("**/api/v1/**", async route => {
      const path = new URL(route.request().url()).pathname
      if (path === "/api/v1/meta/entities") {
        await summary.pending
        return failed
          ? json(route, { code: "INTERNAL_ERROR", message: "Unavailable" }, 500)
          : json(route, [{ ...meta, capabilities: { ...readOnlyCapabilities, exportList: true } }])
      }
      if (path === "/api/v1/meta/WithdrawalRequest") return json(route, meta)
      if (path.startsWith("/api/v1/meta/")) return json(route, [])
      if (path.startsWith(listPath) && route.request().method() !== "GET") {
        writes.push(path)
        return route.fulfill({ contentType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
          headers: { "Content-Disposition": 'attachment; filename="withdrawals.xlsx"' }, body: "download" })
      }
      if (path === listPath) return json(route, { ...windowed, total: 1, items: [row] })
      return json(route, commonAPIResponse(path) ?? [])
    })
    const summaryResponse = page.waitForResponse(response => response.url().endsWith("/meta/entities") && response.status() === (failed ? 500 : 200))
    const documentRequests: string[] = []
    page.on("request", request => {
      if (request.isNavigationRequest() && request.frame() === page.mainFrame()) {
        documentRequests.push(new URL(request.url()).pathname)
      }
    })
    await page.goto(listRoute, { waitUntil: "domcontentloaded" })
    const cell = page.getByRole("cell", { name: row.number, exact: true })
    const checkNoMutationCommands = async () => {
      await expect(cell).toBeVisible()
      await expect(page.getByRole("link", { name: "Создать", exact: true })).toHaveCount(0)
      await cell.click({ button: "right" })
      await expect(page.getByRole("menu")).toHaveCount(0)
      await cell.click()
      await page.keyboard.press("Insert")
      await page.keyboard.press("Delete")
      await expect(page).toHaveURL(listRoute)
      expect(writes).toEqual([])
    }
    const more = page.getByRole("button", { name: "Еще", exact: true })
    const exportList = page.getByRole("menuitem", { name: "Экспорт в Excel" })
    try {
      await checkNoMutationCommands()
      await more.click()
      await expect(exportList).toBeDisabled()
      await page.keyboard.press("Escape")
    } finally {
      summary.release()
    }

    await summaryResponse
    await checkNoMutationCommands()
    await more.click()
    if (failed) {
      await expect(exportList).toBeDisabled()
    } else {
      await expect(exportList).toBeEnabled()
      const download = page.waitForEvent("download")
      await exportList.click()
      await download
      expect(writes).toEqual([`${listPath}/export-list`])
    }
    await expect(page).toHaveURL(listRoute)
    expect(documentRequests).toEqual([listRoute])
  })
}

test("direct document creation is denied and an existing form is read-only without capabilities", async ({ page }) => {
  await installSession(page)
  const writes: string[] = []
  let posted = false
  await page.route("**/api/v1/**", route => {
    const path = new URL(route.request().url()).pathname
    if (path === "/api/v1/meta/entities") return json(route, [invoiceMeta])
    if (path === "/api/v1/meta/CryptoInvoice") return json(route, invoiceMeta)
    if (path.startsWith(invoicePath) && route.request().method() !== "GET") writes.push(path)
    if (path === `${invoicePath}/${invoice.id}`) return json(route, { ...invoice, posted })
    return json(route, commonAPIResponse(path) ?? [])
  })
  await page.goto(`${invoiceRoute}/new`)
  await expect(page.getByRole("heading", { name: "Создание недоступно" })).toBeVisible()
  await expect(page.locator('[data-field="description"]')).toHaveCount(0)
  for (const isPosted of [false, true]) {
    posted = isPosted
    await test.step(isPosted ? "posted document" : "unposted document", async () => {
      await page.goto(`${invoiceRoute}/${invoice.id}`)
      const field = page.locator('[data-field="description"]')
      await expect(field).toBeVisible()
      const value = field.locator("input, textarea")
      await expect(value).toHaveValue(invoice.description!)
      await expect(value).not.toBeEditable()
      await expect(page.getByRole("button", { name: /^Записать/ })).toHaveCount(0)
    })
  }
  expect(writes).toEqual([])
})

test("treasury withdrawals without create have no create action", async ({ page }) => {
  await installSession(page)
  const meta = {
    key: "treasury_withdrawal", name: "TreasuryWithdrawal", type: "document", routePrefix: "treasury-withdrawal",
    presentation: { singular: "Казначейский вывод", plural: "Выводы казначейства" },
  }
  await page.route("**/api/v1/**", route => {
    const path = new URL(route.request().url()).pathname
    if (path === "/api/v1/meta/entities") return json(route, [meta])
    if (path === "/api/v1/catalog/tokens") return json(route, { items: [], ...windowed, totalCount: 0 })
    if (path === "/api/v1/document/treasury-withdrawal") {
      expect(route.request().method()).toBe("GET")
      return json(route, { items: [], ...windowed, totalCount: 0 })
    }
    if (path.startsWith("/api/v1/document/treasury-withdrawal/")) return json(route, { items: [] })
    return json(route, commonAPIResponse(path) ?? [])
  })
  await page.goto("/documents/treasury-withdrawals")
  await expect(page.getByRole("heading", { name: "Выводы казначейства" })).toBeVisible()
  await expect(page.getByRole("button", { name: "Создать вывод", exact: true })).toHaveCount(0)
})

for (const delayed of [false, true]) {
  test(delayed
    ? "expanded references update their marking action when document metadata arrives"
    : "marked objects allow catalog marking and creation without document capabilities", async ({ page }) => {
    await installSession(page)
    const catalogMeta = counterpartyMeta
    const catalogPath = "/api/v1/catalog/counterparties"
    const counterparty = {
      id: ids.merchant, code: "CAT-1", version: 1, deletionMark: false, isFolder: false,
      name: "Связанный контрагент", type: "supplier", legalForm: "company", fullName: null, inn: null,
    }
    const docRef = {
      sourceEntityName: invoiceMeta.name, sourceEntityType: "document", sourceId: invoice.id, sourceField: "counterpartyId",
      presentation: invoice.number, sourceMarked: false, sourcePosted: false, count: 1,
    }
    const catRef = { ...docRef, sourceEntityName: catalogMeta.name, sourceEntityType: "catalog", sourceId: counterparty.id, presentation: counterparty.name }
    const plan = {
      items: [{
        entityName: catalogMeta.name, entityType: "catalog", entityId: ids.wallet, presentation: "Помеченный контрагент",
        status: "blocked", reason: "liveReference", blockedBy: docRef, refCount: 2, liveRefCount: 2,
        references: [docRef, catRef], referencesTruncated: false,
      }],
      total: 1, selected: 1, deletable: 0, blocked: 1, truncated: false,
    }
    const marks: { path: string; body: object }[] = []
    const created: object[] = []
    const summary = holdSummary()
    await page.route("**/api/v1/**", async route => {
      const request = route.request()
      const path = new URL(request.url()).pathname
      if (path === "/api/v1/auth/me/permissions") return json(route, { items: ["system:admin"] })
      if (path === "/api/v1/meta/entities") {
        if (!delayed) return json(route, [invoiceMeta, catalogMeta])
        await summary.pending
        return json(route, [{ ...invoiceMeta, capabilities: { ...readOnlyCapabilities, setDeletionMark: true } }, catalogMeta])
      }
      if (path === "/api/v1/meta/Counterparty") return json(route, catalogMeta)
      if (path === catalogPath) {
        if (request.method() === "POST") {
          const body = request.postDataJSON()
          created.push(body)
          return json(route, { ...counterparty, name: body.name, id: ids.adjustment })
        }
        return json(route, { ...windowed, items: [counterparty] })
      }
      if (path.startsWith("/api/v1/system/marked-objects")) return json(route, plan)
      if (path.endsWith("/deletion-mark")) {
        marks.push({ path, body: request.postDataJSON() })
        return json(route, path.startsWith(invoicePath) ? { ...invoice, deletionMark: true } : { success: true })
      }
      return json(route, commonAPIResponse(path) ?? [])
    })
    await page.goto("/admin/marked-objects", { waitUntil: "domcontentloaded" })
    const doc = page.getByRole("listitem").filter({ has: page.getByRole("button", { name: invoice.number, exact: true }) })
    const markDocument = doc.getByRole("button", { name: "Пометить на удаление", exact: true })
    try {
      await page.getByRole("button", { name: "Показать ссылки" }).click()
      await expect(doc).toContainText("Этот объект нельзя пометить на удаление")
      await expect(markDocument).toHaveCount(0)
      expect(marks).toEqual([])
    } finally {
      summary.release()
    }
    if (delayed) {
      await expect(markDocument).toBeVisible()
      await markDocument.click()
      await expect(page.getByText(`«${invoice.number}» помечен на удаление`, { exact: true })).toBeVisible()
      expect(marks).toEqual([{ path: `${invoicePath}/${invoice.id}/deletion-mark`, body: { marked: true } }])
      return
    }
    const catalog = page.getByRole("listitem").filter({ has: page.getByRole("button", { name: catRef.presentation, exact: true }) })
    await catalog.getByRole("button", { name: "Пометить на удаление", exact: true }).click()
    await expect(page.getByText(`«${catRef.presentation}» помечен на удаление`, { exact: true })).toBeVisible()
    expect(marks).toEqual([{ path: `${catalogPath}/${counterparty.id}/deletion-mark`, body: { marked: true } }])

    await page.goto("/catalogs/counterparties")
    await page.getByRole("link", { name: "Создать", exact: true }).click()
    await expect(page).toHaveURL("/catalogs/counterparties/new")
    await page.getByRole("textbox", { name: /Наименование \*/ }).fill("Новый контрагент")
    await choose(page, "Тип *", "Поставщик")
    await choose(page, "Юр. форма *", "Юрлицо")
    await page.getByRole("button", { name: "Записать и закрыть", exact: true }).click()
    await expect.poll(() => created).toMatchObject([{ name: "Новый контрагент" }])
    await expect(page).toHaveURL(url => url.pathname === "/catalogs/counterparties")
  })
}

const invoicePage: CryptoInvoiceResponse[] = [
  invoice,
  ...Array.from({ length: 99 }, (_, i) => ({
    ...invoice,
    id: `019f0000-0000-7000-8000-${String(i + 2).padStart(12, "0")}`,
    number: `INV-${String(i + 2).padStart(3, "0")}`,
  })),
]

async function selectAllInvoices(page: Page) {
  await page.getByRole("checkbox", { name: "Выбрать все строки" }).click()
  await page.getByRole("button", { name: "Выбрать все по отбору", exact: true }).click()
}

test("filter batch reports a format error and releases the operation for retry", async ({ page }) => {
  await installSession(page)
  const meta = { ...invoiceMeta, capabilities: { ...readOnlyCapabilities, post: true, batchActionByFilter: true } }
  const requests: string[] = []
  page.on("dialog", async dialog => {
    expect(dialog.message()).toContain("все доступные документы по текущему отбору")
    await dialog.accept()
  })
  let respond!: () => void
  const pending = new Promise<void>(resolve => { respond = resolve })
  await page.route("**/api/v1/**", async route => {
    const request = route.request()
    const path = new URL(request.url()).pathname
    if (path === "/api/v1/meta/entities") return json(route, [meta])
    if (path === "/api/v1/meta/CryptoInvoice") return json(route, meta)
    // More rows than one page holds, so the selection can extend to the whole filter.
    if (path === invoicePath) return json(route, { ...windowed, hasMore: true, nextCursor: "c1", totalCount: null, items: invoicePage })
    if (path === `${invoicePath}/batch-action-by-filter`) {
      requests.push(request.headers()["accept"])
      const event = { type: "completed", total: 2, success: 2, failed: 0 }
      if (requests.length === 1) {
        await pending
        return json(route, event)
      }
      return route.fulfill({ contentType: "text/event-stream; charset=utf-8", body: `data: ${JSON.stringify(event)}\n\n` })
    }
    return json(route, commonAPIResponse(path) ?? [])
  })
  await page.goto(invoiceRoute)
  await expect(page.getByRole("cell", { name: invoice.number, exact: true })).toBeVisible()
  const cell = page.getByRole("cell", { name: invoice.number, exact: true })
  const post = page.getByRole("menuitem", { name: /Провести/ })
  await selectAllInvoices(page)
  try {
    await cell.click({ button: "right" })
    await post.click()
    await expect.poll(() => requests.length).toBe(1)
    await cell.click({ button: "right" })
    await expect(post).toBeDisabled()
    await page.keyboard.press("Escape")
  } finally {
    respond()
  }
  await expect(page.getByText("Сервер вернул ответ в неверном формате. Ожидался поток событий.")).toBeVisible()
  await expect(page.getByRole("button", { name: "Очистить выбор" })).toHaveCount(0)
  await selectAllInvoices(page)
  await cell.click({ button: "right" })
  await expect(post).toBeEnabled()
  await post.click()
  await expect(page.getByText("Проведено: 2", { exact: true })).toBeVisible()
  expect(requests).toEqual(["text/event-stream", "text/event-stream"])
})

for (const copy of [false, true]) {
  test(copy
    ? "direct document copy reads the source and creates a new document when allowed"
    : "direct document copy requires copy permission even with create", async ({ page }) => {
    await installSession(page)
    const meta = { ...invoiceMeta, capabilities: { ...readOnlyCapabilities, create: true, copy } }
    const sourcePath = `${invoicePath}/${invoice.id}`
    let sourceReads = 0
    const writes: object[] = []
    await page.route("**/api/v1/**", route => {
      const request = route.request()
      const path = new URL(request.url()).pathname
      if (path === "/api/v1/meta/entities") return json(route, [meta])
      if (path === "/api/v1/meta/CryptoInvoice") return json(route, meta)
      if (path === sourcePath && request.method() === "GET") {
        sourceReads++
        return json(route, { ...invoice, posted: true })
      }
      if (path === invoicePath && request.method() === "POST") {
        const body = request.postDataJSON()
        writes.push(body)
        return json(route, { ...invoice, ...body, id: ids.adjustment, number: "INV-002" })
      }
      if (path === invoicePath) return json(route, { ...windowed, items: [invoice] })
      return json(route, commonAPIResponse(path) ?? [])
    })

    await page.goto(`${invoiceRoute}/new?copyFrom=${invoice.id}`)
    const description = page.locator('[data-field="description"] input')
    if (!copy) {
      await expect(page.getByRole("heading", { name: "Создание недоступно" })).toBeVisible()
      await expect(description).toHaveCount(0)
      expect(sourceReads).toBe(0)
      expect(writes).toEqual([])
      return
    }

    await expect(description).toHaveValue(invoice.description!)
    expect(sourceReads).toBe(1)
    await description.fill("Копия инвойса")
    await page.getByRole("button", { name: "Записать и закрыть", exact: true }).click()
    await expect(page.getByText("Записано", { exact: true })).toBeVisible()
    expect(writes).toMatchObject([{ description: "Копия инвойса", merchantId: invoice.merchantId }])
    expect(writes[0]).not.toHaveProperty("id")
    expect(writes[0]).not.toHaveProperty("number")
    // The form does not show the date here, and the copy is still of today.
    expect(Math.abs(Date.now() - Date.parse((writes[0] as { date: string }).date))).toBeLessThan(5 * 60_000)
  })
}

test("a copy left before its source arrives reads the source again on return", async ({ page }) => {
  await installSession(page)
  const meta = { ...invoiceMeta, capabilities: { ...readOnlyCapabilities, create: true, copy: true } }
  const sourcePath = `${invoicePath}/${invoice.id}`
  const firstRead = holdSummary()
  let sourceReads = 0
  await page.route("**/api/v1/**", async route => {
    const request = route.request()
    const path = new URL(request.url()).pathname
    if (path === "/api/v1/meta/entities") return json(route, [meta])
    if (path === "/api/v1/meta/CryptoInvoice") return json(route, meta)
    if (path === sourcePath && request.method() === "GET") {
      if (++sourceReads === 1) await firstRead.pending
      return json(route, invoice)
    }
    if (path === invoicePath) return json(route, { ...windowed, items: [invoice] })
    return json(route, commonAPIResponse(path) ?? [])
  })

  await page.goto(invoiceRoute)
  await page.getByRole("cell", { name: invoice.number, exact: true }).click({ button: "right" })
  await page.getByRole("menuitem", { name: "Создать копию" }).click()
  const copyURL = `${invoiceRoute}/new?copyFrom=${invoice.id}`
  await expect(page).toHaveURL(copyURL)
  await expect.poll(() => sourceReads).toBe(1)
  try {
    await page.locator(`[data-tab-id="${invoiceRoute}"]`).click()
    await expect(page).toHaveURL(invoiceRoute)
  } finally {
    firstRead.release()
  }
  await page.locator(`[data-tab-id="${invoiceRoute}/new"]`).click()
  await expect(page).toHaveURL(copyURL)
  await expect(page.locator('[data-field="description"] input')).toHaveValue(invoice.description!)
  expect(sourceReads).toBeGreaterThanOrEqual(2)
})

for (const [update, repost] of [[true, false], [false, true], [true, true]]) {
  test(`posted document save with update=${update} and repost=${repost}`, async ({ page }) => {
    await installSession(page)
    const meta = { ...invoiceMeta, capabilities: { ...readOnlyCapabilities, update, repost } }
    const sourcePath = `${invoicePath}/${invoice.id}`
    const writes: { path: string; body: object }[] = []
    const posted = { ...invoice, posted: true }
    await page.route("**/api/v1/**", route => {
      const request = route.request()
      const path = new URL(request.url()).pathname
      if (path === "/api/v1/meta/entities") return json(route, [meta])
      if (path === "/api/v1/meta/CryptoInvoice") return json(route, meta)
      if (path === sourcePath && request.method() === "GET") return json(route, posted)
      if (path.startsWith(sourcePath) && request.method() === "PUT") {
        const body = request.postDataJSON()
        writes.push({ path, body })
        return json(route, { ...posted, description: body.description, version: 2 })
      }
      if (path === invoicePath) return json(route, { ...windowed, items: [posted] })
      return json(route, commonAPIResponse(path) ?? [])
    })

    await page.goto(`${invoiceRoute}/${invoice.id}`)
    const description = page.locator('[data-field="description"] input')
    const save = page.getByRole("button", { name: /^Записать/ })
    await expect(description).toHaveValue(invoice.description!)
    if (!update || !repost) {
      await expect(description).not.toBeEditable()
      await expect(save).toHaveCount(0)
      expect(writes).toEqual([])
      return
    }

    await expect(description).toBeEditable()
    await description.fill("Изменённый проведённый инвойс")
    await page.getByRole("button", { name: "Записать и закрыть", exact: true }).click()
    await expect(page.getByText("Записано и перепроведено", { exact: true })).toBeVisible()
    expect(writes).toMatchObject([{
      path: `${sourcePath}/repost`, body: { description: "Изменённый проведённый инвойс", version: 1 },
    }])
  })
}

test("posting a read-only draft sends no form body", async ({ page }) => {
  await installSession(page)
  const meta = { ...invoiceMeta, capabilities: { ...readOnlyCapabilities, update: false, post: true, repost: true } }
  const sourcePath = `${invoicePath}/${invoice.id}`
  const writes: string[] = []
  let posted = false
  await page.route("**/api/v1/**", route => {
    const request = route.request()
    const path = new URL(request.url()).pathname
    if (path === "/api/v1/meta/entities") return json(route, [meta])
    if (path === "/api/v1/meta/CryptoInvoice") return json(route, meta)
    if (path.startsWith(sourcePath) && request.method() !== "GET") {
      writes.push(`${request.method()} ${path}`)
      if (path === `${sourcePath}/post`) posted = true
      return json(route, { ...invoice, posted })
    }
    if (path === sourcePath) return json(route, { ...invoice, posted })
    if (path === invoicePath) return json(route, { ...windowed, items: [invoice] })
    return json(route, commonAPIResponse(path) ?? [])
  })

  await page.goto(`${invoiceRoute}/${invoice.id}`)
  const description = page.locator('[data-field="description"] input')
  await expect(description).toHaveValue(invoice.description!)
  await expect(description).not.toBeEditable()
  await page.getByRole("button", { name: "Провести", exact: true }).click()
  await expect.poll(() => writes).toEqual([`POST ${sourcePath}/post`])
  await expect(page.getByText("Проведено", { exact: true })).toBeVisible()
})

for (const edited of [true, false]) {
  test(`posting a draft without repost writes the form first (edited=${edited})`, async ({ page }) => {
    await installSession(page)
    const meta = { ...invoiceMeta, capabilities: { ...readOnlyCapabilities, update: true, post: true, repost: false } }
    const sourcePath = `${invoicePath}/${invoice.id}`
    const writes: { request: string; body?: object }[] = []
    let stored = { ...invoice }
    await page.route("**/api/v1/**", route => {
      const request = route.request()
      const path = new URL(request.url()).pathname
      if (path === "/api/v1/meta/entities") return json(route, [meta])
      if (path === "/api/v1/meta/CryptoInvoice") return json(route, meta)
      if (path === sourcePath && request.method() === "PUT") {
        const body = request.postDataJSON()
        writes.push({ request: `PUT ${path}`, body })
        stored = { ...stored, description: body.description, version: stored.version + 1 }
        return json(route, stored)
      }
      if (path === `${sourcePath}/post`) {
        writes.push({ request: `POST ${path}` })
        stored = { ...stored, posted: true, version: stored.version + 1 }
        return json(route, stored)
      }
      if (path === sourcePath) return json(route, stored)
      if (path === invoicePath) return json(route, { ...windowed, items: [stored] })
      return json(route, commonAPIResponse(path) ?? [])
    })

    await page.goto(`${invoiceRoute}/${invoice.id}`)
    const description = page.locator('[data-field="description"] input')
    await expect(description).toHaveValue(invoice.description!)
    await expect(description).toBeEditable()
    if (edited) await description.fill("Правка перед проведением")
    await page.getByRole("button", { name: "Провести", exact: true }).click()
    await expect(page.getByText("Проведено", { exact: true })).toBeVisible()
    expect(writes).toMatchObject(edited
      ? [{ request: `PUT ${sourcePath}`, body: { description: "Правка перед проведением", version: 1 } }, { request: `POST ${sourcePath}/post` }]
      : [{ request: `POST ${sourcePath}/post` }])
    expect(stored.description).toBe(edited ? "Правка перед проведением" : invoice.description)
  })
}

for (const scenario of [
  { pagePath: "movements", apiPath: "movements", capability: "movements", denied: "Движения документа недоступны." },
  { pagePath: "related", apiPath: "related-documents", capability: "relatedDocuments", denied: "Связанные документы недоступны." },
] as const) {
  for (const allowed of [false, true]) {
    test(`${scenario.pagePath} wait for metadata and use the canonical route only if allowed (${allowed})`, async ({ page }) => {
      await installSession(page)
      const capabilities = scenario.capability === "movements"
        ? { ...readOnlyCapabilities, movements: allowed, relatedDocuments: true }
        : { ...readOnlyCapabilities, relatedDocuments: allowed, movements: true }
      const summary = holdSummary()
      const requests: string[] = []
      const expectedPath = `${invoicePath}/${invoice.id}/${scenario.apiPath}`
      await page.route("**/api/v1/**", async route => {
        const request = route.request()
        const path = new URL(request.url()).pathname
        if (path === "/api/v1/meta/entities") {
          await summary.pending
          return json(route, [{ ...invoiceMeta, capabilities }])
        }
        if (path.startsWith("/api/v1/document/")) requests.push(`${request.method()} ${path}`)
        if (path === expectedPath) return json(route, scenario.capability === "movements"
          ? { movements: [], count: 0 }
          : { total: 0 })
        if (path === `${invoicePath}/${invoice.id}`) return json(route, invoice)
        return json(route, commonAPIResponse(path) ?? [])
      })

      await page.goto(`${invoiceRoute}/${invoice.id}/${scenario.pagePath}`, { waitUntil: "domcontentloaded" })
      try {
        await expect(page.getByText("Загрузка метаданных документа…", { exact: true })).toBeVisible()
        expect(requests).toEqual([])
      } finally {
        summary.release()
      }
      if (!allowed) {
        await expect(page.getByText(scenario.denied, { exact: true })).toBeVisible()
        expect(requests).toEqual([])
        return
      }

      const expected = [`GET ${expectedPath}`]
      if (scenario.capability === "movements") expected.push(`GET ${invoicePath}/${invoice.id}`)
      // React dev mode runs mount effects twice; the claim is which paths are read, not how often.
      await expect.poll(() => [...new Set(requests)].sort()).toEqual(expected.sort())
    })
  }
}

test("the checkbox over the marked objects drops a partial selection", async ({ page }) => {
  await installSession(page)
  const object = (entityId: string, presentation: string) => ({
    entityName: "Counterparty", entityType: "catalog", entityId, presentation, status: "ready", refCount: 0, liveRefCount: 0, references: [], referencesTruncated: false,
  })
  const items = [object(ids.wallet, "Первый"), object(ids.token, "Второй")]
  await page.route("**/api/v1/**", route => {
    const path = new URL(route.request().url()).pathname
    if (path === "/api/v1/auth/me/permissions") return json(route, { items: ["system:admin"] })
    if (path.startsWith("/api/v1/system/marked-objects")) {
      const chosen = route.request().method() === "POST" ? new Set(route.request().postDataJSON().items.map((item: { entityId: string }) => item.entityId)) : new Set(items.map(item => item.entityId))
      return json(route, { items: items.map(item => chosen.has(item.entityId) ? item : { ...item, status: "excluded" }), total: 2, selected: chosen.size, deletable: chosen.size, blocked: 0, truncated: false })
    }
    return json(route, commonAPIResponse(path) ?? [])
  })
  await page.goto("/admin/marked-objects")
  const rows = page.locator("tbody").getByRole("checkbox")
  await expect(rows).toHaveCount(2)
  await rows.first().click()
  const clear = page.getByRole("checkbox", { name: "Очистить выбор" })
  await expect(clear).toHaveAttribute("aria-checked", "mixed")
  await clear.click()
  await expect(rows.first()).not.toBeChecked()
  await expect(rows.last()).not.toBeChecked()
  await page.getByRole("checkbox", { name: "Выбрать все", exact: true }).click()
  await expect(rows.first()).toBeChecked()
  await expect(rows.last()).toBeChecked()
})
