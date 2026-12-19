import { expect, test, type Page } from "@playwright/test"
import { choose, commonAPIResponse, counterpartyMeta, ids, installSession, json } from "./helpers"
import type { JsonObject } from "../lib/json-value"

const listPath = "/catalogs/counterparties"
const stored = {
  id: ids.merchant, code: "CP-1", version: 1, deletionMark: false, isFolder: false,
  name: "Сохранённый", type: "supplier", legalForm: "individual", fullName: null, inn: null,
}

async function openCounterparty(page: Page, suffix: string) {
  const writes: JsonObject[] = []
  await installSession(page)
  await page.route("**/api/v1/**", route => {
    const request = route.request()
    const path = new URL(request.url()).pathname
    if (path === "/api/v1/meta/entities") return json(route, [counterpartyMeta])
    if (path === "/api/v1/meta/Counterparty") return json(route, counterpartyMeta)
    if (path.startsWith("/api/v1/catalog/counterparties")) {
      if (request.method() !== "GET") {
        writes.push(request.postDataJSON())
        return json(route, { ...stored, ...request.postDataJSON() })
      }
      return json(route, path.endsWith(stored.id) ? stored : { items: [], totalCount: 0, hasMore: false, hasPrev: false })
    }
    return json(route, commonAPIResponse(path) ?? [])
  })
  await page.goto(listPath + suffix)
  return writes
}
const legalForm = (page: Page) => page.getByLabel("Юр. форма *", { exact: true })

test("a new record starts with its fields' defaults, unchanged until the user types", async ({ page }) => {
  const writes = await openCounterparty(page, "/new")
  await expect(legalForm(page)).toContainText("Юрлицо")
  await expect(page.getByLabel("Тип *", { exact: true })).toContainText("Выберите")
  await expect(page.locator(`[data-tab-id="${listPath}/new"]`)).not.toHaveAttribute("data-dirty", "true")

  await page.getByLabel("Наименование *", { exact: true }).fill("Новый")
  await choose(page, "Тип *", "Покупатель")
  await page.getByRole("button", { name: "Записать", exact: true }).click()
  await expect.poll(() => writes).toMatchObject([{ name: "Новый", type: "customer", legalForm: "company" }])
})

test("the user's choice replaces the default and survives a switch of tabs", async ({ page }) => {
  await openCounterparty(page, "/new")
  await expect(legalForm(page)).toContainText("Юрлицо")
  await choose(page, "Юр. форма *", "ИП")
  await page.locator('[data-tab-id="/"]').click()
  await expect(page).toHaveURL(/\/$/)
  await page.locator(`[data-tab-id="${listPath}/new"]`).click()
  await expect(legalForm(page)).toContainText("ИП")
})

for (const [title, suffix] of [["a stored record", `/${stored.id}`], ["a copy", `/new?copyFrom=${stored.id}`]]) {
  test(`${title} keeps its own value instead of the default`, async ({ page }) => {
    await openCounterparty(page, suffix)
    await expect(page.getByLabel("Наименование *", { exact: true })).toHaveValue(stored.name)
    await expect(legalForm(page)).toContainText("Физлицо")
  })
}

test("a new table part line starts with its columns' defaults", async ({ page }) => {
  const writes: JsonObject[] = []
  const api = "/api/v1/document/typed-order"
  const order = { id: ids.outflow, version: 1, deletionMark: false, number: "T-1", posted: false, date: "2026-01-02T10:00:00Z",
    description: "Заказ", target: null, lines: [{ lineId: ids.wallet, lineNo: 1, target: null, quantity: 5 }] }
  const meta = {
    key: "typed_order", name: "TypedOrder", type: "document", routePrefix: "typed-order", presentation: { singular: "Заказ", plural: "Заказы" },
    fields: [{ name: "description", label: "Описание", type: "string" }],
    tableParts: [{ name: "lines", label: "Строки", columns: [{ name: "quantity", label: "Количество", type: "number", default: "1" }] }],
    capabilities: { list: true, read: true, create: false, update: true, delete: false, setDeletionMark: false, post: false, unpost: false,
      repost: false, copy: false, batchAction: false, batchActionByFilter: false, exportList: false, printForms: false, relatedDocuments: false, movements: false },
  }
  await installSession(page)
  await page.route("**/api/v1/**", route => {
    const request = route.request()
    const path = new URL(request.url()).pathname
    if (path === "/api/v1/meta/entities") return json(route, [meta])
    if (path.startsWith("/api/v1/meta/")) return json(route, path.endsWith("/filters") ? [] : meta)
    if (path === `${api}/${order.id}`) {
      if (request.method() === "PUT") writes.push(request.postDataJSON())
      return json(route, order)
    }
    return json(route, commonAPIResponse(path) ?? [])
  })
  await page.goto(`/documents/typed-orders/${order.id}`)
  const quantity = (line: number) => page.locator(`td[data-field="lines.${line}.quantity"] input`)
  await expect(quantity(0)).toHaveValue("5")
  await page.getByRole("button", { name: "Добавить строку" }).click()
  await expect(quantity(1)).toHaveValue("1")
  await page.getByRole("button", { name: "Записать", exact: true }).click()
  await expect.poll(() => writes[0]?.lines).toMatchObject([{ quantity: 5 }, { quantity: 1 }])
})
