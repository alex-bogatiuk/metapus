import { expect, test } from "@playwright/test"
import type { CancelQueryRequest, DiagnosticsDBProcess, ProcessSnapshotResponse } from "@/types/generated/http-contracts"
import { commonAPIResponse, erpUser, installSession, json } from "./helpers"

const admin = { ...erpUser, isAdmin: true }
const process = (pid: number, more: Partial<DiagnosticsDBProcess>): DiagnosticsDBProcess => ({
  pid, state: "active", backendType: "client backend", applicationName: "metapus", durationMs: 65_000, waitsForLock: false, blockingPids: [],
  queryStart: "2026-12-20T12:00:00.123456Z", queryPreview: `SELECT ${pid} FROM reg_stock_movements ${"WHERE item_id = $1 ".repeat(20)}`, ...more,
})
const holder = process(10, { state: "idle in transaction", transactionMs: 130_000 })
const waiter = process(11, { blockingPids: [10], waitsForLock: true })
const vacuum = process(12, { backendType: "autovacuum worker", waitsForLock: true })
const request = { requestId: "req-1", method: "POST", route: "/api/v1/document/:id/post", userEmail: "user@example.com", startedAt: "2026-12-20T12:00:00Z", durationMs: 1500 }
const busy: ProcessSnapshotResponse = {
  capturedAt: "2026-12-20T12:01:00Z", processes: [waiter, holder, vacuum],
  lockChains: [{ pid: 10, blocked: [{ pid: 11, blocked: [] }] }], instance: "api-1", requests: [request],
}
const free: ProcessSnapshotResponse = { ...busy, processes: [vacuum], lockChains: [], requests: [] }

test("an administrator sees who waits for whom and cancels the query shown", async ({ page }) => {
  let snapshot = busy
  let cancelled = false
  let reads = 0
  const bodies: CancelQueryRequest[] = []
  await installSession(page, admin)
  await page.route("**/api/v1/**", (route) => {
    const { pathname } = new URL(route.request().url())
    if (pathname.endsWith("/diagnostics/processes")) {
      reads++
      return json(route, snapshot)
    }
    if (pathname.endsWith("/diagnostics/processes/11/cancel")) {
      bodies.push(route.request().postDataJSON() as CancelQueryRequest)
      return json(route, { cancelled })
    }
    return json(route, commonAPIResponse(pathname, admin) ?? { items: [] })
  })
  await page.goto("/admin/maintenance")
  await expect(page.getByText("Подключений: 3, ждут блокировку: 2")).toBeVisible()
  const chains = page.getByRole("list", { name: "Цепочки блокировок" })
  await expect(chains.getByText("SELECT 11")).toBeVisible()
  await expect(chains.getByText("Открытая транзакция")).toBeVisible()
  await expect(page.getByRole("row", { name: /SELECT 12/ })).toContainText("Блокировку, источник не виден")
  await expect(page.getByText("Запросы к серверу api-1")).toBeVisible()
  await expect(page.getByRole("row", { name: /user@example.com/ })).toContainText("1 с")
  // Only a running query of a connection can be cancelled.
  await expect(page.getByRole("button", { name: "Отменить" })).toHaveCount(1)
  // A long query does not push the buttons off the screen.
  for (const name of ["Обновить", "Отменить"]) await expect(page.getByRole("button", { name, exact: true })).toBeInViewport({ ratio: 1 })

  const cancel = async () => {
    await page.getByRole("row", { name: /SELECT 11/ }).getByRole("button", { name: "Отменить" }).click()
    const dialog = page.getByRole("alertdialog")
    await expect(dialog.getByText("SELECT 11")).toBeVisible()
    await dialog.getByRole("button", { name: "Отменить запрос" }).click()
  }
  await cancel()
  await expect(page.getByText("Запрос уже завершился, отменять нечего")).toBeVisible()

  cancelled = true
  snapshot = free
  await cancel()
  await expect(page.getByText("Процессу 11 отправлен сигнал отмены запроса")).toBeVisible()
  await expect(page.getByText("Подключений: 1, ждут блокировку: 1")).toBeVisible()
  await expect(chains).toHaveCount(0)
  // The start of the query goes back as it came: its microseconds tell it from the next one.
  expect(bodies).toEqual([{ queryStart: waiter.queryStart }, { queryStart: waiter.queryStart }])

  const before = reads
  await page.getByRole("combobox", { name: "Автообновление" }).click()
  await page.getByRole("option", { name: "Каждые 5 секунд" }).click()
  await expect.poll(() => reads, { timeout: 12_000 }).toBeGreaterThan(before)
})

test("a granted system:admin does not ask for the processes", async ({ page }) => {
  let reads = 0
  await installSession(page, erpUser)
  await page.route("**/api/v1/**", (route) => {
    const { pathname } = new URL(route.request().url())
    if (pathname.endsWith("/auth/me/permissions")) return json(route, { items: ["system:admin"] })
    if (pathname.endsWith("/diagnostics/processes")) reads++
    return json(route, commonAPIResponse(pathname, erpUser) ?? { items: [] })
  })
  await page.goto("/admin/maintenance")
  await expect(page.getByText("Остатки ещё не проверялись")).toBeVisible()
  await expect(page.getByRole("tab", { name: "Процессы и блокировки" })).toHaveCount(0)
  expect(reads).toBe(0)
})
