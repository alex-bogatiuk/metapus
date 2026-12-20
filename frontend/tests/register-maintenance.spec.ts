import { expect, test } from "@playwright/test"
import type { RebuildRegisterBalancesResponse, RegisterIntegrityCheckResponse } from "@/types/generated/http-contracts"
import { commonAPIResponse, erpUser, installSession, json } from "./helpers"

const admin = { ...erpUser, isAdmin: true }
const report = (registerKey: string, registerLabel: string): RegisterIntegrityCheckResponse["registers"][number] => ({
  registerKey, registerLabel, balancesTable: `reg_${registerKey}_balances`, checkedAt: "2026-12-20T12:00:00Z", mismatches: 0, samples: [],
})
const stock = report("stock", "Запасы")
const funds = report("cash_funds", "Денежные средства")
const drifted = { ...stock, mismatches: 1, samples: [{ dimensions: { item_id: "oil" }, stored: { quantity: "150000" }, computed: { quantity: "100000" } }] }
const rebuilt: RebuildRegisterBalancesResponse = { writtenRows: 1, deletedRows: 0 }

test("an administrator checks the registers when asked to, sees a drift and rebuilds it", async ({ page }) => {
  let repaired = false
  let busy = true
  let recheckFails = false
  const checks: string[] = []
  await installSession(page, admin)
  await page.route("**/api/v1/**", (route) => {
    const { pathname, search } = new URL(route.request().url())
    if (pathname.endsWith("/registers/integrity")) {
      checks.push(search)
      if (search && recheckFails) return json(route, { code: "INTERNAL_ERROR", message: "Сбой" }, 500)
      return json(route, { registers: search ? [stock] : [funds, repaired ? stock : drifted] })
    }
    if (pathname.endsWith("/registers/stock/rebuild")) {
      if (busy) return json(route, { code: "CONFLICT", message: "Регистр «Запасы» занят проведением документов. Повторите пересчёт позже" }, 409)
      repaired = true
      return json(route, rebuilt)
    }
    return json(route, commonAPIResponse(pathname, admin) ?? { items: [] })
  })
  await page.goto("/admin/maintenance")
  await expect(page.getByRole("heading", { name: "Диагностика и обслуживание" })).toBeVisible()
  await page.getByRole("tab", { name: "Остатки регистров" }).click()
  await expect(page.getByText("Остатки ещё не проверялись")).toBeVisible()
  expect(checks).toEqual([])

  await page.getByRole("button", { name: "Проверить остатки" }).click()
  await expect(page.getByText("Регистров: 2, с расхождениями: 1")).toBeVisible()
  await page.getByRole("button", { name: "Расхождения регистра «Запасы»" }).click()
  await expect(page.getByText("quantity=150000")).toBeVisible()
  await expect(page.getByText("quantity=100000")).toBeVisible()

  const rebuild = async () => {
    await page.getByRole("row", { name: /Запасы/ }).getByRole("button", { name: "Пересчитать" }).click()
    await page.getByRole("alertdialog").getByRole("button", { name: "Пересчитать" }).click()
  }
  await rebuild()
  await expect(page.getByText("занят проведением документов")).toBeVisible()
  await expect(page.getByText("с расхождениями: 1")).toBeVisible()

  busy = false
  await rebuild()
  await expect(page.getByText("с расхождениями: 0")).toBeVisible()
  expect(checks).toEqual(["", "?register=stock"])

  recheckFails = true
  await rebuild()
  await expect(page.getByText("Регистр «Запасы» пересчитан, но проверить его ещё раз не удалось")).toBeVisible()
  await expect(page.getByRole("row", { name: /Запасы/ })).toHaveCount(0)
})

test("a granted system:admin checks the registers but does not rebuild them", async ({ page }) => {
  await installSession(page, erpUser)
  await page.route("**/api/v1/**", (route) => {
    const { pathname } = new URL(route.request().url())
    if (pathname.endsWith("/auth/me/permissions")) return json(route, { items: ["system:admin"] })
    if (pathname.endsWith("/registers/integrity")) return json(route, { registers: [{ ...drifted, samples: [] }] })
    return json(route, commonAPIResponse(pathname, erpUser) ?? { items: [] })
  })
  await page.goto("/admin/maintenance")
  await page.getByRole("tab", { name: "Остатки регистров" }).click()
  await page.getByRole("button", { name: "Проверить остатки" }).click()
  await expect(page.getByText("Регистров: 1, с расхождениями: 1")).toBeVisible()
  await expect(page.getByRole("button", { name: "Пересчитать" })).toHaveCount(0)
})
