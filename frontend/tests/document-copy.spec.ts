import { expect, test } from "@playwright/test"
import { minorUnitsSchema } from "@/lib/money"
import type { CreateGoodsIssueRequest, GoodsIssueResponse } from "@/configuration/trade/types/generated/http-contracts"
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
  goods: [{ lineId: ids.address, lineNo: 1, itemId: ids.outflow, quantity: 7.25, reserve: 2, orderLine: 41, price: money("1100"), amount: money("7975"), vatAmount: money("0"), total: money("7975") }],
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
    for (const field of ["reserve", "orderLine"]) expect(goods?.[0]).not.toHaveProperty(field)
  })
}
