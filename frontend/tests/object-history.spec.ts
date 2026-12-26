import { minorUnitsSchema } from "@/lib/money"
import { expect, test, type Page } from "@playwright/test"
import type { CustomerOrderResponse } from "@/configuration/trade/types/generated/http-contracts"
import type { DocumentStatusHistoryResponse, EntityMetadataResponse, ObjectHistoryRecord, ObjectHistoryResponse, ObjectVersionResponse } from "@/types/generated/http-contracts"
import { commonAPIResponse, erpUser, ids, installSession, json } from "./helpers"

const admin = { ...erpUser, isAdmin: true }
const order: CustomerOrderResponse = {
  id: ids.adjustment, number: "ЗК-021", date: "2026-09-20T12:00:00Z", posted: false, postedVersion: 0, deletionMark: false, version: 5,
  customerId: ids.merchant, warehouseId: ids.wallet, currencyId: ids.network, status: "completed", vatMode: "none", totalAmount: minorUnitsSchema.parse("0"), description: "Закрытый заказ",
}
const meta: EntityMetadataResponse = {
  key: "customer_order", name: "CustomerOrder", type: "document", routePrefix: "customer-order", history: true,
  presentation: { singular: "Заказ покупателя", plural: "Заказы покупателей" },
  capabilities: {
    list: true, read: true, create: true, update: true, delete: false, setDeletionMark: true,
    post: false, unpost: false, repost: false, copy: false, batchAction: false, batchActionByFilter: false,
    exportList: false, printForms: false, relatedDocuments: false, movements: false,
  },
  fields: [{ name: "description", type: "string", label: "Комментарий" }, { name: "number", type: "string" }],
  statuses: { field: "status", initial: "open", values: [{ value: "in_progress", label: "В работе" }, { value: "completed", label: "Выполнен" }] },
}
const orderPath = `/document/customer-order/${order.id}`

interface Served {
  meta?: Partial<EntityMetadataResponse>
  statuses?: () => DocumentStatusHistoryResponse
  /** The answer to a page of the history; null fails the request. */
  history?: (cursor: string | null) => ObjectHistoryResponse | null
  /** The lines after a write by the number of its record; null fails the request. */
  version?: (record: string) => ObjectVersionResponse | null
}

async function openOrder(page: Page, served: Served = {}) {
  const shown = { ...meta, ...served.meta }
  await installSession(page, admin)
  await page.route("**/api/v1/**", (route) => {
    const { pathname, searchParams } = new URL(route.request().url())
    if (pathname === "/api/v1/meta/entities") {
      const { fields: _fields, statuses: _statuses, ...summary } = shown
      return json(route, [summary])
    }
    if ([meta.key, meta.name].some((name) => pathname === `/api/v1/meta/${name}`)) return json(route, shown)
    if (pathname === `/api/v1${orderPath}`) return json(route, order)
    if (pathname === `/api/v1${orderPath}/status-history` && served.statuses) return json(route, served.statuses())
    if (pathname === `/api/v1${orderPath}/history`) {
      const answer = (served.history ?? (() => ({ items: [] })))(searchParams.get("cursor"))
      return answer ? json(route, answer) : json(route, { error: { code: "INTERNAL_ERROR", message: "сбой" } }, 500)
    }
    if (pathname.startsWith(`/api/v1${orderPath}/history/`)) {
      const answer = (served.version ?? (() => ({ parts: [], totals: [] })))(pathname.slice(-1))
      return answer ? json(route, answer) : json(route, { error: { code: "INTERNAL_ERROR", message: "сбой" } }, 500)
    }
    if (pathname === "/api/v1/resolve-refs") return json(route, [])
    return json(route, commonAPIResponse(pathname, admin) ?? [])
  })
  await page.goto(`/documents/customer-orders/${order.id}`)
}

const opener = (page: Page) => page.getByRole("button", { name: "История", exact: true })
const versions = (page: Page) => page.getByRole("navigation", { name: "Версии" })
const version = (page: Page) => page.getByRole("region", { name: "Версия", exact: true })
const rows = (page: Page) => version(page).locator("tbody tr")

const text = (value: string) => ({ kind: "text", text: value })
const rubles = (minor: string) => ({ kind: "money", text: minor, decimalPlaces: 2 })
const number = (value: string) => ({ kind: "number", text: value })
const record = (id: string, title: string, at: string, rest: Partial<ObjectHistoryRecord> = {}): ObjectHistoryRecord =>
  ({ id: `20000000-0000-4000-8000-00000000000${id}`, title, at, fields: [], parts: [], totals: [], ...rest })

type Change = ObjectHistoryRecord["fields"][number]
type Line = ObjectVersionResponse["parts"][number]["lines"][number]
type Cell = Line["cells"][number]
type Value = NonNullable<Cell["value"]>
const change = (label: string, values: Partial<Change>): Change => ({ label, hidden: false, derived: false, ...values })

const empty = { kind: "empty", text: "не заполнено" }
const cell = (value?: Value, rest: Partial<Cell> = {}): Cell => ({ value, hidden: false, derived: false, ...rest })
const columns = [
  { label: "Номенклатура", numeric: false, names: true }, { label: "Количество", numeric: true, names: false },
  { label: "Цена", numeric: true, names: false }, { label: "Всего", numeric: true, names: false },
]
const goods = (lines: Line[], rest: Partial<ObjectVersionResponse["parts"][number]> = {}) => ({ label: "Товары", columns, lines, complete: true, omitted: 0, ...rest })
const line = (kind: string, no: number, ...cells: Cell[]): Line => ({ kind, no, cells })

const edited = record("1", "Изменён, перепроведён", "2026-09-21T11:32:00", {
  author: "Мария Котова",
  fields: [
    change("Дата отгрузки", { old: { kind: "date", text: "2026-09-26" }, new: { kind: "date", text: "2026-09-28" } }),
    change("Ключ", { hidden: true }),
  ],
  parts: [{
    label: "Товары", omitted: 0,
    lines: [
      { kind: "changed", no: 1, title: "Колодки", changes: [change("Количество", { old: number("1"), new: number("3") })] },
      { kind: "removed", no: 2, title: "Фильтр", changes: [] },
    ],
  }],
  totals: [change("Сумма документа", { old: rubles("365000"), new: rubles("960000") })],
})
const created = record("2", "Создан", "2026-09-20T17:48:00")
const editedVersion: ObjectVersionResponse = {
  parts: [goods([
    line("changed", 1, cell(text("Колодки")), cell(number("3"), { was: number("1") }), cell(rubles("320000")), cell(rubles("960000"), { was: rubles("320000"), derived: true })),
    line("removed", 2, cell(text("Фильтр")), cell(number("1")), cell(rubles("45000")), cell(rubles("45000"))),
    line("changed", 2, cell(text("Масло"), { was: text("Антифриз") }), cell(number("1.5")), cell(undefined, { hidden: true }), cell(rubles("100"))),
    line("added", 3, cell(text("Свеча")), cell(number("4")), cell(empty), cell(rubles("0"))),
    line("same", 4, cell(text("Щётки")), cell(number("2")), cell(rubles("50000")), cell(rubles("100000"))),
  ])],
  totals: [change("Сумма документа", { old: rubles("365000"), new: rubles("960000") })],
}
const createdVersion: ObjectVersionResponse = {
  parts: [goods([line("same", 1, cell(text("Колодки")), cell(number("1")), cell(rubles("320000")), cell(rubles("320000")))])],
  totals: [change("Сумма документа", { new: rubles("365000") })],
}
const twoVersions: Served = {
  history: () => ({ items: [edited, created] }),
  version: (id) => id === "1" ? editedVersion : createdVersion,
}

test("a version shows its lines with the changes where they are", async ({ page }) => {
  await openOrder(page, twoVersions)
  await opener(page).click()
  await expect(page).toHaveURL(new RegExp(`/documents/customer-orders?/${order.id}/history$`))
  await expect(page.getByRole("heading", { level: 1, name: "История изменений" })).toBeVisible()
  await expect(page.getByText("Заказ покупателя ЗК-021", { exact: true })).toBeVisible()

  await expect(versions(page).getByRole("heading")).toHaveText(["21 сентября", "20 сентября"])
  await expect(versions(page).getByRole("button")).toHaveText([
    "11:32Мария КотоваУдалена строка: ФильтрДата отгрузки: 26.09.2026 → 28.09.2026и ещё 2", "17:48СистемаСоздан",
  ])
  await expect(version(page).getByRole("heading", { level: 2 })).toHaveText("21 сентября, 11:32 · Изменён, перепроведён")
  await expect(version(page)).toContainText("Мария Котова. Сравнение с предыдущей версией (20 сентября, 17:48)")
  await expect(version(page)).toContainText("Дата отгрузкибыло 26.09.2026 стало  28.09.2026")
  await expect(version(page)).toContainText("КлючЗначение изменено")

  await expect(rows(page)).toHaveText([
    /^1Колодкибыло 1 стало 33\s200,00было 3\s200,00 стало 9\s600,00$/,
    /^2Строка удаленаФильтр1450,00450,00$/,
    /^2Замененобыло Антифриз стало Масло1,5Значение изменено1,00$/,
    /^3Строка добавленаСвеча4—0,00$/,
    /^4Щётки2500,001\s000,00$/,
  ])
  await expect(rows(page).nth(1).locator("del")).toHaveText(["Фильтр", "1", "450,00", "450,00"])
  await expect(rows(page).nth(0).locator("del")).toHaveText(["1", /3\s200,00/])
  await expect(version(page)).toContainText(/Сумма документа: было 3\s650,00 стало\s+9\s600,00/)

  await page.getByRole("checkbox", { name: "Только изменённые строки" }).click()
  await expect(rows(page)).toHaveCount(4)
  await expect(version(page)).toContainText("Без изменений: 1 строка")

  await page.getByRole("link", { name: "Назад: Заказ покупателя" }).click()
  await expect(opener(page)).toBeVisible()
})

test("the arrows go through the versions", async ({ page }) => {
  await openOrder(page, twoVersions)
  await opener(page).click()
  const [newest, oldest] = [versions(page).getByRole("button").first(), versions(page).getByRole("button").last()]
  await expect(newest).toHaveAttribute("aria-current", "true")
  await newest.focus()
  await page.keyboard.press("ArrowDown")
  await expect(oldest).toBeFocused()
  await expect(oldest).toHaveAttribute("aria-current", "true")
  await expect(rows(page)).toHaveText([/^1Колодки13\s200,003\s200,00$/])
  await expect(version(page)).toContainText("Система. Первая запись в истории")
  await expect(version(page)).toContainText("При создании значения полей не записываются.")
  await page.keyboard.press("ArrowDown")
  await expect(oldest).toBeFocused()
  await page.keyboard.press("Home")
  await expect(newest).toBeFocused()
  await expect(rows(page)).toHaveCount(5)
})

test("an unsaved edit of the form waits for the way back", async ({ page }) => {
  await openOrder(page, twoVersions)
  await page.getByLabel("Комментарий").fill("ещё не записано")
  await opener(page).click()
  await expect(rows(page)).toHaveCount(5)
  await page.getByRole("link", { name: "Назад: Заказ покупателя" }).click()
  await expect(page.getByLabel("Комментарий")).toHaveValue("ещё не записано")
})

test("a version that cannot be restored shows what is recorded of it", async ({ page }) => {
  let broken = true
  await openOrder(page, {
    history: () => ({ items: [edited, created] }),
    version: (id) => {
      if (id === "2") return broken ? null : { parts: [goods([], { columns: [], complete: false })], totals: [] }
      return { parts: [goods([line("changed", 1, cell(text("Колодки")), cell(number("3"), { was: number("1") }), cell(), cell())], { complete: false, omitted: 122 })], totals: [] }
    },
  })
  await opener(page).click()
  await expect(rows(page)).toHaveText([/^1Колодкибыло 1 стало 3$/])
  await expect(version(page)).toContainText("Ещё 122 строки изменены, но что именно — не записано")
  await expect(version(page)).toContainText("Показаны только записанные изменения: остальные строки на этот момент восстановить нельзя")
  await versions(page).getByRole("button").last().click()
  await expect(version(page).getByRole("alert")).toContainText("Не удалось загрузить эту версию")
  broken = false
  await version(page).getByRole("button", { name: "Повторить" }).click()
  await expect(version(page)).toContainText("Строки на этот момент восстановить нельзя")
})

test("a long table opens with its changed lines", async ({ page }) => {
  const same = Array.from({ length: 101 }, (_, index) => line("same", index + 2, cell(text(`Позиция ${index}`)), cell(number("1")), cell(rubles("100")), cell(rubles("100"))))
  await openOrder(page, { ...twoVersions, version: () => ({ parts: [goods([editedVersion.parts[0].lines[0], ...same])], totals: [] }) })
  await opener(page).click()
  await expect(rows(page)).toHaveCount(1)
  await expect(version(page)).toContainText("Без изменений: 101 строка")
  await page.getByRole("checkbox", { name: "Только изменённые строки" }).click()
  await expect(rows(page)).toHaveCount(102)
})

test("the history loads by pages, passes the closed ones and repeats a failed one", async ({ page }) => {
  let broken = true
  await openOrder(page, {
    history: (cursor) => {
      if (cursor === null) return { items: [record("1", "Проведение отменено", "2026-09-21T11:32:00")], nextCursor: "closed" }
      if (cursor === "closed") return { items: [], nextCursor: "last" }
      return broken ? null : { items: [record("2", "Создан", "2026-09-21T09:15:00")] }
    },
  })
  await opener(page).click()
  await expect(version(page)).toContainText("Данные не изменились")
  await versions(page).getByRole("button", { name: "Показать ещё" }).click()
  await expect(versions(page).getByRole("alert")).toContainText("Не удалось загрузить историю")
  await expect(versions(page).getByText("Проведение отменено")).toBeVisible()
  broken = false
  await versions(page).getByRole("button", { name: "Повторить" }).click()
  await expect(versions(page).getByText("Создан", { exact: true })).toBeVisible()
  await expect(versions(page).getByRole("alert")).toHaveCount(0)
  await expect(versions(page).getByRole("button", { name: "Показать ещё" })).toHaveCount(0)
  await expect(versions(page).getByRole("heading")).toHaveCount(1)
})

test("an object without records says when the history began", async ({ page }) => {
  await openOrder(page, { meta: { statuses: undefined } })
  await opener(page).click()
  await expect(page.getByText("Изменений пока нет. История ведётся с момента включения.")).toBeVisible()
  await expect(page.getByRole("tab", { name: "Статусы" })).toHaveCount(0)
})

test("on a phone the version goes under the list", async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 })
  await openOrder(page, twoVersions)
  await page.goto(`/documents/customer-orders/${order.id}/history`)
  await expect(rows(page)).toHaveCount(5)
  const [list, shown] = [await versions(page).boundingBox(), await version(page).boundingBox()]
  expect(shown!.y).toBeGreaterThanOrEqual(list!.y + list!.height - 1)
  expect(shown!.height).toBeGreaterThan(300)
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375)
})

const work = { status: "in_progress", statusLabel: "В работе" }
const done = { status: "completed", statusLabel: "Выполнен" }
const closed: DocumentStatusHistoryResponse = {
  items: [
    { ...work, changedAt: "2026-09-20T12:00:00Z", durationSeconds: 8100 },
    { ...done, previousStatus: "in_progress", previousStatusLabel: "В работе", changedAt: "2026-09-20T14:15:00Z", durationSeconds: 93600 },
    { ...work, previousStatus: "completed", previousStatusLabel: "Выполнен", changedAt: "2026-09-21T16:15:00Z", durationSeconds: 2700 },
    { ...done, previousStatus: "in_progress", previousStatusLabel: "В работе", changedAt: "2026-09-21T17:00:00Z" },
  ],
  summary: [
    { ...work, totalSeconds: 10800, visits: 2, ongoing: false },
    { ...done, totalSeconds: 93600, visits: 2, ongoing: false },
  ],
  workSeconds: 10800,
}
const open: DocumentStatusHistoryResponse = {
  items: [{ ...work, changedAt: "2026-09-20T12:00:00Z", durationSeconds: 45 }],
  summary: [{ ...work, totalSeconds: 45, visits: 1, ongoing: true }],
  workSeconds: 45,
}

test("the tab of statuses shows the time in each and stops at a closed document", async ({ page }) => {
  let history = closed
  await openOrder(page, { statuses: () => history })
  await opener(page).click()
  await page.getByRole("tab", { name: "Статусы" }).click()
  await expect(page.getByText("До закрытия: 3 ч", { exact: true })).toBeVisible()
  await expect(page.getByRole("tabpanel", { name: "Статусы" }).getByRole("listitem")).toHaveCount(4)
  await expect(page.getByRole("tabpanel", { name: "Статусы" }).getByRole("listitem").nth(2)).toContainText("1 д 2 ч")
  await expect(page.getByRole("tabpanel", { name: "Статусы" }).getByRole("listitem").first()).toHaveText(/В работе → ВыполненСистема$/)
  await expect(page.getByText("сейчас")).toHaveCount(0)

  history = open
  await page.reload()
  await page.getByRole("tab", { name: "Статусы" }).click()
  await expect(page.getByText("45 с · сейчас")).toBeVisible()
})

test("the tab of statuses repeats a failed request and says where a derived status comes from", async ({ page }) => {
  let broken = true
  await openOrder(page, { meta: { fields: [...meta.fields, { name: "status", type: "string", readOnly: true }] }, statuses: () => open })
  await page.route(`**/api/v1${orderPath}/status-history`, (route) => broken ? json(route, {}, 500) : route.fallback())
  await opener(page).click()
  await page.getByRole("tab", { name: "Статусы" }).click()
  await expect(page.getByText("Статус ставит система по полям документа.")).toBeVisible()
  await expect(page.getByRole("tabpanel", { name: "Статусы" }).getByRole("alert")).toBeVisible()
  broken = false
  await page.getByRole("button", { name: "Повторить" }).click()
  await expect(page.getByText("45 с · сейчас")).toBeVisible()
})
