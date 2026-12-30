import { expect, test, type Page } from "@playwright/test"
import { minorUnitsSchema } from "@/lib/money"
import type { GoodsIssueResponse, UpdateGoodsIssueRequest } from "@/configuration/trade/types/generated/http-contracts"
import type { EntityMetadataResponse, MetadataDocumentCapabilities } from "@/types/generated/http-contracts"
import { commonAPIResponse, erpUser, ids, installSession, json, press } from "./helpers"

// «Каталог» of a table part picks in the form itself: the number typed in
// «В документе» is how much of the item the document holds, and its lines
// change at once. Two lines of one item, with their own prices and order
// lines, stay two lines (review #16).
const admin = { ...erpUser, isAdmin: true }
const oil = { id: ids.token, code: "M-1", name: "Масло 5W-30", isFolder: false, version: 1, deletionMark: false, article: "", manufacturer: "", unit: "шт", kind: "goods", timeNorm: 0, hourly: false }
const bolt = { id: ids.wallet, code: "B-1", name: "Болт", isFolder: false, version: 1, deletionMark: false, article: "", manufacturer: "", unit: "шт", kind: "goods", timeNorm: 0, hourly: false }
const nut = { id: ids.network, code: "N-1", name: "Гайка", isFolder: false, version: 1, deletionMark: false, article: "", manufacturer: "", unit: "шт", kind: "goods", timeNorm: 0, hourly: false }
const money = (value: string) => minorUnitsSchema.parse(value)
const issue: GoodsIssueResponse = {
  id: ids.outflow, number: "РН-007", date: "2026-12-20T10:00:00Z", posted: false, postedVersion: 0, deletionMark: false, version: 3,
  customerId: ids.merchant, warehouseId: ids.address, currencyId: ids.adjustment, vatMode: "none", allocationMode: "auto", totalAmount: money("20500"), basis: null,
  goods: [
    { markingCodes: "", lineId: "l1", lineNo: 1, itemId: oil.id, quantity: 2, itemKind: "goods", unit: "шт", timeNorm: 0, tariff: money("0"), reserve: 0, price: money("10000"), amount: money("20000"), vatAmount: money("0"), total: money("20000"), item: { id: oil.id, name: oil.name } },
    { markingCodes: "", lineId: "l2", lineNo: 2, itemId: bolt.id, quantity: 1, itemKind: "goods", unit: "шт", timeNorm: 0, tariff: money("0"), reserve: 0, price: money("500"), amount: money("500"), vatAmount: money("0"), total: money("500"), item: { id: bolt.id, name: bolt.name } },
    { markingCodes: "", lineId: "l3", lineNo: 3, itemId: oil.id, quantity: 3, itemKind: "goods", unit: "шт", timeNorm: 0, tariff: money("0"), reserve: 0, price: money("9000"), amount: money("27000"), vatAmount: money("0"), total: money("27000"), orderLine: 7, item: { id: oil.id, name: oil.name } },
  ],
}
const capabilities: MetadataDocumentCapabilities = {
  list: true, read: true, create: true, update: true, delete: false, setDeletionMark: true,
  post: false, unpost: false, repost: false, copy: false, batchAction: false, batchActionByFilter: false,
  exportList: false, printForms: false, relatedDocuments: false, movements: false,
}
const issueMeta: EntityMetadataResponse = {
  key: "goods_issue", name: "GoodsIssue", type: "document", routePrefix: "goods-issue", capabilities,
  presentation: { singular: "Расходная накладная", plural: "Расходные накладные" },
  fields: [{ name: "number", type: "string", label: "Номер" }, { name: "date", type: "datetime", label: "Дата" }],
  tableParts: [{ name: "goods", label: "Товары", columns: [
    { name: "itemId", type: "reference", referenceType: "item", label: "Номенклатура", required: true },
    { name: "quantity", type: "number", valueScale: 10000, label: "Количество" },
    { name: "price", type: "money", label: "Цена" },
    { name: "orderLine", type: "integer", label: "Строка заказа", noTotal: true },
  ] }],
}
const itemMeta = {
  key: "item", name: "Item", type: "catalog", routePrefix: "items", presentation: { singular: "Номенклатура", plural: "Номенклатура" },
  fields: [{ name: "code", type: "string", label: "Код" }, { name: "name", type: "string", label: "Наименование" }],
}
const issuePath = `/api/v1/document/goods-issue/${issue.id}`

async function open(page: Page, writes: UpdateGoodsIssueRequest[], hierarchical = false, stored: GoodsIssueResponse = issue) {
  await installSession(page, admin)
  await page.route("**/api/v1/**", (route) => {
    const request = route.request()
    const { pathname } = new URL(request.url())
    if (pathname === "/api/v1/meta/entities") {
      const { fields: _fields, tableParts: _parts, ...summary } = issueMeta
      return json(route, [summary, { key: itemMeta.key, name: itemMeta.name, type: itemMeta.type, routePrefix: itemMeta.routePrefix, presentation: itemMeta.presentation,
        hierarchy: hierarchical ? { type: "groups_and_items", folderParentOnly: true } : undefined }])
    }
    if (["/api/v1/meta/goods_issue", "/api/v1/meta/GoodsIssue"].includes(pathname)) return json(route, issueMeta)
    if (["/api/v1/meta/item", "/api/v1/meta/Item"].includes(pathname)) return json(route, itemMeta)
    if (pathname === "/api/v1/catalog/items") return json(route, { items: [bolt, nut, oil], hasMore: false, hasPrev: false, totalCount: 3 })
    if (pathname === issuePath && request.method() === "PUT") {
      const body: UpdateGoodsIssueRequest = request.postDataJSON()
      writes.push(body)
      return json(route, { ...issue, version: issue.version + 1 })
    }
    if (pathname === issuePath) return json(route, stored)
    if (pathname === "/api/v1/resolve-refs") return json(route, [])
    return json(route, commonAPIResponse(pathname, admin) ?? [])
  })
  await page.goto(`/documents/goods-issues/${issue.id}`)
  await expect(page.locator('td[data-field="goods.2.quantity"] input')).toHaveValue("3")
}

const held = (page: Page, item: { name: string }) => page.getByRole("textbox", { name: `Количество «${item.name}»` })
// «3 строки» or «Строка 1 из 3» at the end of the part's command bar.
const lineCount = (page: Page) => page.getByRole("toolbar", { name: "Команды: Товары" })

test("a quantity typed in the catalog sets what the document holds and keeps the item's lines apart", async ({ page }) => {
  const writes: UpdateGoodsIssueRequest[] = []
  await open(page, writes)
  await page.getByRole("button", { name: "Каталог", exact: true }).click()
  await expect(held(page, oil)).toHaveValue("5")
  await expect(held(page, bolt)).toHaveValue("1")
  await expect(held(page, nut)).toHaveValue("")

  // 8 of oil: the three more go to its last line. Enter moves on.
  await held(page, oil).fill("8")
  await held(page, oil).press("Enter")
  await expect(held(page, oil)).toHaveValue("8")
  // A nut is new: a line at the end. − on the bolt takes its only line away.
  await held(page, nut).fill("2,5")
  await held(page, nut).press("Tab")
  await page.getByRole("button", { name: "Уменьшить «Болт»" }).click()
  await expect(held(page, bolt)).toHaveValue("")
  // Something it cannot take puts the cell back.
  await held(page, oil).fill("-4")
  await held(page, oil).press("Enter")
  await expect(held(page, oil)).toHaveValue("8")
  // Escape drops what was typed.
  await held(page, oil).fill("1")
  await held(page, oil).press("Escape")
  await expect(held(page, oil)).toHaveValue("8")

  await page.getByRole("button", { name: /^Строки/ }).click()
  await expect(page.getByRole("button", { name: "Строки", exact: true })).toHaveAttribute("aria-pressed", "true")
  await expect(lineCount(page)).toContainText(/(^|\D)3( строки)?$/)
  await expect(page.locator('td[data-field="goods.0.quantity"] input')).toHaveValue("2")
  await expect(page.locator('td[data-field="goods.1.quantity"] input')).toHaveValue("6")
  await expect(page.locator('td[data-field="goods.2.quantity"] input')).toHaveValue("2.5")

  await page.getByRole("button", { name: "Записать", exact: true }).click()
  await expect.poll(() => writes.length).toBe(1)
  expect(writes[0].goods).toMatchObject([
    { lineId: "l1", itemId: oil.id, quantity: 2, price: money("10000") },
    { lineId: "l3", itemId: oil.id, quantity: 6, price: money("9000"), orderLine: 7 },
    { itemId: nut.id, quantity: 2.5 },
  ])
})

test("«Итого» adds up the quantities, not the codes of the order's lines", async ({ page }) => {
  await open(page, [])
  const totals = page.locator("tr", { has: page.getByRole("cell", { name: "Итого", exact: true }) }).getByRole("cell")
  // №, item, quantity, price, order line.
  await expect(totals).toHaveText(["Итого", "", "6", "", ""])
})

test("Enter that confirms an input method's candidate adds nothing from the catalog", async ({ page }) => {
  await open(page, [])
  await page.getByRole("button", { name: "Каталог", exact: true }).click()
  await expect(held(page, bolt)).toHaveValue("1")
  const search = page.getByRole("textbox", { name: "Поиск в справочнике" })
  await search.focus()
  await search.dispatchEvent("keydown", { key: "Enter", isComposing: true })
  await expect(held(page, bolt)).toHaveValue("1")
  // The next Enter is the user's own.
  await search.press("Enter")
  await expect(held(page, bolt)).toHaveValue("2")
})

test("taking back what was added gives the lines as they were", async ({ page }) => {
  const writes: UpdateGoodsIssueRequest[] = []
  await open(page, writes)
  await page.getByRole("button", { name: "Каталог", exact: true }).click()
  await page.getByRole("button", { name: "Увеличить «Масло 5W-30»" }).click()
  await expect(held(page, oil)).toHaveValue("6")
  await page.getByRole("button", { name: "Уменьшить «Масло 5W-30»" }).click()
  await page.getByRole("button", { name: "Уменьшить «Масло 5W-30»" }).click()
  await page.getByRole("button", { name: "Уменьшить «Масло 5W-30»" }).click()
  await page.getByRole("button", { name: "Уменьшить «Масло 5W-30»" }).click()
  await expect(held(page, oil)).toHaveValue("2")
  await page.getByRole("button", { name: /^Строки/ }).click()
  // Less came off the last line until it was gone; the first one stays whole.
  await expect(lineCount(page)).toContainText(/(^|\D)2( строки)?$/)
  await expect(page.locator('td[data-field="goods.0.quantity"] input')).toHaveValue("2")
})

test("the «Подбор» window still moves its cart into the document", async ({ page }) => {
  const writes: UpdateGoodsIssueRequest[] = []
  await open(page, writes)
  await page.getByRole("button", { name: "Подбор: Номенклатура" }).click()
  const dialog = page.getByRole("dialog")
  await expect(dialog.getByText("Болт", { exact: true })).toBeVisible()
  // Enter adds the highlighted item (the first, «Болт») to the cart.
  await dialog.getByRole("textbox").first().press("Enter")
  await dialog.getByRole("button", { name: /Перенести в документ/ }).click()
  await expect(dialog).toBeHidden()
  // The bolt the document has grows its own line.
  await expect(page.locator('td[data-field="goods.1.quantity"] input')).toHaveValue("2")
  await expect(lineCount(page)).toContainText(/(^|\D)3( строки)?$/)
})

test("the «Подбор» window adds an item by double click only when both clicks land on it", async ({ page }) => {
  await open(page, [])
  await page.getByRole("button", { name: "Подбор: Номенклатура" }).click()
  const dialog = page.getByRole("dialog")
  const row = (item: typeof oil) => dialog.getByRole("option", { name: item.name })
  const picked = (item: typeof oil) => dialog.getByRole("textbox", { name: `Количество «${item.name}»` })

  // The pointer crossed the border of two rows, or the list moved under it.
  await press(page, row(bolt), 1)
  await press(page, row(nut), 2)
  await expect(row(nut)).toHaveAttribute("aria-selected", "true")
  await expect(picked(nut)).toHaveCount(0)
  // The first click only activated the window, so the page has the second one alone.
  await page.evaluate(() => window.dispatchEvent(new Event("blur")))
  await press(page, row(nut), 2)
  await expect(picked(nut)).toHaveCount(0)

  await row(nut).dblclick({ delay: 50 })
  await expect(picked(nut)).toHaveValue("1")
})

test("two quick clicks on «+» in the «Подбор» window add two", async ({ page }) => {
  await open(page, [])
  await page.getByRole("button", { name: "Подбор: Номенклатура" }).click()
  const dialog = page.getByRole("dialog")
  await dialog.getByRole("button", { name: "Добавить «Болт»" }).dblclick({ delay: 50 })
  await expect(dialog.getByRole("textbox", { name: "Количество «Болт»" })).toHaveValue("2")
})

for (const place of ["Каталог", "Подбор: Номенклатура"]) {
  test(`a group in «${place}» folds only by its own double click`, async ({ page }) => {
    await open(page, [], true)
    const parent = { ...oil, id: ids.address, isFolder: true, name: "Детали" }
    const child = { ...oil, id: ids.adjustment, isFolder: true, name: "Крепёж", parentId: parent.id }
    await page.route("**/api/v1/catalog/items?*", (route) => {
      const tree = new URL(route.request().url()).searchParams.get("limit") === "500"
      return json(route, { items: tree ? [parent, child] : [bolt], hasMore: false, hasPrev: false, totalCount: null })
    })
    await page.getByRole("button", { name: place, exact: true }).click()
    const group = page.getByRole("treeitem", { name: "Детали" })
    await expect(group).toHaveAttribute("aria-expanded", "false")
    await press(page, page.getByRole("treeitem", { name: "Все позиции" }), 1)
    await press(page, group, 2)
    await expect(group).toHaveAttribute("aria-selected", "true")
    await expect(group).toHaveAttribute("aria-expanded", "false")
    // The arrow folds by itself: two quick clicks leave the group as it was.
    await group.getByRole("button").dblclick({ delay: 50 })
    await expect(group).toHaveAttribute("aria-expanded", "false")
    await group.dblclick({ delay: 50 })
    await expect(group).toHaveAttribute("aria-expanded", "true")
  })
}

test("a column takes the width of its content only when both clicks land on its edge", async ({ page }) => {
  await open(page, [])
  const head = page.locator('[data-table-part="goods"] thead th').nth(1)
  const edge = head.locator(".cursor-col-resize")
  const width = () => head.evaluate((th) => Math.round(th.getBoundingClientRect().width))
  const before = await width()
  await press(page, page.locator('[data-table-part="goods"] thead th').first(), 1)
  await press(page, edge, 2)
  expect(await width()).toBe(before)
  await edge.dblclick({ delay: 50 })
  await expect.poll(width).not.toBe(before)
})

// The lines are the document's main content: they take the height the
// requisites leave, and the totals stay on the screen.
const lines = issue.goods ?? []
const long: GoodsIssueResponse = {
  ...issue,
  goods: Array.from({ length: 40 }, (_, index) => ({ ...lines[index % 3], lineId: `l${index + 1}`, lineNo: index + 1 })),
}
const totals = (page: Page) => page.locator('[data-table-part="goods"] tfoot td').first()

test("the totals of a long part are on the screen without scrolling the form", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 })
  await open(page, [], false, long)
  await expect(totals(page)).toBeInViewport({ ratio: 1 })
  await expect(page.locator('[data-field="goods.8.quantity"]')).toBeInViewport({ ratio: 1 })
  await expect(page.locator('[data-field="goods.39.quantity"]')).not.toBeInViewport()
  // The wheel over the lines moves the lines.
  await page.locator('[data-field="goods.1.quantity"]').hover()
  await page.mouse.wheel(0, 5000)
  await expect(page.locator('[data-field="goods.39.quantity"]')).toBeInViewport({ ratio: 1 })
  await expect(totals(page)).toBeInViewport({ ratio: 1 })
})

test("the lines take the whole form and give it back", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 })
  await open(page, [], false, long)
  const number = page.getByLabel("Номер", { exact: true })
  const row = (index: number) => page.locator(`[data-field="goods.${index}.quantity"]`)
  const rowsShown = () => page.locator('[data-table-part="goods"] tbody tr').evaluateAll((rows) => {
    const frame = rows[0].closest(".overflow-auto")!.getBoundingClientRect()
    return rows.filter((line) => { const box = line.getBoundingClientRect(); return box.top >= frame.top && box.bottom <= frame.bottom }).length
  })
  await number.fill("РН-100")
  const before = await rowsShown()
  await page.getByRole("button", { name: "Развернуть таблицу" }).click()
  await expect(number).toBeHidden()
  expect(await rowsShown()).toBeGreaterThan(before)
  await expect(totals(page)).toBeInViewport({ ratio: 1 })
  // The document's own commands stay, and so does the button in the catalog.
  await expect(page.getByRole("button", { name: "Записать", exact: true })).toBeVisible()
  await page.getByRole("button", { name: "Каталог", exact: true }).click()
  await expect(page.getByRole("button", { name: "Показать реквизиты" })).toBeVisible()
  await page.getByRole("button", { name: "Строки", exact: true }).click()

  // Another tab and back: the lines are still alone.
  await page.getByRole("button", { name: "Вкладка: Главное" }).click()
  await expect(row(1)).toHaveCount(0)
  await page.getByRole("button", { name: /^Вкладка: .*РН-/ }).click()
  await expect(row(1)).toBeVisible()
  await expect(number).toBeHidden()
  await page.getByRole("button", { name: "Показать реквизиты" }).click()
  await expect(number).toHaveValue("РН-100")
  await expect(page.getByRole("button", { name: "Развернуть таблицу" })).toBeVisible()
})

test("the lines rise over the requisites and turn back halfway", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 })
  await open(page, [], false, long)
  // The motion is held at a point of its way, so the test does not race it.
  const at = (progress: number) => page.evaluate((share) => {
    for (const motion of document.getAnimations()) {
      if (!(motion.effect instanceof KeyframeEffect) || !motion.effect.target?.matches("[data-covered]")) continue
      motion.pause()
      motion.currentTime = share * Number(motion.effect.getTiming().duration)
    }
    const part = document.querySelector('[data-table-part="goods"]')!
    return { top: part.getBoundingClientRect().top, totals: part.querySelector("tfoot td")!.getBoundingClientRect().bottom }
  }, progress)
  const press = async (name: string) => {
    await page.evaluate((label) => {
      document.querySelector<HTMLElement>(`button[aria-label="${label}"]`)!.click()
      // Held as soon as it starts; the one held before is not running.
      return new Promise<void>((resolve) => {
        const look = () => {
          const started = document.getAnimations().filter((motion) => motion.playState === "running"
            && motion.effect instanceof KeyframeEffect && motion.effect.target?.matches("[data-covered]"))
          if (!started.length) return void requestAnimationFrame(look)
          started.forEach((motion) => motion.pause())
          resolve()
        }
        look()
      })
    }, name)
  }
  const start = await at(0)
  await press("Развернуть таблицу")
  const first = await at(0)
  const middle = await at(0.3)
  expect(Math.abs(first.top - start.top)).toBeLessThan(2)
  expect(middle.top).toBeLessThan(start.top - 10)
  expect(Math.abs(middle.totals - start.totals)).toBeLessThan(2)
  // Pressed again on the way: it goes back from where it is, without a jump.
  await press("Показать реквизиты")
  expect(Math.abs((await at(0)).top - middle.top)).toBeLessThan(2)
  await page.evaluate(() => document.getAnimations().forEach((motion) => motion.finish()))
  await expect.poll(async () => Math.abs((await at(0)).top - start.top)).toBeLessThan(2)
  await expect(page.getByLabel("Номер", { exact: true })).toBeEditable()
})

test("reduced motion switches at once", async ({ page }) => {
  await page.emulateMedia({ reducedMotion: "reduce" })
  await open(page, [])
  await page.getByRole("button", { name: "Развернуть таблицу" }).click()
  expect(await page.evaluate(() => document.getAnimations().filter((motion) => motion.effect instanceof KeyframeEffect && motion.effect.target?.matches("[data-covered]")).length)).toBe(0)
  await expect(page.getByLabel("Номер", { exact: true })).toBeHidden()
})

test("a requisite in error comes back when the document cannot be saved", async ({ page }) => {
  const writes: UpdateGoodsIssueRequest[] = []
  await open(page, writes)
  const date = page.locator('[data-field="date"]')
  await date.locator('[role="button"]').click()
  await page.getByRole("button", { name: "Развернуть таблицу" }).click()
  await expect(date).toBeHidden()
  await page.getByRole("button", { name: "Записать", exact: true }).click()
  await expect(page.getByText("Заполните поле «Дата»")).toBeVisible()
  await expect(date).toBeVisible()
  expect(writes).toHaveLength(0)
})

test("on a low screen the wheel over the lines reaches the totals", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 420 })
  await open(page, [])
  await expect(totals(page)).not.toBeInViewport({ ratio: 1 })
  await page.locator('[data-table-part="goods"] thead').hover()
  await page.mouse.wheel(0, 5000)
  await expect(totals(page)).toBeInViewport({ ratio: 1 })
})

test("rare line commands sit in the part's menu", async ({ page }) => {
  const writes: UpdateGoodsIssueRequest[] = []
  await open(page, writes)
  await page.locator('[data-table-part="goods"] tbody tr').first().locator("td").first().click()
  await page.getByRole("button", { name: "Ещё команды: Товары" }).click()
  await page.getByRole("menuitem", { name: /^Переместить вниз/ }).click()
  await page.getByRole("button", { name: "Записать", exact: true }).click()
  await expect.poll(() => writes.length).toBe(1)
  expect(writes[0].goods?.map((line) => line.lineId)).toEqual(["l2", "l1", "l3"])
})

test("profile catalog picker opening", async ({ page }) => {
  test.skip(process.env.METAPUS_LIST_PROFILE !== "1", "Local performance profile")
  test.setTimeout(120000)
  let calls = 0
  let counts = 0
  page.on("request", (request) => {
    const url = new URL(request.url())
    if (url.pathname !== "/api/v1/catalog/items") return
    calls++
    if (url.searchParams.get("skipCount") !== "true") counts++
  })
  await open(page, [])
  const times: number[] = []
  for (let i = 0; i < 56; i++) {
    const start = performance.now()
    await page.getByRole("button", { name: "Каталог", exact: true }).click()
    await held(page, oil).waitFor()
    if (i >= 6) times.push(performance.now() - start)
    if (!i) console.log({ first: performance.now() - start, inputs: await page.getByRole("textbox", { name: /^Количество «/ }).count(), rows: await page.locator("tr").count() })
    await page.getByRole("button", { name: /^Строки/ }).click()
  }
  times.sort((a, b) => a - b)
  console.log({ calls, counts, p50: times[24], p95: times[47] })
})

test("the picker cancels a stale quantity search and never requests a count", async ({ page }) => {
  await open(page, [])
  const calls: URL[] = []
  let release!: () => void
  const delayed = new Promise<void>((resolve) => { release = resolve })
  await page.route("**/api/v1/catalog/items?*", async (route) => {
    const url = new URL(route.request().url())
    calls.push(url)
    const query = url.searchParams.get("search")
    if (query === "бол") await delayed
    return json(route, { items: query === "гай" ? [nut] : [bolt], hasMore: false, hasPrev: false, totalCount: null })
  })
  await page.getByRole("button", { name: "Подбор: Номенклатура" }).click()
  const dialog = page.getByRole("dialog")
  await expect(dialog.getByText("Болт", { exact: true })).toBeVisible()
  const search = dialog.getByRole("textbox", { name: "Поиск в справочнике" })
  const aborted = page.waitForEvent("requestfailed", (request) => new URL(request.url()).searchParams.get("search") === "бол")
  await search.fill("3*бол")
  await expect.poll(() => calls.at(-1)?.searchParams.get("search")).toBe("бол")
  await search.fill("3*гай")
  await expect(dialog.getByText("Гайка", { exact: true })).toBeVisible()
  release()
  await aborted
  await expect(dialog.getByText("Болт", { exact: true })).toBeHidden()
  expect(calls.map((url) => url.searchParams.get("skipCount"))).toEqual(["true", "true", "true"])
})

test("a saved group scopes the first page before the tree is ready", async ({ page }) => {
  await open(page, [], true)
  await page.evaluate((group) => localStorage.setItem("metapus-scoped-pick-group:" +
    JSON.stringify([localStorage.getItem("metapus-cache-scope"), "/catalog/items", []]), group), ids.address)
  const calls: URL[] = []
  const folder = { ...oil, id: ids.address, isFolder: true, name: "Детали" }
  let release!: () => void
  const delayed = new Promise<void>((resolve) => { release = resolve })
  await page.route("**/api/v1/catalog/items?*", async (route) => {
    const url = new URL(route.request().url())
    calls.push(url)
    const tree = url.searchParams.get("limit") === "500"
    if (tree) await delayed
    return json(route, { items: tree ? [folder] : [bolt], hasMore: false, hasPrev: false, totalCount: null })
  })
  await page.getByRole("button", { name: "Подбор: Номенклатура" }).click()
  const dialog = page.getByRole("dialog")
  await expect(dialog.getByText("Болт", { exact: true })).toBeVisible()
  release()
  await expect(dialog.getByRole("tree")).toContainText(folder.name)
  const pages = calls.filter((url) => url.searchParams.get("limit") === "50")
  expect(pages).toHaveLength(1)
  expect(JSON.parse(pages[0].searchParams.get("filter") ?? "[]")).toEqual([
    { field: "is_folder", operator: "eq", value: false },
    { field: "parent_id", operator: "in_hierarchy", value: folder.id },
  ])
  expect(calls.every((url) => url.searchParams.get("skipCount") === "true")).toBe(true)
})

test("reopening a picker reuses the loaded tree", async ({ page }) => {
  await open(page, [], true)
  let calls = 0
  await page.route("**/api/v1/catalog/items?*", async (route) => {
    const tree = new URL(route.request().url()).searchParams.get("limit") === "500"
    if (tree) calls++
    const folder = { ...oil, id: ids.address, isFolder: true, name: "Детали" }
    return json(route, { items: tree ? [folder] : [bolt], hasMore: false, hasPrev: false, totalCount: null })
  })
  for (let i = 0; i < 3; i++) {
    await page.getByRole("button", { name: "Подбор: Номенклатура" }).click()
    await expect(page.getByRole("dialog").getByRole("tree")).toContainText("Детали")
    await page.keyboard.press("Escape")
    await expect(page.getByRole("dialog")).toHaveCount(0)
  }
  expect(calls).toBe(1)
})

test("the first four pages of groups expose a continuation", async ({ page }) => {
  await open(page, [], true)
  const cursors: (string | null)[] = []
  await page.route("**/api/v1/catalog/items?*", (route) => {
    const params = new URL(route.request().url()).searchParams
    if (params.get("limit") !== "500") return json(route, { items: [bolt], hasMore: false, hasPrev: false, totalCount: null })
    cursors.push(params.get("after"))
    const i = cursors.length
    const folder = { ...oil, id: ids.address.slice(0, -1) + i, isFolder: true, name: "Группа " + i }
    return json(route, { items: [folder], hasPrev: i > 1, totalCount: null, hasMore: i < 5, nextCursor: i < 5 ? "c" + i : undefined })
  })
  await page.getByRole("button", { name: "Подбор: Номенклатура" }).click()
  const dialog = page.getByRole("dialog")
  const more = dialog.getByRole("button", { name: "Загрузить ещё группы" })
  await expect(more).toBeVisible()
  expect(cursors).toEqual([null, "c1", "c2", "c3"])
  await more.click()
  await expect(dialog.getByRole("treeitem", { name: "Группа 5" })).toBeVisible()
  await expect(more).toHaveCount(0)
  expect(cursors.at(-1)).toBe("c4")
})

test("closing the picker discards an unfinished tree", async ({ page }) => {
  await open(page, [], true)
  let release!: () => void
  const delayed = new Promise<void>((resolve) => { release = resolve })
  let trees = 0
  await page.route("**/api/v1/catalog/items?*", async (route) => {
    const tree = new URL(route.request().url()).searchParams.get("limit") === "500"
    const first = tree && ++trees === 1
    if (first) await delayed
    const folder = { ...oil, id: ids.address, isFolder: true, name: first ? "Старая группа" : "Новая группа" }
    return json(route, { items: tree ? [folder] : [bolt], hasMore: false, hasPrev: false, totalCount: null })
  })
  const trigger = page.getByRole("button", { name: "Подбор: Номенклатура" })
  await trigger.click()
  await expect.poll(() => trees).toBe(1)
  await page.keyboard.press("Escape")
  await expect(page.getByRole("dialog")).toHaveCount(0)
  release()
  await trigger.click()
  await expect(page.getByRole("dialog").getByRole("tree")).toContainText("Новая группа")
  expect(trees).toBe(2)
})
