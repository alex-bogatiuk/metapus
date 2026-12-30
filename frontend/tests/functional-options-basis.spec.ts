import { expect, test } from "@playwright/test"
import { minorUnitsSchema } from "@/lib/money"
import type { CreateGoodsIssueRequest, CustomerOrderResponse, GoodsIssueResponse } from "@/configuration/trade/types/generated/http-contracts"
import type { EntityMetadataResponse, MetadataDocumentCapabilities, OptionResponse } from "@/types/generated/http-contracts"
import { commonAPIResponse, erpUser, ids, installSession, json } from "./helpers"

const admin = { ...erpUser, isAdmin: true }
const date = "2026-09-20T12:00:00Z"
const order: CustomerOrderResponse = {
  id: ids.adjustment, number: "ЗК-020", date, posted: true, postedVersion: 1, deletionMark: false, version: 1,
  customerId: ids.merchant, warehouseId: ids.wallet, currencyId: ids.network, status: "confirmed", vatMode: "none", totalAmount: minorUnitsSchema.parse("7975"),
  description: "Исходный заказ",
}
const draft: GoodsIssueResponse = {
  id: ids.token, number: "", date, posted: false, postedVersion: 0, deletionMark: false, version: 0,
  customerId: order.customerId, warehouseId: order.warehouseId, currencyId: order.currencyId, vatMode: "none", allocationMode: "auto", totalAmount: minorUnitsSchema.parse("7975"),
  basis: { refType: "CustomerOrder", refId: order.id }, customerOrderId: order.id,
  goods: [{ markingCodes: "", lineId: ids.address, lineNo: 1, itemId: ids.outflow, quantity: 7.25, itemKind: "goods", unit: "шт", timeNorm: 0, tariff: minorUnitsSchema.parse("0"), reserve: 0, price: minorUnitsSchema.parse("1100"), amount: minorUnitsSchema.parse("7975"), vatAmount: minorUnitsSchema.parse("0"), total: minorUnitsSchema.parse("7975") }],
}
const saved = { ...draft, id: ids.outflow, number: "РН-020", version: 1 }
const disabledOrders: OptionResponse = {
  key: "orders", label: "Заказы покупателей", enabled: false, enabledByDefault: false, layer: "base", dependsOn: [],
}
const shipping = { ...disabledOrders, key: "shipping", label: "Отгрузка", enabled: true }
const capabilities: MetadataDocumentCapabilities = {
  list: true, read: true, create: true, update: true, delete: false, setDeletionMark: true,
  post: false, unpost: false, repost: false, copy: true, batchAction: false, batchActionByFilter: false,
  exportList: false, printForms: false, relatedDocuments: false, movements: false,
}
const orderMeta: EntityMetadataResponse = {
  key: "customer_order", name: "CustomerOrder", type: "document", routePrefix: "customer-order", option: disabledOrders.key,
  presentation: { singular: "Заказ покупателя", plural: "Заказы покупателей" }, capabilities,
  fields: [{ name: "description", type: "string", label: "Комментарий" }, { name: "number", type: "string" }],
  createBasedOn: [{
    target: "goods_issue", routePrefix: "goods-issue", label: "Расходная накладная",
    permission: "goods_issue:create", option: shipping.key,
  }],
}
const issueMeta: EntityMetadataResponse = {
  key: "goods_issue", name: "GoodsIssue", type: "document", routePrefix: "goods-issue", option: shipping.key,
  presentation: { singular: "Расходная накладная", plural: "Расходные накладные" }, capabilities,
  fields: [{ name: "number", type: "string" }, { name: "date", type: "datetime" }, { name: "basis", type: "typed_ref", allowedRefTypes: ["CustomerOrder"] }],
  tableParts: [{ name: "goods", label: "Товары", columns: [
    { name: "itemId", type: "reference", referenceType: "item", label: "Номенклатура", required: true },
    { name: "quantity", type: "number", valueScale: 10000, label: "Количество" },
  ] }],
}
const orderPath = `/api/v1/document/customer-order/${order.id}`
const issuePath = "/api/v1/document/goods-issue"
const basisPath = `${issuePath}/based-on/customer_order/${order.id}`

test("trade fills and saves a goods issue based on an order with a disabled option", async ({ page }) => {
  await installSession(page, admin)
  await page.route("**/api/v1/**", (route) => {
    const request = route.request()
    const { pathname } = new URL(request.url())
    if (pathname === "/api/v1/options") return json(route, [disabledOrders, shipping])
    if (pathname === "/api/v1/meta/entities") {
      return json(route, [orderMeta, issueMeta].map(({ fields: _fields, tableParts: _parts, createBasedOn: _targets, ...summary }) => summary))
    }
    for (const meta of [orderMeta, issueMeta]) {
      if ([meta.key, meta.name].some((name) => pathname === `/api/v1/meta/${name}`)) return json(route, meta)
    }
    if (pathname === orderPath) return json(route, order)
    if (pathname === basisPath && request.method() === "GET") return json(route, draft)
    if (pathname === issuePath && request.method() === "POST") return json(route, saved, 201)
    if (pathname === `${issuePath}/${saved.id}`) return json(route, saved)
    if (pathname === "/api/v1/resolve-refs") return json(route, [])
    return json(route, commonAPIResponse(pathname, admin) ?? [])
  })
  await page.goto(`/documents/customer-orders/${order.id}`)
  await expect(page.locator('[data-field="description"] input')).toHaveValue(order.description ?? "")
  await page.getByRole("button", { name: "Создать на основании", exact: true }).click()
  const filled = page.waitForResponse((response) =>
    new URL(response.url()).pathname === basisPath && response.request().method() === "GET" && response.ok(),
  )
  await page.getByRole("menuitem", { name: "Расходная накладная", exact: true }).click()
  await filled
  await expect(page).toHaveURL(`/documents/goods-issues/new?basisType=customer_order&basisId=${order.id}`)
  await expect(page.locator('td[data-field="goods.0.quantity"] input')).toHaveValue("7.25")

  const created = page.waitForResponse((response) =>
    new URL(response.url()).pathname === issuePath && response.request().method() === "POST" && response.status() === 201,
  )
  await page.getByRole("button", { name: "Записать", exact: true }).click()
  const payload: CreateGoodsIssueRequest = (await created).request().postDataJSON()
  expect(payload).toMatchObject({
    basis: { refType: "CustomerOrder", refId: order.id }, customerOrderId: order.id,
    goods: [{ itemId: ids.outflow, quantity: 7.25 }],
  })
  await expect(page).toHaveURL(`/documents/goods-issues/${saved.id}`)
  await expect(page.locator('td[data-field="goods.0.quantity"] input')).toHaveValue("7.25")
  // Nothing is created from an issue, so its form has no such button.
  await expect(page.getByRole("button", { name: "Записать", exact: true })).toBeVisible()
  await expect(page.getByRole("button", { name: "Создать на основании" })).toHaveCount(0)
})
