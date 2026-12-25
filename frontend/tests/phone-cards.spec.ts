import { expect, test, type Locator, type Page } from "@playwright/test"
import type { JsonObject } from "@/lib/json-value"
import { commonAPIResponse, erpUser, ids, installSession, json } from "./helpers"

// On a phone the rows of a list are cards: the visible columns make two lines,
// a tap opens the row and a long press shows its commands.
test.use({ viewport: { width: 375, height: 760 }, hasTouch: true, locale: "ru-RU" })

const contractMeta = {
  key: "contract", name: "Contract", type: "catalog", routePrefix: "contracts", readPermission: "catalog:contract:read",
  presentation: { singular: "Договор", plural: "Договоры" },
  fields: [
    { name: "code", label: "Код", type: "string" }, { name: "name", label: "Наименование", type: "string", required: true },
    { name: "validTo", label: "Действует до", type: "date" },
  ],
}
const invoiceMeta = {
  key: "crypto_invoice", name: "CryptoInvoice", type: "document", routePrefix: "crypto-invoice", readPermission: "document:crypto_invoice:read",
  presentation: { singular: "Инвойс", plural: "Инвойсы" },
  fields: [
    { name: "number", label: "Номер", type: "string" }, { name: "date", label: "Дата", type: "datetime" },
    { name: "merchantId", label: "Мерчант", type: "reference", referenceType: "merchant" },
    { name: "expectedAmount", label: "Ожидается", type: "money" }, { name: "receivedAmount", label: "Получено", type: "money" },
    { name: "status", label: "Статус", type: "enum" },
  ],
  capabilities: {
    list: true, read: true, create: true, update: true, delete: false, setDeletionMark: true,
    post: true, unpost: true, repost: false, copy: true, batchAction: true, batchActionByFilter: true,
    exportList: false, printForms: false, relatedDocuments: false, movements: false,
  },
}
const uuid = (n: number) => `20000000-0000-4000-8000-${String(n).padStart(12, "0")}`
const day = "2026-01-02T10:00:00Z"
const invoice = (n: number, extra: JsonObject = {}) => ({
  id: uuid(n), number: `INV-${n}`, date: day, posted: false, deletionMark: false, merchantId: ids.merchant, tokenId: ids.token,
  merchant: { id: ids.merchant, name: `Магазин ${n}` },
  expectedAmount: "100", receivedAmount: "40", overpaidAmount: "0", status: "pending", statusName: "Ожидает",
  expiresAt: day, description: "", version: 1, createdAt: day, updatedAt: day, ...extra,
})
/** Every third name takes several lines, so the cards differ in height. */
const contract = (n: number) => ({
  id: uuid(n), code: `D-${n}`, name: n % 3 ? `Договор ${n}` : `Договор ${n} поставки запасных частей и расходных материалов для грузовых автомобилей с отсрочкой платежа`,
  version: 1, deletionMark: false,
})

async function open(page: Page, url: string, { invoices = [invoice(1), invoice(2), invoice(3)], pages = 1 }: { invoices?: JsonObject[]; pages?: number } = {}) {
  const user = { ...erpUser, isAdmin: true }
  await installSession(page, user)
  const reads: URLSearchParams[] = []
  const actions: JsonObject[] = []
  await page.route("**/api/v1/**", (route) => {
    const { pathname, searchParams } = new URL(route.request().url())
    const path = pathname.slice("/api/v1".length)
    if (path === "/meta/entities") return json(route, [contractMeta, invoiceMeta])
    if (/^\/meta\/.+\/filters$/.test(path)) return json(route, [{ key: "number", label: "Номер", fieldType: "string" }])
    if (/^\/meta\/contract$/i.test(path)) return json(route, contractMeta)
    if (/^\/meta\/(CryptoInvoice|crypto_invoice)$/.test(path)) return json(route, invoiceMeta)
    if (path.startsWith("/me/list-views/")) return json(route, [])
    if (path === "/document/crypto-invoice/batch-action") {
      actions.push(route.request().postDataJSON())
      return json(route, { success: 2, failed: 0, results: [] })
    }
    if (path === "/document/crypto-invoice") {
      reads.push(searchParams)
      return json(route, { items: invoices, hasMore: false, hasPrev: false, totalCount: invoices.length })
    }
    if (path === "/catalog/contracts") {
      reads.push(searchParams)
      const [after, before] = [searchParams.get("after"), searchParams.get("before")]
      const at = after ? Number(after) + 1 : before ? Number(before) - 1 : 0
      return json(route, {
        items: Array.from({ length: pages === 1 ? 5 : 100 }, (_, i) => contract(at * 100 + i + 1)),
        hasMore: at < pages - 1, hasPrev: at > 0, nextCursor: String(at), prevCursor: String(at), totalCount: null,
      })
    }
    const one = path.match(/^\/catalog\/contracts\/.+?(\d+)$/)
    if (one) return json(route, contract(Number(one[1])))
    return json(route, commonAPIResponse(pathname, user) ?? { items: [], hasMore: false, hasPrev: false, totalCount: 0 })
  })
  await page.goto(url)
  await expect(cards(page).first()).toBeVisible({ timeout: 30_000 })
  return { reads, actions }
}

const invoicesUrl = "/documents/crypto-invoices"
const contractsUrl = "/catalogs/contracts"
const cards = (page: Page) => page.locator("li[data-row-id]")
const card = (page: Page, text: string) => cards(page).filter({ hasText: text })
const heading = (page: Page) => page.getByRole("status").filter({ hasText: /^Выбран/ }).first()
const bar = (page: Page) => page.getByRole("toolbar", { name: "Команды для выбранных строк" })

async function longPress(page: Page, target: Locator) {
  const box = (await target.boundingBox())!
  const point = { x: box.x + box.width / 2, y: box.y + box.height / 2 }
  const client = await page.context().newCDPSession(page)
  await client.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [point] })
  await expect(page.getByRole("menu")).toBeVisible()
  await client.send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] })
}
async function more(page: Page, item: string) {
  await page.getByRole("button", { name: "Еще", exact: true }).tap()
  await page.getByRole("menuitem", { name: item, exact: true }).tap()
}

test("a document is told by its counterparty, then the number, the date and the status", async ({ page }) => {
  await open(page, invoicesUrl, { invoices: [invoice(1), invoice(2, { merchant: { id: ids.merchant, name: "" } })] })
  await expect(page.locator("table")).toHaveCount(0)
  await expect(cards(page).nth(0).locator("[data-column-key]")).toHaveText(["Магазин 1", "100", "INV-1", "02.01.2026", "Получено: 40", "Ожидает"])
  // Without a counterparty the number comes first and is not repeated.
  await expect(cards(page).nth(1).locator("[data-column-key]")).toHaveText(["INV-2", "100", "02.01.2026", "Получено: 40", "Ожидает"])
  const [name, amount] = await Promise.all(["merchant", "expectedAmount"].map((key) => cards(page).first().locator(`[data-column-key=${key}]`).boundingBox()))
  expect(Math.abs(name!.y - amount!.y)).toBeLessThan(4)
  expect(amount!.x + amount!.width).toBeGreaterThan(340)

  // «Настройка списка» rules the card as it rules the table.
  await more(page, "Настройка списка")
  await page.getByRole("dialog").getByText("Мерчант", { exact: true }).first().dblclick({ delay: 50 })
  await page.keyboard.press("Escape")
  await expect(cards(page).nth(0).locator("[data-column-key]").first()).toHaveText("INV-1")
})

test("a long name wraps and nothing goes beyond the screen", async ({ page }) => {
  await open(page, contractsUrl)
  for (const width of [320, 375, 430]) {
    await page.setViewportSize({ width, height: 760 })
    const [short, long] = [await cards(page).nth(0).boundingBox(), await cards(page).nth(2).boundingBox()]
    expect(long!.height).toBeGreaterThan(short!.height + 15)
    for (const box of [short, long]) expect(box!.x + box!.width).toBeLessThanOrEqual(width)
    await expect(page.getByRole("button", { name: "Фильтры", exact: true })).toBeInViewport({ ratio: 1 })
    await expect(page.getByRole("button", { name: "Еще", exact: true })).toBeInViewport({ ratio: 1 })
  }
})

test("a tap opens the row; a long press shows its commands and opens nothing", async ({ page }) => {
  await open(page, contractsUrl)
  await longPress(page, card(page, "D-2"))
  await expect(page.getByRole("menuitem", { name: "Выбрать", exact: true })).toBeVisible()
  await expect(page.getByRole("menuitem", { name: "Изменить" })).toBeVisible()
  await page.keyboard.press("Escape")
  await expect(page.getByRole("menu")).toHaveCount(0)
  expect(new URL(page.url()).pathname).toBe(contractsUrl)
  await card(page, "D-2").tap()
  await expect(page).toHaveURL(new RegExp(`/contracts/${uuid(2)}`), { timeout: 30_000 })
})

test("ticks appear once ticking has begun, and the commands take the place of the buttons", async ({ page }) => {
  const { actions } = await open(page, invoicesUrl)
  await expect(page.getByRole("checkbox")).toHaveCount(0)
  await longPress(page, card(page, "INV-1"))
  const top = (await card(page, "INV-3").boundingBox())!.y
  await page.getByRole("menuitem", { name: "Выбрать", exact: true }).tap()
  await expect(heading(page)).toHaveText("Выбрано 1")
  await expect(page.getByRole("checkbox")).toHaveCount(3)
  await card(page, "INV-2").tap()
  await expect(heading(page)).toHaveText("Выбрано 2")
  expect(new URL(page.url()).pathname).toBe(invoicesUrl)
  expect((await card(page, "INV-3").boundingBox())!.y).toBe(top)
  await expect(page.getByRole("button", { name: "Создать", exact: true })).toHaveCount(0)
  await expect(page.getByRole("link", { name: "Создать", exact: true })).toHaveCount(0)
  await expect(bar(page).getByRole("button")).toHaveText(["Провести", "Пометить на удаление"])
  await expect(bar(page).getByRole("button", { name: "Провести" })).toBeInViewport({ ratio: 1 })

  await bar(page).getByRole("button", { name: "Провести" }).tap()
  await expect.poll(() => actions.at(-1)?.ids).toEqual([uuid(1), uuid(2)])
  if (await heading(page).isVisible()) await page.getByRole("button", { name: "Отменить", exact: true }).tap()
  await expect(page.getByRole("checkbox")).toHaveCount(0)
  await expect(page.getByRole("link", { name: "Создать", exact: true })).toBeVisible()
})

test("«Еще» starts ticking with nothing ticked, takes all, and «Отменить» ends it", async ({ page }) => {
  await open(page, contractsUrl)
  await more(page, "Выбрать несколько")
  await expect(heading(page)).toHaveText("Выбрано 0")
  await expect(page.getByText("Коснитесь записей, которые нужно выбрать")).toBeVisible()
  await card(page, "D-4").tap()
  await expect(page.getByRole("checkbox", { checked: true })).toHaveCount(1)
  await page.getByRole("button", { name: "Выбрать все 5" }).tap()
  await expect(heading(page)).toHaveText("Выбрано 5")
  await page.getByRole("button", { name: "Отменить", exact: true }).tap()
  await expect(page.getByRole("checkbox")).toHaveCount(0)
})

test("«Еще» orders the list as the column headers do", async ({ page }) => {
  const { reads } = await open(page, contractsUrl)
  await more(page, "Сортировка")
  const sheet = page.getByRole("dialog", { name: "Сортировка" })
  await sheet.getByRole("button", { name: "Наименование" }).tap()
  await expect.poll(() => reads.at(-1)?.get("orderBy")).toBe("name")
  await expect(sheet.getByRole("button", { name: "Наименование" })).toContainText("по возрастанию")
  await sheet.getByRole("button", { name: "Наименование" }).tap()
  await expect.poll(() => reads.at(-1)?.get("orderBy")).toBe("-name")
  await sheet.getByRole("button", { name: "Готово" }).tap()
  await expect(sheet).toHaveCount(0)
})

const viewport = (page: Page) => page.locator("[data-radix-scroll-area-viewport]").filter({ has: cards(page) })
/** The card under the top edge of the list, and how far it is scrolled past it. */
const atTop = (page: Page) => viewport(page).evaluate((viewport) => {
  const edge = viewport.getBoundingClientRect().top
  const item = [...viewport.querySelectorAll<HTMLElement>("li[data-row-id]")].find((el) => el.getBoundingClientRect().bottom > edge + 1)!
  return { n: Number(item.dataset.rowId!.slice(-12)), offset: Math.round(edge - item.getBoundingClientRect().top) }
})

test("a long list keeps its place while pages come and go, and after a return from a card", async ({ page }) => {
  const { reads } = await open(page, contractsUrl, { pages: 8 })
  const scroll = (by: number) => viewport(page).evaluate(async (el, by) => {
    el.scrollBy(0, by)
    for (let frame = 0; frame < 3; frame++) await new Promise(requestAnimationFrame)
  }, by)
  let last = 1
  await expect.poll(async () => {
    await scroll(1500)
    const { n } = await atTop(page)
    // 1500 px hold 25 cards at most: a jump would skip more.
    expect(n - last).toBeGreaterThanOrEqual(0)
    expect(n - last).toBeLessThan(35)
    last = n
    return n
  }, { timeout: 40_000, intervals: [120] }).toBeGreaterThan(700)
  // Then back, past the pages that were dropped.
  await expect.poll(async () => {
    await scroll(-1500)
    const { n } = await atTop(page)
    expect(last - n).toBeGreaterThanOrEqual(0)
    expect(last - n).toBeLessThan(35)
    last = n
    return n
  }, { timeout: 40_000, intervals: [120] }).toBeLessThan(150)
  expect(reads.some((read) => read.get("before"))).toBe(true)
  // Only a part of the loaded cards is on the page.
  expect(await cards(page).count()).toBeLessThan(60)

  await page.waitForTimeout(400)
  const before = await atTop(page)
  const opened = page.locator(`li[data-row-id="${uuid(before.n + 3)}"]`)
  await opened.tap()
  await expect(page).toHaveURL(new RegExp(uuid(before.n + 3)), { timeout: 30_000 })
  await page.goBack()
  await expect(opened).toBeInViewport({ timeout: 30_000 })
  await expect(opened).toHaveAttribute("data-focused", "true")
  await expect.poll(async () => (await atTop(page)).n).toBe(before.n)
  expect(Math.abs((await atTop(page)).offset - before.offset)).toBeLessThan(3)
})

test("a wider screen keeps the table", async ({ page }) => {
  await page.setViewportSize({ width: 768, height: 900 })
  await installSession(page, { ...erpUser, isAdmin: true })
  await page.route("**/api/v1/**", (route) => {
    const { pathname } = new URL(route.request().url())
    if (pathname.endsWith("/meta/entities")) return json(route, [contractMeta])
    if (/\/meta\/contract$/i.test(pathname)) return json(route, contractMeta)
    if (/\/meta\/.+\/filters$/.test(pathname)) return json(route, [])
    if (pathname.endsWith("/catalog/contracts")) return json(route, { items: [contract(1)], hasMore: false, hasPrev: false, totalCount: 1 })
    return json(route, commonAPIResponse(pathname, { ...erpUser, isAdmin: true }) ?? [])
  })
  await page.goto(contractsUrl)
  await expect(page.locator("tr[data-row-id]")).toHaveCount(1, { timeout: 30_000 })
  await expect(cards(page)).toHaveCount(0)
  // «Обновить» is in «Еще» here as on a phone.
  await expect(page.getByRole("button", { name: "Обновить", exact: true })).toHaveCount(0)
})
