import { test } from "@playwright/test"
import { appendFileSync } from "node:fs"
import type { CustomerOrderResponse } from "@/configuration/trade/types/generated/http-contracts"
import type { DocumentStatusHistoryResponse, EntityMetadataResponse } from "@/types/generated/http-contracts"
import { commonAPIResponse, erpUser, ids, installSession, json } from "./helpers"

const admin = { ...erpUser, isAdmin: true }
const order: CustomerOrderResponse = {
  id: ids.adjustment, number: "ЗК-021", date: "2026-09-20T12:00:00Z", posted: false, postedVersion: 0, deletionMark: false, version: 5,
  customerId: ids.merchant, warehouseId: ids.wallet, currencyId: ids.network, status: "completed", description: "Закрытый заказ",
}
const meta: EntityMetadataResponse = {
  key: "customer_order", name: "CustomerOrder", type: "document", routePrefix: "customer-order",
  presentation: { singular: "Заказ покупателя", plural: "Заказы покупателей" },
  capabilities: {
    list: true, read: true, create: true, update: true, delete: false, setDeletionMark: true,
    post: false, unpost: false, repost: false, copy: false, batchAction: false, batchActionByFilter: false,
    exportList: false, printForms: false, relatedDocuments: false, movements: false,
  },
  fields: [{ name: "description", type: "string", label: "Комментарий" }, { name: "number", type: "string" }],
  statuses: { field: "status", initial: "open", values: [{ value: "in_progress", label: "В работе" }, { value: "completed", label: "Выполнен" }] },
}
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


const out = process.env.PROBE_OUT!
for (const path of ["/login", "/", `/documents/customer-orders/${order.id}`]) {
  test(`probe ${path}`, async ({ page }) => {
    const seen: string[] = []
    page.on("console", (m) => { if (["error", "warning"].includes(m.type())) seen.push(`[${m.type()}] ${m.text()}`) })
    page.on("pageerror", (e) => seen.push(`[pageerror] ${e.message}`))
    if (path !== "/login") await installSession(page, admin)
    await page.addInitScript(() => {
      const raw = localStorage.getItem("metapus-user-prefs"); const v = raw ? JSON.parse(raw) : { state: {}, version: 0 }
      v.state.interface = { ...(v.state.interface ?? {}), theme: "dark" }; localStorage.setItem("metapus-user-prefs", JSON.stringify(v))
      document.addEventListener("DOMContentLoaded", () => { (window as unknown as { darkAtDCL: boolean }).darkAtDCL = document.documentElement.classList.contains("dark") })
    })
    await page.route("**/api/v1/**", (route) => {
      const { pathname } = new URL(route.request().url())
      if (pathname === "/api/v1/meta/entities") {
        const { fields: _f, statuses: _s, ...summary } = meta
        return json(route, [summary])
      }
      if ([meta.key, meta.name].some((name) => pathname === `/api/v1/meta/${name}`)) return json(route, meta)
      if (pathname === `/api/v1/document/customer-order/${order.id}`) return json(route, order)
      if (pathname === `/api/v1/document/customer-order/${order.id}/status-history`) return json(route, closed)
      if (pathname === "/api/v1/resolve-refs") return json(route, [])
      return json(route, commonAPIResponse(pathname, admin) ?? [])
    })
    const response = await page.goto(path)
    const html = (await response!.text()).match(/<head>[\s\S]{0,900}/)?.[0]
    await page.waitForLoadState("networkidle")
    if (path.startsWith("/documents")) await page.getByRole("button", { name: "История статусов" }).waitFor()
    const dom = await page.evaluate(() => [...document.querySelectorAll("head script")].slice(0, 4).map((s) => ({ attr: s.getAttribute("nonce"), prop: (s as HTMLScriptElement).nonce, inline: s.textContent!.slice(0, 30) })))
    appendFileSync(out, JSON.stringify({ variant: process.env.PROBE_VARIANT, path, count: seen.length, darkAtDCL: await page.evaluate(() => (window as unknown as { darkAtDCL: boolean }).darkAtDCL), seen, dom, html }, null, 1) + "\n")
  })
}
