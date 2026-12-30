import { expect, test, type Page } from "@playwright/test"
import { jsonObjectSchema, type JsonObject } from "../lib/json-value"
import type { EntityMetadataResponse } from "@/types/generated/http-contracts"
import { commonAPIResponse, ids, installSession, json } from "./helpers"

const customerAgingKey = "trade-customer-debt-aging"
const supplierAgingKey = "trade-supplier-debt-aging"

const agingMeta: JsonObject = {
  key: customerAgingKey,
  name: "Возраст задолженности покупателей",
  description: "Остатки задолженности по документам и договорам с разбивкой по настраиваемым интервалам просрочки или возраста.",
  filters: [
    { key: "as_of_date", type: "date", label: "На дату" },
    { key: "intervals", type: "string", label: "Интервалы (дн.)" },
    { key: "by_document_date", type: "boolean", label: "От даты документа" },
    { key: "include_advances", type: "boolean", label: "Включать авансы" },
  ],
  columns: [
    { key: "counterparty_id__name", label: "Плательщик", type: "reference", refIdKey: "counterparty_id", refRoute: "counterparty", refCategory: "catalog", sortable: true },
    { key: "settlement_document_label", label: "Документ расчётов", type: "string", sortable: true },
    { key: "due_date", label: "Срок оплаты", type: "date", sortable: true },
    { key: "overdue_days", label: "Просрочка, дн.", type: "string", sortable: true },
    { key: "aging_bucket", label: "Интервал", type: "string", sortable: true },
    { key: "currency", label: "Валюта", type: "string" },
    {
      key: "debt", label: "Долг", type: "money", align: "right", sortable: true,
      money: { currencyId: "currency_id", currencyCode: "currency", decimalPlaces: "currency_decimal_places" },
    },
    {
      key: "overdue_debt", label: "Просрочено", type: "money", align: "right", sortable: true,
      money: { currencyId: "currency_id", currencyCode: "currency", decimalPlaces: "currency_decimal_places" },
    },
  ],
  groupBy: [
    { key: "counterparty_id", label: "Плательщик" },
    { key: "aging_bucket", label: "Интервал" },
  ],
  totals: [
    { column: "debt", func: "sum", money: { currencyId: "currency_id", currencyCode: "currency", decimalPlaces: "currency_decimal_places" } },
    { column: "overdue_debt", func: "sum", money: { currencyId: "currency_id", currencyCode: "currency", decimalPlaces: "currency_decimal_places" } },
  ],
  exportFormats: ["csv", "xlsx"],
  availableFields: [
    { key: "counterparty_id", name: "counterparty_id", label: "Плательщик", type: "ref", kind: "dimension", refRoute: "counterparty", refCategory: "catalog", refPresentation: "name" },
    { key: "settlement_document_label", name: "settlement_document_label", label: "Документ расчётов", type: "string", kind: "dimension", sortable: true },
    { key: "due_date", name: "due_date", label: "Срок оплаты", type: "date", kind: "dimension", sortable: true },
    { key: "overdue_days", name: "overdue_days", label: "Просрочка, дн.", type: "integer", kind: "attribute", sortable: true },
    { key: "aging_bucket", name: "aging_bucket", label: "Интервал", type: "string", kind: "dimension", sortable: true },
    { key: "currency", name: "currency", label: "Валюта", type: "string", kind: "attribute" },
    { key: "debt", name: "debt", label: "Долг", type: "money", kind: "measure", sortable: true },
    { key: "overdue_debt", name: "overdue_debt", label: "Просрочено", type: "money", kind: "measure", sortable: true },
  ],
}

const agingRows = [
  {
    counterparty_id: ids.token,
    counterparty_id__name: "ООО Альфа",
    settlement_document_label: "Расходная накладная № РН-001",
    due_date: "2026-12-20",
    overdue_days: 0,
    aging_bucket: "1. В срок",
    currency_id: ids.network,
    currency: "RUB",
    currency_decimal_places: 2,
    debt: "100000",
    overdue_debt: "0",
  },
  {
    counterparty_id: ids.token,
    counterparty_id__name: "ООО Альфа",
    settlement_document_label: "Расходная накладная № РН-002",
    due_date: "2026-12-01",
    overdue_days: 14,
    aging_bucket: "3. 11–25 дн.",
    currency_id: ids.network,
    currency: "RUB",
    currency_decimal_places: 2,
    debt: "250000",
    overdue_debt: "250000",
  },
  {
    counterparty_id: ids.merchant,
    counterparty_id__name: "ИП Бета",
    settlement_document_label: "Заказ-наряд № ЗН-005",
    due_date: "2026-10-01",
    overdue_days: 75,
    aging_bucket: "5. Более 50 дн.",
    currency_id: ids.network,
    currency: "RUB",
    currency_decimal_places: 2,
    debt: "400000",
    overdue_debt: "400000",
  },
]

const baseCapabilities: EntityMetadataResponse["capabilities"] = {
  list: true, read: true, create: true, update: true, delete: false, setDeletionMark: true,
  post: true, unpost: true, repost: true, copy: true,
  batchAction: false, batchActionByFilter: false, exportList: false,
  printForms: false, relatedDocuments: true, movements: true,
}

const cashDeskMeta: EntityMetadataResponse = {
  key: "cash_desk",
  name: "CashDesk",
  type: "catalog",
  routePrefix: "cash-desk",
  presentation: { singular: "Касса", plural: "Кассы" },
  capabilities: { ...baseCapabilities, post: false, unpost: false, repost: false, relatedDocuments: false, movements: false },
  fields: [{ name: "name", label: "Наименование", type: "string", required: true }],
  tableParts: [],
}

const bankAccountMeta: EntityMetadataResponse = {
  key: "bank_account",
  name: "BankAccount",
  type: "catalog",
  routePrefix: "bank-account",
  presentation: { singular: "Банковский счёт", plural: "Банковские счета" },
  capabilities: { ...baseCapabilities, post: false, unpost: false, repost: false, relatedDocuments: false, movements: false },
  fields: [{ name: "name", label: "Наименование", type: "string", required: true }],
  tableParts: [],
}

const moneyTransferMeta: EntityMetadataResponse = {
  key: "money_transfer",
  name: "MoneyTransfer",
  type: "document",
  routePrefix: "money-transfer",
  presentation: {
    singular: "Перемещение денег",
    plural: "Перемещения денег",
    genitive: "перемещение денег",
    genitivePlural: "перемещений денег",
  },
  capabilities: baseCapabilities,
  fields: [
    { name: "number", label: "Номер", type: "string" },
    { name: "date", label: "Дата", type: "datetime", required: true },
    { name: "organizationId", label: "Организация", type: "reference", referenceType: "organization" },
    { name: "fromAccount", label: "Откуда", type: "typed_ref", required: true, allowedRefTypes: ["CashDesk", "BankAccount"] },
    { name: "toAccount", label: "Куда", type: "typed_ref", required: true, allowedRefTypes: ["CashDesk", "BankAccount"] },
    { name: "currencyId", label: "Валюта", type: "reference", referenceType: "currency", required: true },
    { name: "amount", label: "Сумма", type: "money", required: true },
    { name: "description", label: "Комментарий", type: "text" },
  ],
  tableParts: [],
}

const allEntities = [moneyTransferMeta, cashDeskMeta, bankAccountMeta]

async function setup(page: Page, permissions: string[], onQuery: (body: JsonObject) => void = () => {}) {
  await installSession(page)
  await page.route("**/api/v1/**", async route => {
    const url = new URL(route.request().url())
    if (url.pathname === "/api/v1/auth/me/permissions") return json(route, { items: permissions })
    if (url.pathname === "/api/v1/meta/entities") return json(route, allEntities)
    if (url.pathname === "/api/v1/meta/MoneyTransfer" || url.pathname === "/api/v1/meta/money_transfer") {
      return json(route, moneyTransferMeta)
    }
    if (url.pathname === "/api/v1/meta/CashDesk" || url.pathname === "/api/v1/meta/cash_desk") {
      return json(route, cashDeskMeta)
    }
    if (url.pathname === "/api/v1/meta/BankAccount" || url.pathname === "/api/v1/meta/bank_account") {
      return json(route, bankAccountMeta)
    }
    const common = commonAPIResponse(url.pathname)
    if (common !== undefined) return json(route, common)
    if (url.pathname === `/api/v1/reports/${customerAgingKey}/metadata`) return json(route, agingMeta)
    if (url.pathname.includes("variants")) return json(route, [])
    if (url.pathname === `/api/v1/reports/${customerAgingKey}` && route.request().method() === "POST") {
      onQuery(jsonObjectSchema.parse(route.request().postDataJSON()))
      return json(route, { items: agingRows, totalItems: agingRows.length, truncated: false })
    }
    return json(route, { items: [] })
  })
}

test("money section shows money transfers and both debt aging reports by permission", async ({ page }) => {
  test.setTimeout(60_000)
  await setup(page, [
    "document:money_transfer:read",
    `report:${customerAgingKey}:read`,
    `report:${supplierAgingKey}:read`,
  ])
  await page.goto("/")
  await page.getByRole("button", { name: "Деньги", exact: true }).click()
  await expect(page.getByRole("link", { name: "Перемещения денег" })).toBeVisible()
  await expect(page.getByRole("link", { name: "Возраст задолженности покупателей" })).toBeVisible()
  await expect(page.getByRole("link", { name: "Возраст задолженности поставщикам" })).toBeVisible()

  await page.getByRole("link", { name: "Возраст задолженности покупателей" }).click()
  await expect(page).toHaveURL(new RegExp(`/reports/${customerAgingKey}$`))
  await expect(page.getByRole("heading", { name: "Возраст задолженности покупателей" })).toBeVisible()
})

test("debt aging report passes custom intervals, renders rows and chronological pivot columns", async ({ page }) => {
  test.setTimeout(60_000)
  let query: JsonObject | undefined
  await setup(page, [`report:${customerAgingKey}:read`], body => { query = body })
  await page.goto(`/reports/${customerAgingKey}`)

  await expect(page.getByRole("heading", { name: "Возраст задолженности покупателей" })).toBeVisible()
  const intervalsInput = page.getByRole("textbox", { name: "Интервалы (дн.)" })
  await expect(intervalsInput).toBeVisible()
  await intervalsInput.fill("10, 25, 50")
  await page.getByLabel("Включать авансы").check()
  await page.getByRole("button", { name: "Сформировать", exact: true }).click()

  await expect.poll(() => query?.filters).toMatchObject({
    intervals: "10, 25, 50",
    include_advances: true,
  })
  await expect(page.getByRole("row").filter({ hasText: "ООО Альфа" }).first()).toContainText("1. В срок")
  await expect(page.getByRole("row").filter({ hasText: "ИП Бета" })).toContainText("5. Более 50 дн.")

  // Switch to Pivot view and verify buckets appear in chronological aging order.
  await page.getByRole("button", { name: "Сводная таблица", exact: true }).click()
  const colsSelect = page.getByRole("combobox", { name: "Колонки сводной таблицы" })
  await colsSelect.click()
  await page.getByRole("option", { name: "Интервал", exact: true }).click()

  const headers = await page.getByRole("table", { name: "Сводная таблица" }).locator("thead th").allTextContents()
  const idx1 = headers.findIndex(h => h.includes("1. В срок"))
  const idx3 = headers.findIndex(h => h.includes("3. 11–25 дн."))
  const idx5 = headers.findIndex(h => h.includes("5. Более 50 дн."))
  expect(idx1).toBeGreaterThan(0)
  expect(idx3).toBeGreaterThan(idx1)
  expect(idx5).toBeGreaterThan(idx3)
})

test("new money transfer form renders from/to compound account pickers", async ({ page }) => {
  test.setTimeout(60_000)
  await setup(page, [
    "document:money_transfer:read",
    "document:money_transfer:create",
    "catalog:cash_desk:read",
    "catalog:bank_account:read",
    "catalog:currency:read",
    "catalog:organization:read",
  ])
  await page.goto("/documents/money-transfers/new")
  await expect(page.locator('label[for="fromAccount"]')).toContainText("Откуда")
  await expect(page.locator('label[for="toAccount"]')).toContainText("Куда")
  await expect(page.locator('label[for="currencyId"]')).toContainText("Валюта")
  await expect(page.locator('label[for="amount"]')).toContainText("Сумма")
})
