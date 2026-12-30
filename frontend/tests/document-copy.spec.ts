import { expect, test } from "@playwright/test"
import { minorUnitsSchema } from "@/lib/money"
import type { CreatePaymentInvoiceRequest, CreateGoodsIssueRequest, GoodsIssueResponse, CreateWorkOrderRequest, WorkOrderResponse } from "@/configuration/trade/types/generated/http-contracts"
import type { EntityMetadataResponse } from "@/types/generated/http-contracts"
import { commonAPIResponse, erpUser, ids, installSession, json } from "./helpers"

const admin = { ...erpUser, isAdmin: true }
const path = "/api/v1/document/goods-issue"
const route = "/documents/goods-issues"
const money = (value: string) => minorUnitsSchema.parse(value)
const issue: GoodsIssueResponse = {
  id: ids.token, number: "РН-020", date: "2026-09-20T12:00:00Z", posted: true, postedVersion: 1, deletionMark: false, version: 3,
  customerId: ids.merchant, warehouseId: ids.wallet, currencyId: ids.network, vatMode: "none", dueDate: "2026-10-04", allocationMode: "auto", totalAmount: money("7975"),
  basis: { refType: "CustomerOrder", refId: ids.adjustment }, customerOrderId: ids.adjustment,
  goods: [{ markingCodes: "0104601234567893215AbC123456789\x1d93abcd", lineId: ids.address, lineNo: 1, itemId: ids.outflow, quantity: 7.25, itemKind: "goods", unit: "шт", timeNorm: 0, tariff: money("0"), reserve: 2, orderLine: 41, price: money("1100"), amount: money("7975"), vatAmount: money("0"), total: money("7975") }],
  prepayment: [{ lineId: ids.wallet, lineNo: 1, customerOrderId: ids.adjustment, amount: money("500") }],
}
const meta: EntityMetadataResponse = {
  key: "goods_issue", name: "GoodsIssue", type: "document", routePrefix: "goods-issue",
  presentation: { singular: "Расходная накладная", plural: "Расходные накладные" },
  capabilities: {
    list: true, read: true, create: true, update: true, delete: false, setDeletionMark: false, post: false, unpost: false, repost: false,
    copy: true, batchAction: false, batchActionByFilter: false, exportList: false, printForms: false, relatedDocuments: false, movements: false,
  },
  fields: [
    { name: "number", type: "string", label: "Номер" }, { name: "date", type: "datetime", label: "Дата" },
    { name: "basis", type: "typed_ref", label: "Основание", allowedRefTypes: ["CustomerOrder"] },
    { name: "customerOrderId", type: "reference", referenceType: "customer_order", label: "Заказ покупателя", noCopy: true },
    { name: "dueDate", type: "date", label: "Срок оплаты", noCopy: true },
  ],
  tableParts: [{ name: "goods", label: "Товары", columns: [
    { name: "itemId", type: "reference", referenceType: "item", label: "Номенклатура", required: true },
    { name: "quantity", type: "number", valueScale: 10000, label: "Количество" },
    { name: "reserve", type: "number", valueScale: 10000, label: "Из резерва", noCopy: true },
    { name: "markingCodes", type: "string", label: "Коды Data Matrix", noCopy: true },
    { name: "orderLine", type: "integer", label: "Строка заказа", noTotal: true, noCopy: true },
  ] }, { name: "prepayment", label: "Зачёт авансов", noCopy: true, columns: [
    { name: "customerOrderId", type: "reference", referenceType: "customer_order", label: "Заказ" },
    { name: "amount", type: "money", label: "Сумма" },
  ] }],
}

for (const how of ["F9", "the button"]) {
  test(`${how} in the list copies an issue without the order it shipped`, async ({ page }) => {
    const writes: CreateGoodsIssueRequest[] = []
    await installSession(page, admin)
    await page.route("**/api/v1/**", (call) => {
      const request = call.request()
      const { pathname } = new URL(request.url())
      if (pathname === "/api/v1/meta/entities") return json(call, [meta])
      if (pathname === "/api/v1/meta/GoodsIssue" || pathname === "/api/v1/meta/goods_issue") return json(call, meta)
      if (pathname === `${path}/${issue.id}`) return json(call, issue)
      if (pathname === path && request.method() === "POST") {
        writes.push(request.postDataJSON())
        return json(call, { ...issue, id: ids.outflow, number: "РН-021", posted: false, version: 1 }, 201)
      }
      if (pathname === path) return json(call, { items: [issue], totalCount: 1, hasMore: false, hasPrev: false })
      if (pathname === "/api/v1/resolve-refs") return json(call, [])
      return json(call, commonAPIResponse(pathname, admin) ?? [])
    })
    await page.goto(route)
    await page.getByRole("cell", { name: issue.number, exact: true }).click()
    if (how === "F9") await page.keyboard.press("F9")
    else await page.locator("button:has(svg.lucide-copy)").click()

    await expect(page).toHaveURL(`${route}/new?copyFrom=${issue.id}`)
    await expect(page.locator('td[data-field="goods.0.quantity"] input')).toHaveValue("7.25")
    await expect(page.locator('td[data-field="goods.0.orderLine"] input')).toHaveValue("")
    await page.getByRole("button", { name: "Записать", exact: true }).click()
    await expect.poll(() => writes.length).toBe(1)
    const [{ goods, prepayment, ...header }] = writes
    expect(header).toMatchObject({ customerId: issue.customerId, warehouseId: issue.warehouseId })
    expect(header.date).not.toBe(issue.date)
    expect(prepayment ?? []).toEqual([])
    for (const field of ["number", "basis", "customerOrderId", "dueDate"]) expect(header).not.toHaveProperty(field)
    expect(goods).toMatchObject([{ itemId: ids.outflow, quantity: 7.25, price: "1100" }])
    for (const field of ["reserve", "orderLine", "markingCodes"]) expect(goods?.[0]).not.toHaveProperty(field)
  })
}

const job: WorkOrderResponse = {
  id: ids.token, number: "ЗН-020", date: issue.date, posted: true, postedVersion: 1, deletionMark: false, version: 3,
  customerId: ids.merchant, warehouseId: ids.wallet, currencyId: ids.network, vatMode: "none", totalAmount: money("1000"),
  responsibleId: ids.address, stateId: ids.wallet, status: "closed", closedAt: issue.date, appliedAdvance: money("300"), workshopStock: true,
  works: [{ lineId: ids.address, lineNo: 1, workCode: 23, itemId: ids.outflow, quantity: 1, itemKind: "work", unit: "шт", timeNorm: 0, coefficient: 0, tariff: money("0"), price: money("1000"), amount: money("1000"), vatAmount: money("0"), total: money("1000") }],
  materials: [{ markingCodes: "", lineId: ids.network, lineNo: 1, itemId: ids.adjustment, workCode: 23, quantity: 2, code: 2, supplied: 0, reserve: 0 }],
  performers: [{ lineId: ids.wallet, lineNo: 1, workCode: 23, employeeId: ids.address, share: 100 }],
}
const jobMeta: EntityMetadataResponse = {
  key: "work_order", name: "WorkOrder", type: "document", routePrefix: "work-order",
  presentation: { singular: "Заказ-наряд", plural: "Заказ-наряды" },
  capabilities: meta.capabilities,
  fields: [
    { name: "number", type: "string", label: "Номер" }, { name: "date", type: "datetime", label: "Дата" },
    { name: "stateId", type: "reference", referenceType: "work_order_state", label: "Состояние", noCopy: true },
    { name: "responsibleId", type: "reference", referenceType: "employee", label: "Ответственный", noCopy: true },
    { name: "appliedAdvance", type: "number", label: "Зачтено аванса", readOnly: true, noCopy: true },
    { name: "closedAt", type: "datetime", label: "Закрытие", readOnly: true, noCopy: true },
    { name: "workshopStock", type: "boolean", label: "Детали выдаются в цех", readOnly: true, noCopy: true },
  ],
  tableParts: [
    ...["works", "materials"].map((name) => ({ name, label: name === "works" ? "Работы" : "Материалы", columns: [
      { name: "workCode", type: "integer", label: "Код работы", noTotal: true },
      { name: "itemId", type: "reference", referenceType: "item", label: "Номенклатура", required: true },
      { name: "quantity", type: "number", valueScale: 10000, label: "Количество" },
    ] })),
    { name: "performers", label: "Исполнители", noCopy: true, columns: [{ name: "share", type: "number", label: "Доля" }] },
  ],
}

test("a completed job shows its own history and copies only the estimate", async ({ page }) => {
  const writes: CreateWorkOrderRequest[] = []
  const filters: (string | null)[] = []
  const api = "/api/v1/document/work-order"
  await installSession(page, admin)
  await page.route("**/api/v1/**", (call) => {
    const request = call.request()
    const { pathname, searchParams } = new URL(request.url())
    if (pathname === "/api/v1/meta/entities") return json(call, [jobMeta])
    if (pathname === "/api/v1/meta/WorkOrder" || pathname === "/api/v1/meta/work_order") return json(call, jobMeta)
    if (pathname === api + "/" + job.id) return json(call, job)
    if (pathname === "/api/v1/registers/work_order_history/records") {
      filters.push(searchParams.get("filter"))
      const record = { id: "key", period: issue.date, state: { name: "Заказ закрыт" }, author: { name: "Мастер Иванов" } }
      return json(call, { items: [record], totalCount: null, hasMore: false, hasPrev: false })
    }
    if (pathname === api && request.method() === "POST") {
      writes.push(request.postDataJSON())
      return json(call, { ...job, id: ids.outflow, number: "ЗН-021", posted: false, status: "draft", version: 1, performers: [] }, 201)
    }
    return json(call, commonAPIResponse(pathname, admin) ?? [])
  })
  await page.goto("/documents/work-orders/" + job.id)
  await page.getByText("История состояний", { exact: true }).click()
  await expect(page.getByText("Мастер Иванов")).toBeVisible()
  await expect(page.getByText("Заказ закрыт")).toBeVisible()
  expect(JSON.parse(filters[0]!)).toMatchObject([{ field: "work_order_id", operator: "eq", value: job.id }])
  await page.goto("/documents/work-orders/new?copyFrom=" + job.id)
  await expect(page.getByRole("tab", { name: /Исполнители.*0/ })).toBeVisible()
  await page.getByRole("button", { name: "Записать", exact: true }).click()
  await expect.poll(() => writes.length).toBe(1)
  const [copy] = writes
  expect(copy.works).toMatchObject([{ workCode: 23, itemId: ids.outflow }])
  expect(copy.materials).toMatchObject([{ workCode: 23, itemId: ids.adjustment }])
  expect(copy.works?.[0]?.lineId).not.toBe(ids.address)
  expect(copy.performers ?? []).toEqual([])
  for (const field of ["responsibleId", "stateId", "status", "closedAt", "appliedAdvance", "workshopStock"]) expect(copy).not.toHaveProperty(field)
})

test("Копия счёта сохраняет назначение и сумму, сбрасывает основание и проведение", async ({ page }) => {
  const base = "/api/v1/document/payment-invoice"
  const writes: CreatePaymentInvoiceRequest[] = []
  const invoice = { id: ids.token, number: "СО-024", date: issue.date, posted: true, postedVersion: 1, deletionMark: false, version: 3,
    basis: issue.basis, bankAccountId: ids.wallet, counterpartyId: ids.merchant, currencyId: ids.network, amount: money("1200"), purpose: "Детали" }
  const metadata: EntityMetadataResponse = {
    ...meta, key: "payment_invoice", name: "PaymentInvoice", routePrefix: "payment-invoice",
    presentation: { singular: "Счёт на оплату", plural: "Счета на оплату" }, tableParts: [],
    fields: [
      { name: "number", type: "string", label: "Номер" }, { name: "date", type: "datetime", label: "Дата" },
      { name: "basis", type: "typed_ref", label: "Основание", allowedRefTypes: ["CustomerOrder"], noCopy: true },
      { name: "bankAccountId", type: "reference", referenceType: "bank_account", label: "Банковский счёт" },
      { name: "counterpartyId", type: "reference", referenceType: "counterparty", label: "Плательщик" },
      { name: "currencyId", type: "reference", referenceType: "currency", label: "Валюта" },
      { name: "purpose", type: "string", label: "За что выставлен счёт" },
      { name: "amount", type: "money", label: "К оплате" },
    ],
  }
  await installSession(page, admin)
  await page.route("**/api/v1/**", call => {
    const req = call.request()
    const { pathname } = new URL(req.url())
    if (pathname === "/api/v1/meta/entities") return json(call, [metadata])
    if (pathname === "/api/v1/meta/PaymentInvoice" || pathname === "/api/v1/meta/payment_invoice") return json(call, metadata)
    if (pathname === base + "/" + invoice.id) return json(call, invoice)
    if (pathname === base && req.method() === "POST") {
      writes.push(req.postDataJSON())
      return json(call, { ...invoice, id: ids.outflow, number: "СО-025", posted: false, version: 1 }, 201)
    }
    if (pathname === base) return json(call, { items: [invoice], totalCount: 1, hasMore: false, hasPrev: false })
    if (pathname === "/api/v1/resolve-refs") {
      const { refs }: { refs: { refId: string; refType: string }[] } = req.postDataJSON()
      return json(call, refs.map(ref => ({ ...ref, presentation: ref.refId === ids.network ? "RUB" : "Основной",
        ...(ref.refId === ids.network && { currencyCode: "RUB", decimalPlaces: 2 }),
        entityType: "catalog", number: "", date: "", posted: false, deletionMark: false })))
    }
    return json(call, commonAPIResponse(pathname, admin) ?? [])
  })
  await page.goto("/documents/payment-invoices")
  await page.getByRole("cell", { name: invoice.number, exact: true }).click()
  await page.keyboard.press("F9")
  await expect(page.getByRole("textbox", { name: "За что выставлен счёт" })).toHaveValue("Детали")
  await expect(page.getByRole("textbox", { name: "К оплате" })).toBeEnabled()
  await page.getByRole("button", { name: "Записать", exact: true }).click()
  await expect.poll(() => writes.length).toBe(1)
  expect(writes[0]).toMatchObject({ amount: "1200", purpose: "Детали", bankAccountId: ids.wallet, counterpartyId: ids.merchant })
  for (const key of ["basis", "number", "posted", "id", "matches", "link"]) expect(writes[0]).not.toHaveProperty(key)
})
