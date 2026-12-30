import { expect, test } from "@playwright/test"
import { minorUnitsSchema } from "@/lib/money"
import type { GoodsIssueResponse } from "@/configuration/trade/types/generated/http-contracts"
import type { EntityMetadataResponse, EntitySummaryResponse } from "@/types/generated/http-contracts"
import { commonAPIResponse, erpUser, ids, installSession, json } from "./helpers"

const admin = { ...erpUser, isAdmin: true }
const path = "/api/v1/document/goods-issue"
const issue: GoodsIssueResponse = {
  id: ids.token, number: "РН-1", date: "2026-11-20T12:00:00Z", posted: true, postedVersion: 1, deletionMark: false, version: 3,
  customerId: ids.merchant, warehouseId: ids.wallet, currencyId: ids.network, vatMode: "none", allocationMode: "auto", totalAmount: minorUnitsSchema.parse("1000"),
  basis: null, goods: [],
}
const meta: EntityMetadataResponse = {
  key: "goods_issue", name: "GoodsIssue", type: "document", routePrefix: "goods-issue",
  presentation: { singular: "Расходная накладная", plural: "Расходные накладные" },
  capabilities: {
    list: true, read: true, create: true, update: true, delete: false, setDeletionMark: false, post: true, unpost: true, repost: true,
    copy: false, batchAction: false, batchActionByFilter: false, exportList: false, printForms: false, relatedDocuments: false, movements: false,
  },
  fields: [{ name: "number", type: "string", label: "Номер" }, { name: "date", type: "datetime", label: "Дата" }],
  tableParts: [],
}

test("a refusal to unpost a paid issue leads to the payments in the way", async ({ page }) => {
  await installSession(page, admin)
  await page.route("**/api/v1/**", (call) => {
    const { pathname } = new URL(call.request().url())
    if (pathname === "/api/v1/meta/entities") return json(call, [meta])
    if (pathname === "/api/v1/meta/GoodsIssue" || pathname === "/api/v1/meta/goods_issue") return json(call, meta)
    if (pathname === `${path}/${issue.id}/unpost`) return json(call, {
      code: "TRADE_SETTLEMENT_OVERDRAWN",
      message: "Расходная накладная РН-1: оплата и зачёт аванса станут больше её суммы. Сначала измените или отмените: ПКО-1, ПКО-2",
      details: { objects: [{ name: "ПКО-1", url: `/documents/cash-receipts/${ids.outflow}` }, { name: "ПКО-2" }] },
    }, 422)
    if (pathname === `${path}/${issue.id}`) return json(call, issue)
    return json(call, commonAPIResponse(pathname, admin) ?? [])
  })
  await page.goto(`/documents/goods-issues/${issue.id}`)
  await page.getByRole("button", { name: "Отменить проведение", exact: true }).click()

  const notice = page.locator("[data-sonner-toast]")
  await expect(notice).toContainText("Сначала измените или отмените: ПКО-1, ПКО-2")
  await expect(notice.getByRole("link")).toHaveText(["ПКО-1"])
  await notice.getByRole("link").click()
  await expect(page).toHaveURL(`/documents/cash-receipts/${ids.outflow}`, { timeout: 30_000 })
  await expect(notice).toHaveCount(0)
})

test("a saved draft hides Post and Delete actions when the user lacks post and delete permissions", async ({ page }) => {
  await installSession(page, erpUser)
  const draft: GoodsIssueResponse = { ...issue, posted: false, postedVersion: 0 }
  const entityItem: EntitySummaryResponse = { ...meta, readPermission: "document:goods_issue:read" }
  await page.route("**/api/v1/**", (call) => {
    const { pathname } = new URL(call.request().url())
    if (pathname === "/api/v1/auth/me/permissions") {
      return json(call, { items: ["document:goods_issue:read", "document:goods_issue:create", "document:goods_issue:update"] })
    }
    if (pathname === "/api/v1/meta/entities") return json(call, [entityItem])
    if (pathname === "/api/v1/meta/GoodsIssue" || pathname === "/api/v1/meta/goods_issue") return json(call, meta)
    if (pathname === `${path}/${draft.id}`) return json(call, draft)
    return json(call, commonAPIResponse(pathname, erpUser) ?? [])
  })
  await page.goto(`/documents/goods-issues/${draft.id}`)
  await expect(page.getByRole("button", { name: "Записать", exact: true })).toBeVisible()
  await expect(page.getByRole("button", { name: "Провести", exact: true })).toHaveCount(0)
  await expect(page.getByRole("button", { name: "Провести и закрыть", exact: true })).toHaveCount(0)
})
