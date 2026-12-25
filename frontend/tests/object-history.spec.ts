import { minorUnitsSchema } from "@/lib/money"
import { expect, test, type Page } from "@playwright/test"
import type { CustomerOrderResponse } from "@/configuration/trade/types/generated/http-contracts"
import type { DocumentStatusHistoryResponse, EntityMetadataResponse, ObjectHistoryRecord, ObjectHistoryResponse } from "@/types/generated/http-contracts"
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
    if (pathname === "/api/v1/resolve-refs") return json(route, [])
    return json(route, commonAPIResponse(pathname, admin) ?? [])
  })
  await page.goto(`/documents/customer-orders/${order.id}`)
}

const opener = (page: Page) => page.getByRole("button", { name: "История", exact: true })
const panel = (page: Page) => page.getByRole("dialog", { name: "История", exact: true })

const text = (value: string) => ({ kind: "text", text: value })
const rubles = (minor: string) => ({ kind: "money", text: minor, decimalPlaces: 2 })
const number = (value: string) => ({ kind: "number", text: value })
const record = (id: string, title: string, at: string, rest: Partial<ObjectHistoryRecord> = {}): ObjectHistoryRecord =>
  ({ id: `20000000-0000-4000-8000-00000000000${id}`, title, at, fields: [], parts: [], totals: [], ...rest })

const edited = record("1", "Изменён и проведён", "2026-09-21T11:32:00", {
  author: "Мария Котова",
  fields: [
    { label: "Дата отгрузки", old: { kind: "date", text: "2026-09-26" }, new: { kind: "date", text: "2026-09-28" }, hidden: false },
    { label: "Комментарий", old: { kind: "empty", text: "не заполнено" }, new: text("срочно"), hidden: false },
    { label: "Ключ", hidden: true },
  ],
  parts: [{
    label: "Товары", omitted: 122,
    lines: [
      { kind: "changed", title: "Фильтр масляный", changes: [{ label: "Цена", old: rubles("12000"), new: rubles("11400"), hidden: false }] },
      { kind: "added", title: "Свеча зажигания", changes: [{ label: "Количество", new: number("4"), hidden: false }, { label: "Цена", new: rubles("8500"), hidden: false }] },
      { kind: "removed", title: "Недоступно", changes: [{ label: "Количество", old: number("1.5"), hidden: false }] },
      ...["4", "5", "6", "7"].map((n) => ({ kind: "added", title: `Строка ${n}`, changes: [] })),
    ],
  }],
  totals: [{ label: "Сумма", old: rubles("214000"), new: rubles("170800"), hidden: false }],
})

test("the history shows what each write changed", async ({ page }) => {
  await openOrder(page, { history: () => ({ items: [edited, record("2", "Проведение отменено", "2026-09-20T17:48:00")] }) })
  await opener(page).click()
  await expect(panel(page).getByText("Заказ покупателя ЗК-021", { exact: true })).toBeVisible()
  await expect(panel(page).getByRole("heading", { level: 3 })).toHaveText(["21 сентября", "20 сентября"])

  const first = panel(page).getByRole("region", { name: "21 сентября" })
  await expect(first).toContainText("11:32Изменён и проведёнМария Котова")
  await expect(first).toContainText("Дата отгрузкибыло 26.09.2026 →  стало 28.09.2026")
  await expect(first).toContainText("не заполнено")
  await expect(first).toContainText("КлючЗначение изменено")
  await expect(first).toContainText(/изменена строка Фильтр масляныйЦенабыло 120,00 →\s+стало 114,00/)
  await expect(first).toContainText("добавлена строка Свеча зажиганияКоличество 4 · Цена 85,00")
  await expect(first).toContainText("удалена строка НедоступноКоличество 1,5")
  await expect(first).toContainText(/Суммабыло 2\s140,00 →\s+стало 1\s708,00/)
  await expect(first).toContainText("Ещё 122 строки изменены, значения не сохранены")
  await expect(first.locator(".line-through").first()).toHaveText("26.09.2026")

  await expect(first.getByText("Строка 5")).toBeVisible()
  await expect(first.getByText("Строка 6")).toHaveCount(0)
  await first.getByRole("button", { name: "Показать все строки: 7" }).click()
  await expect(first.getByText("Строка 7")).toBeVisible()

  await expect(panel(page).getByRole("region", { name: "20 сентября" })).toContainText("17:48Проведение отмененоСистема")

  await page.keyboard.press("Escape")
  await expect(panel(page)).toHaveCount(0)
  await expect(opener(page)).toBeFocused()
})

test("the history loads by pages, passes the closed ones and repeats a failed one", async ({ page }) => {
  let broken = true
  await openOrder(page, {
    history: (cursor) => {
      if (cursor === null) return { items: [record("1", "Изменён", "2026-09-21T11:32:00")], nextCursor: "closed" }
      if (cursor === "closed") return { items: [], nextCursor: "last" }
      return broken ? null : { items: [record("2", "Создан", "2026-09-21T09:15:00")] }
    },
  })
  await opener(page).click()
  await panel(page).getByRole("button", { name: "Показать ещё" }).click()
  await expect(panel(page).getByRole("alert")).toContainText("Не удалось загрузить историю")
  await expect(panel(page).getByText("Изменён")).toBeVisible()
  broken = false
  await panel(page).getByRole("button", { name: "Повторить" }).click()
  await expect(panel(page).getByText("Создан")).toBeVisible()
  await expect(panel(page).getByRole("alert")).toHaveCount(0)
  await expect(panel(page).getByRole("button", { name: "Показать ещё" })).toHaveCount(0)
  await expect(panel(page).getByRole("heading", { level: 3 })).toHaveCount(1)
})

test("an object without records says when the history began", async ({ page }) => {
  await openOrder(page, { meta: { statuses: undefined } })
  await opener(page).click()
  await expect(panel(page).getByText("Изменений пока нет. История ведётся с момента включения.")).toBeVisible()
  await expect(panel(page).getByRole("tab")).toHaveCount(0)
})

test("on a phone the history takes the whole screen", async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 })
  await openOrder(page, { history: () => ({ items: [edited] }) })
  await opener(page).click()
  await expect(panel(page).getByText("Изменён и проведён")).toBeVisible()
  await expect.poll(async () => (await panel(page).boundingBox())?.x).toBe(0)
  expect((await panel(page).boundingBox())?.width).toBe(375)
  expect(await panel(page).evaluate((element) => element.scrollWidth <= element.clientWidth)).toBe(true)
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
  await panel(page).getByRole("tab", { name: "Статусы" }).click()
  await expect(panel(page).getByText("Всего в незакрытых: 3 ч", { exact: true })).toBeVisible()
  await expect(panel(page).getByRole("listitem")).toHaveCount(4)
  await expect(panel(page).getByRole("listitem").nth(1)).toContainText("1 д 2 ч")
  await expect(panel(page).getByRole("listitem").last()).toHaveText(/В работе → ВыполненСистема$/)
  await expect(panel(page).getByText("сейчас")).toHaveCount(0)

  await page.keyboard.press("Escape")
  history = open
  await opener(page).click()
  await panel(page).getByRole("tab", { name: "Статусы" }).click()
  await expect(panel(page).getByText("45 с · сейчас")).toBeVisible()
})
