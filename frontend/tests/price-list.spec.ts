import { expect, test, type Page } from "@playwright/test"
import type { JsonObject } from "@/lib/json-value"
import type { ProcessingMetadataResponse } from "@/types/generated/http-contracts"
import { commonAPIResponse, erpUser, installSession, json } from "./helpers"

// Loading a supplier's price list (docs/automotive/price-lists.md): the file is
// sent once, its headers suggest the columns, the check asks for the decisions
// and only a check of those decisions opens the load.
const id = (n: number) => `20000000-0000-4000-8000-${String(n).padStart(12, "0")}`
const url = "/processings/load_price_list"
const [fileId, supplier, currency, bosch] = [id(1), id(2), id(3), id(4)]
const text = (name: string, label: string) => ({ name, label, type: "string" })
const meta: ProcessingMetadataResponse = {
  key: "load_price_list", label: "Загрузка прайсов поставщиков", description: "", subsystem: "Склад и закупки", url,
  permission: "processing:load_price_list:run", type: "processing",
  fields: [
    { name: "file", label: "Файл прайса", type: "file", required: true },
    { name: "supplierId", label: "Поставщик", type: "reference", referenceType: "counterparty" },
    { name: "currencyId", label: "Валюта прайса", type: "reference", referenceType: "currency" },
    { name: "rate", label: "Курс к валюте учёта", type: "decimal" },
    { name: "mode", label: "Режим", type: "enum", default: "replace", enumValues: [{ value: "replace", label: "Заменить предложения поставщика" }, { value: "update", label: "Обновить и добавить" }] },
    text("articleColumn", "Колонка артикула"), text("brandColumn", "Колонка бренда"), text("nameColumn", "Колонка наименования"), text("priceColumn", "Колонка цены"),
    text("stockColumn", "Колонка остатка"), text("deliveryColumn", "Колонка срока поставки"), text("multiplicityColumn", "Колонка кратности"), text("probabilityColumn", "Колонка вероятности"),
    { name: "brandId", label: "Бренд всего прайса", type: "reference", referenceType: "part_brand" },
    { name: "deliveryDays", label: "Срок поставки в днях", type: "integer" },
    { name: "maxChange", label: "Порог отклонения цены в процентах", type: "integer", default: "30" },
    { name: "changes", label: "Цены с отклонением", type: "enum", default: "hold", enumValues: [{ value: "hold", label: "Оставить прежние предложения" }, { value: "accept", label: "Загрузить новые цены" }] },
  ],
  tableParts: [{ name: "brands", label: "Неизвестные бренды", columns: [
    text("name", "Бренд в прайсе"),
    { name: "brandId", label: "Бренд", type: "reference", referenceType: "part_brand" },
    { name: "create", label: "Создать новый", type: "boolean" },
  ] }],
  commands: [
    { key: "columns", label: "Прочитать колонки", mode: "view", permission: "", preview: true, sensitive: false },
    { key: "check", label: "Проверить", mode: "atomic", permission: "", preview: false, sensitive: false },
    { key: "load", label: "Загрузить", mode: "atomic", permission: "", preview: false, sensitive: false },
  ],
}
const rows: Record<string, { id: string; code: string; name: string }> = {
  counterparties: { id: supplier, code: "SUP-1", name: "ООО «Детали»" },
  currencies: { id: currency, code: "RUB", name: "Рубль" },
  "part-brands": { id: bosch, code: "BR-1", name: "Bosch" },
}
const catalogs = [["counterparty", "counterparties", "Контрагенты"], ["currency", "currencies", "Валюты"], ["part_brand", "part-brands", "Бренды запчастей"]].map(([key, routePrefix, plural]) => ({
  key, name: key, type: "catalog", routePrefix, readPermission: `catalog:${key}:read`, presentation: { singular: plural, plural },
}))
const counters = { lines: 5, added: 1, changed: 1, same: 1, removed: 2, held: 1, skipped: 0, unbranded: 2, recurrency: 0, currency: "RUB", decimalPlaces: 2 }
const deviations = [{ line: 4, article: "OC90", brand: "Bosch", name: "Фильтр", oldPrice: "10000", newPrice: "15000" }]

async function setup(page: Page) {
  const sent: { chunks: number; runs: { command: string; params: JsonObject }[] } = { chunks: 0, runs: [] }
  await installSession(page)
  await page.route("**/api/v1/**", (route) => {
    const request = route.request()
    const { pathname } = new URL(request.url())
    const path = pathname.slice("/api/v1".length)
    if (path === "/auth/me/permissions") return json(route, { items: [meta.permission, ...catalogs.map((catalog) => catalog.readPermission), "document:price_list_load:read"] })
    if (path === "/meta/entities") return json(route, catalogs)
    if (path === url) return json(route, meta)
    if (path === `${url}/jobs`) return json(route, [])
    if (path === `${url}/files`) return json(route, { id: fileId, chunkSize: 16, chunks: Math.ceil(request.postDataJSON().size / 16) }, 201)
    if (path.startsWith(`${url}/files/${fileId}/chunks/`)) {
      sent.chunks++
      return route.fulfill({ status: 204 })
    }
    if (path === `${url}/commands/columns/preview`) return json(route, { message: "", data: {
      fileName: "прайс.csv", headers: ["Артикул", "Производитель", "Описание", "Цена", "Склад"], rows: [["OC 90", "BOSCH", "Фильтр", "150,00", "4"]],
    } })
    const run = /\/commands\/(check|load)\/run$/.exec(path)
    if (run) {
      sent.runs.push({ command: run[1], params: request.postDataJSON() })
      return json(route, { jobId: id(100 + sent.runs.length) }, 202)
    }
    const job = /\/commands\/(check|load)\/jobs\/([^/]+)(\/\w+)?$/.exec(path)
    if (job) {
      const index = Number(job[2].slice(-3)) - 101
      if (job[3] === "/parameters") return json(route, sent.runs[index].params)
      if (job[3] === "/errors") return json(route, [])
      const loaded = job[1] === "load"
      const resolved = index > 0
      return json(route, {
        id: job[2], status: "completed", checkpoint: 0, fileName: "", fileSize: 0, errorCode: "", errorMessage: "",
        progress: { phase: "Чтение файла", rows: 5, applied: loaded ? 3 : 0, bytesRead: 0, errorCount: 0 },
        result: { message: loaded ? "Прайс загружен." : "Проверено строк: 5.", data: {
          ...counters, unbranded: resolved ? 0 : 2, deviations, deviationCount: 1,
          brands: resolved ? null : [{ name: "MANN", lines: 1, example: "Фильтр масляный" }, { name: "BOSCH GMBH", lines: 1, example: "Свеча" }], brandCount: resolved ? 0 : 2,
          ...(loaded ? { rate: "1", documentId: id(50), documentNumber: "ПЛ-00001" } : {}),
        } },
      })
    }
    const lookup = /^\/catalog\/([\w-]+)\/lookup$/.exec(path)
    if (lookup && rows[lookup[1]]) return json(route, { items: [rows[lookup[1]]], hasMore: false })
    return json(route, commonAPIResponse(pathname, { ...erpUser, isAdmin: false }) ?? { items: [], hasMore: false, hasPrev: false, totalCount: 0 })
  })
  return sent
}

async function pick(page: Page, field: ReturnType<Page["getByRole"]>, option: string) {
  await field.click()
  await page.getByRole("option", { name: new RegExp(option) }).first().click()
}

const send = (page: Page) => page.getByLabel("Файл прайса").setInputFiles({ name: "прайс.csv", mimeType: "text/csv", buffer: Buffer.from("Артикул;Производитель;Описание;Цена;Склад\nOC 90;BOSCH;Фильтр;150,00;4\n") })

test("a price list is sent, mapped, checked, decided on and loaded", async ({ page }) => {
  const sent = await setup(page)
  await page.goto(url)
  await expect(page.getByRole("button", { name: "Проверить прайс" })).toHaveCount(0)
  await send(page)

  await expect(page.getByRole("combobox", { name: "Колонка артикула" })).toHaveText("Артикул")
  await expect(page.getByRole("combobox", { name: "Колонка бренда" })).toHaveText("Производитель")
  await expect(page.getByRole("combobox", { name: "Колонка остатка" })).toHaveText("Склад")
  await expect(page.getByRole("combobox", { name: "Колонка кратности" })).toHaveText("Нет в файле")
  await expect(page.getByText("OC 90")).toBeVisible()
  await expect(page.getByText("прайс.csv")).toBeVisible()
  expect(sent.chunks).toBeGreaterThan(1)

  const check = page.getByRole("button", { name: "Проверить прайс" })
  await expect(check).toBeDisabled()
  await expect(page.getByText("Укажите: поставщика, валюту.")).toBeVisible()
  await pick(page, page.locator("#supplierId"), "Детали")
  await pick(page, page.locator("#currencyId"), "Рубль")
  await check.click()

  await expect(page.getByRole("heading", { name: "Неизвестные бренды: 2" })).toBeVisible()
  await expect(page.getByText("Чтение файла")).toHaveCount(0)
  expect(sent.runs[0]).toMatchObject({ command: "check", params: { file: fileId, supplierId: supplier, currencyId: currency, articleColumn: "Артикул", brandColumn: "Производитель", brandId: null, rate: null, mode: "replace", maxChange: 30, changes: "hold", brands: [] } })
  await expect(page.getByRole("region", { name: "Отклонения цен" }).getByRole("row", { name: /OC90/ })).toContainText("+50 %")

  const load = page.getByRole("button", { name: "Загрузить прайс" })
  await expect(load).toBeEnabled()
  await page.getByRole("combobox", { name: "Решение по бренду «BOSCH GMBH»" }).click()
  await page.getByRole("option", { name: "Это другой бренд" }).click()
  await expect(load).toBeDisabled()
  await expect(page.getByRole("button", { name: "Проверить с решениями" })).toBeDisabled()
  await pick(page, page.getByRole("group", { name: "Бренд для «BOSCH GMBH»" }).getByRole("combobox"), "Bosch")
  await page.getByRole("button", { name: "Создать все нерешённые (1)" }).click()
  await page.getByRole("button", { name: "Проверить с решениями" }).click()

  await expect(page).toHaveURL(new RegExp(id(102)))
  const brands = [{ name: "BOSCH GMBH", create: false, brandId: bosch }, { name: "MANN", brandId: null, create: true }]
  expect(sent.runs[1]).toMatchObject({ command: "check", params: { file: fileId, brands } })
  await expect(page.getByRole("heading", { name: /Неизвестные бренды/ })).toHaveCount(0)
  await load.click()

  await expect(page.getByRole("link", { name: "Загрузка прайс-листа ПЛ-00001" })).toHaveAttribute("href", `/documents/price-list-loads/${id(50)}`)
  expect(sent.runs[2]).toMatchObject({ command: "load", params: { file: fileId, brands } })
  expect(sent.runs[2].params).toEqual(sent.runs[1].params)
  await expect(load).toHaveCount(0)
})

test("the parameters and the decisions stay in the form after a check", async ({ page }) => {
  const sent = await setup(page)
  await page.goto(url)
  await send(page)
  await pick(page, page.locator("#supplierId"), "Детали")
  await pick(page, page.locator("#currencyId"), "Рубль")
  await page.getByRole("button", { name: "Проверить прайс" }).click()
  await page.getByRole("button", { name: "Создать все нерешённые (2)" }).click()
  await page.getByRole("button", { name: "Проверить с решениями" }).click()
  await expect(page).toHaveURL(new RegExp(id(102)))
  await page.getByRole("link", { name: "Вернуться к параметрам" }).click()
  await expect(page.getByRole("combobox", { name: "Колонка артикула" })).toHaveText("Артикул")
  await expect(page.getByRole("region", { name: "Решения по брендам" }).getByRole("row", { name: /MANN/ })).toContainText("Создать новый бренд")
  await page.getByRole("button", { name: "Проверить прайс" }).click()
  await expect.poll(() => sent.runs.length).toBe(3)
  expect(sent.runs[2].params).toEqual(sent.runs[1].params)
})
