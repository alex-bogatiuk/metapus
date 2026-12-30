import { test, expect, type Page } from "@playwright/test"
import { installSession, erpUser, commonAPIResponse, json } from "./helpers"
import type { JsonObject } from "@/lib/json-value"
import type { ProcessingMetadataResponse } from "@/types/generated/http-contracts"

const key = "retail_pos"
const path = "/processings/" + key
const user = { ...erpUser, isAdmin: false }
const orgId = "01950000-0000-7000-8000-000000000011"
const currencyId = "01950000-0000-7000-8000-000000000022"
const warehouseId = "01950000-0000-7000-8000-000000000033"
const posId = "01950000-0000-7000-8000-000000000101"
const shiftId = "01950000-0000-7000-8000-000000000202"
const itemId = "01950000-0000-7000-8000-000000000303"
const customerId = "01950000-0000-7000-8000-000000000404"
const workOrderId = "01950000-0000-7000-8000-000000000505"
const cashDeskId = "01950000-0000-7000-8000-000000000606"

test("РМК: открытие смены, продажа, оплата заказ-наряда и закрытие смены со сверкой", async ({ page }) => {
  await runPOS(page, false)
})

test("РМК отклоняет неподтверждённый код и показывает решение только для последней проверки", async ({ page }) => {
  await runPOS(page, true)
})

async function runPOS(page: Page, marking: boolean) {
  test.setTimeout(120000)
  const pageErrors: string[] = []
  page.on("pageerror", (e) => pageErrors.push(e.message))

  const permissions = [
    "processing:retail_pos:run",
    "catalog:pos_register:read",
    "catalog:item:read",
    "catalog:counterparty:read",
    "catalog:employee:read",
    "catalog:cash_desk:read",
    "document:retail_shift:read",
    "document:retail_shift:create",
    "document:retail_shift:update",
    "document:retail_shift:post",
    "document:retail_receipt:read",
    "document:retail_receipt:create",
    "document:retail_receipt:post",
    "document:pos_cash_operation:create",
    "document:pos_cash_operation:post",
    "document:work_order:read",
    "report:trade-retail-sales:read",
    "report:trade-funds:read",
  ]

  if (marking) permissions.push("equipment:diagnose")
  const meta: ProcessingMetadataResponse = {
    key,
    label: "Рабочее место кассира",
    description: "Розничные продажи и смены ККМ",
    subsystem: "Продажи",
    url: path,
    fields: [],
    tableParts: [],
    type: "processing",
    permission: "processing:retail_pos:run",
    commands: [
      { key: "state", label: "Состояние", mode: "view", preview: true, sensitive: false, permission: "processing:retail_pos:run" },
      { key: "open_shift", label: "Открыть смену", mode: "sync", preview: false, sensitive: false, permission: "processing:retail_pos:run" },
      { key: "close_shift", label: "Закрыть смену", mode: "sync", preview: false, sensitive: false, permission: "processing:retail_pos:run" },
      { key: "checkout", label: "Пробить чек", mode: "sync", preview: false, sensitive: false, permission: "processing:retail_pos:run" },
      { key: "cash_op", label: "Операция с наличными", mode: "sync", preview: false, sensitive: false, permission: "processing:retail_pos:run" },
    ],
  }

  let connected = false
  let settled = false
  const steps: string[] = []
  let shiftOpen = false
  let cashIn = 0
  let salesCash = 0
  let salesCard = 0
  let woSbp = 0
  const receipts: JsonObject[] = []
  const cashOps: JsonObject[] = []
  const checkoutBodies: JsonObject[] = []

  await installSession(page, user)
  let workOrders = true
  const probes: JsonObject[] = []
  const workplace = "01950000-0000-7000-8000-000000000707"
  const register = "01950000-0000-7000-8000-000000000808"
  await page.route("**/api/v1/**", (route) => {
    const req = route.request()
    const { pathname } = new URL(req.url())
    if (marking) {
      if (pathname === `/api/v1/catalog/items/${itemId}`) {
        return json(route, { id: itemId, name: "Масло", markingGroup: "oil", gtin: "04601234567893", okeiCode: "112",
          version: 1, deletionMark: false, code: "M", isFolder: false, kind: "goods", markingCapacity: 20,
          unmarkedRetail: false, useCharacteristics: false, useSeries: false, serialNumbers: false, article: "",
          manufacturer: "", unit: "л", timeNorm: 0, hourly: false,
          ...(process.env.E2E_CONFIGURATION === "automotive" ? { normalizedArticle: "" } : {}),
        })
      }
      if (pathname === "/api/v1/equipment/workplaces") {
        return json(route, [{ id: workplace, name: "Стенд", code: "01", organizationId: orgId, enabled: true, online: true, agentId: register, version: 1 }])
      }
      if (pathname === `/api/v1/equipment/workplaces/${workplace}/devices`) {
        return json(route, [{ id: register, state: "active", adapter: "emulator.register@1", capabilities: ["marking.check@1"], version: 2 }])
      }
      if (pathname === `/api/v1/equipment/devices/${register}/check`) {
        probes.push(req.postDataJSON())
        return json(route, { jobId: "01950000-0000-7000-8000-00000000000" + probes.length }, 202)
      }
      if (pathname.startsWith("/api/v1/equipment/jobs/")) {
        const id = pathname.split("/").at(-1)
        if (id?.endsWith("1")) return json(route, { id, version: 1, createdAt: new Date().toISOString(), workplaceId: workplace, operation: "marking.check", status: "running" })
        const local = id?.endsWith("2")
        return json(route, { id, version: 1, createdAt: new Date().toISOString(), workplaceId: workplace, operation: "marking.check", status: "succeeded", resultCode: "marking_checked",
          marking: { decision: local ? "deny" : "allow", reference: "ref-" + id?.slice(-1), checkedAt: new Date().toISOString(), source: local ? "emulator.local" : "emulator.online" },
        })
      }
    }
    if (pathname === "/api/v1/auth/me/permissions") return json(route, { items: permissions })
    if (pathname === "/api/v1/options") {
      return json(route, ["retail", "work_orders"].map((k) => ({ key: k, label: k, enabled: k === "retail" || workOrders, enabledByDefault: false, layer: "base", dependsOn: [] })))
    }
    if (pathname === "/api/v1" + path) return json(route, meta)
    if (pathname === "/api/v1/catalog/items" || pathname === "/api/v1/catalog/items/lookup") {
      return json(route, {
        items: [{ id: itemId, code: "FLT-1", name: "Фильтр масляный" }],
        hasMore: false,
      })
    }
    if (pathname === `/api/v1/catalog/items/${itemId}`) {
      return json(route, { id: itemId, code: "FLT-1", name: "Фильтр масляный" })
    }
    if (pathname === "/api/v1/catalog/counterparties" || pathname === "/api/v1/catalog/counterparties/lookup") {
      return json(route, {
        items: [{ id: customerId, code: "RC-1", name: "Розничный покупатель" }],
        hasMore: false,
      })
    }
    if (pathname === `/api/v1/catalog/counterparties/${customerId}`) {
      return json(route, { id: customerId, code: "RC-1", name: "Розничный покупатель" })
    }
    if (pathname === "/api/v1/catalog/cash-desks" || pathname === "/api/v1/catalog/cash-desks/lookup") {
      return json(route, {
        items: [{ id: cashDeskId, code: "К-1", name: "Основная касса" }],
        hasMore: false,
      })
    }
    if (pathname === `/api/v1/catalog/cash-desks/${cashDeskId}`) {
      return json(route, { id: cashDeskId, code: "К-1", name: "Основная касса" })
    }
    if (pathname === "/api/v1/document/work-order" || pathname === "/api/v1/document/work-order/lookup") {
      return json(route, {
        items: [{ id: workOrderId, number: "ЗН-2026-00010", name: "Заказ-наряд ЗН-2026-00010" }],
        hasMore: false,
      })
    }
    if (pathname === `/api/v1/document/work-order/${workOrderId}`) {
      return json(route, { id: workOrderId, number: "ЗН-2026-00010", name: "Заказ-наряд ЗН-2026-00010" })
    }
    if (pathname.startsWith("/api/v1" + path + "/commands/")) {
      const cmd = pathname.split("/").at(-2)
      if (cmd === "state") {
        const totalCash = salesCash
        const totalCard = salesCard
        const totalSbp = woSbp
        const closingCash = totalCash + cashIn
        return json(route, {
          message: "Состояние рабочего места кассира",
          data: {
            connected,
            settlements: connected ? [{
              receiptId: receipts[0].id, payment: "confirmed", fiscal: settled ? "confirmed" : "unknown",
              revision: 7, bankRef: "bank-1", fiscalRef: "cloud-1", actor: "кассир", at: "2026-12-28T08:10:00Z",
              action: "result_register", applied: false, voided: false,
              ...(settled ? { document: { drive: "9999078900005430", number: "113", sign: "987654", device: "007", date: "2026-12-28T08:10:00Z" } } : {}),
            }] : [],
            registers: [
              {
                id: posId,
                code: "ККМ-000001",
                name: "Касса ККМ №1",
                organizationId: orgId,
                currencyId,
                currencyCode: "RUB",
                currencyDecimalPlaces: 2,
                warehouseId,
                warehouseName: "Склад розницы",
                cashDeskId,
                retailCustomerId: customerId,
                retailCustomerName: "Розничный покупатель",
                active: true,
              },
            ],
            selectedRegisterId: posId,
            openShift: shiftOpen
              ? {
                  id: shiftId,
                  number: "КС-2026-00001",
                  version: 1,
                  posRegisterId: posId,
                  organizationId: orgId,
                  currencyId,
                  status: "open",
                  openedAt: "2026-12-28T08:00:00Z",
                  openingCash: 0,
                  closingCash,
                  liveCashBalance: closingCash,
                  salesCash,
                  salesCard,
                  salesSbp: 0,
                  returnsCash: 0,
                  returnsCard: 0,
                  returnsSbp: 0,
                  workOrderCash: 0,
                  workOrderCard: 0,
                  workOrderSbp: woSbp,
                  workOrderRefundCash: 0,
                  workOrderRefundCard: 0,
                  workOrderRefundSbp: 0,
                  cashIn,
                  cashOut: 0,
                  totalCash,
                  totalCard,
                  totalSbp,
                  totalAmount: totalCash + totalCard + totalSbp,
                  receiptCount: receipts.length,
                  draftCount: 0,
                }
              : null,
            receipts,
            cashOperations: cashOps,
          },
        })
      }
      const body: JsonObject = req.postDataJSON()
      if (cmd === "open_shift") {
        shiftOpen = true
        return json(route, { result: { message: "Кассовая смена открыта", data: { id: shiftId, status: "open" } } })
      }
      if (cmd === "cash_op") {
        const amt = Number(body.amount)
        cashIn += amt
        cashOps.push({
          id: "01950000-0000-7000-8000-000000000701",
          number: "ОККМ-2026-00001",
          date: "2026-12-28T08:05:00Z",
          operation: body.cashOperation,
          posted: true,
          amount: amt,
        })
        return json(route, { result: { message: "Кассовая операция проведена", data: { id: "01950000-0000-7000-8000-000000000701" } } })
      }
      if (cmd === "dispatch") {
        steps.push(String(body.step))
        settled = true
        return json(route, { result: { message: "Статус получен" } })
      }
      if (cmd === "checkout") {
        checkoutBodies.push(body)
        const pays = (body.payments as Array<{ method: string; amount: string }>) ?? []
        let c = 0
        let crd = 0
        let s = 0
        for (const p of pays) {
          const val = Number(p.amount)
          if (p.method === "cash") c += val
          if (p.method === "card") crd += val
          if (p.method === "sbp") s += val
        }
        if (body.operation === "sale") {
          salesCash += c
          salesCard += crd
        } else if (body.operation === "work_order_payment") {
          woSbp += s
        }
        receipts.unshift({
          id: `01950000-0000-7000-8000-00000000080${receipts.length + 1}`,
          number: `ЧК-2026-0000${receipts.length + 1}`,
          date: "2026-12-28T09:00:00Z",
          operation: body.operation,
          posted: true,
          customerId,
          customerName: "Розничный покупатель",
          workOrderId: body.workOrderId ?? null,
          workOrderNumber: body.workOrderId ? "ЗН-2026-00010" : "",
          totalAmount: c + crd + s,
          cashAmount: c,
          cardAmount: crd,
          sbpAmount: s,
        })
        return json(route, { result: { message: "Чек проведён", data: { id: receipts[0].id } } })
      }
      if (cmd === "close_shift") {
        shiftOpen = false
        return json(route, { result: { message: "Кассовая смена закрыта", data: { id: shiftId, status: "closed" } } })
      }
    }
    return json(route, commonAPIResponse(pathname, user) ?? [])
  })

  await page.goto(path)

  // 1. Shift is initially closed -> open shift
  await expect(page.getByText("Смена не открыта")).toBeVisible()
  await page.getByRole("button", { name: "Открыть смену" }).click()
  const shiftBadge = page.getByText("Смена № КС-2026-00001 открыта")
  await expect(shiftBadge).toBeVisible()
  const selectBox = await page.locator("#pos-register-select").boundingBox()
  const badgeBox = await shiftBadge.boundingBox()
  expect(selectBox).not.toBeNull()
  expect(badgeBox).not.toBeNull()
  expect(selectBox!.x + selectBox!.width).toBeLessThanOrEqual(badgeBox!.x + 1)

  // 2. Cash deposit of 500 RUB
  await page.getByRole("button", { name: "Внесение" }).click()
  await page.getByLabel(/Сумма \(RUB\)/).fill("500")
  await page.getByRole("button", { name: "Провести" }).click()
  await expect(page.getByText("Внесение № ОККМ-2026-00001")).toBeVisible()

  // 3. Retail sale: pick item, set price 1200, mixed payment 500 cash + 700 card
  await page.locator("#pos-item-0").click()
  await page.getByText("Фильтр масляный").click()
  if (marking) {
    const input = page.getByLabel("Data Matrix")
    const first = "0104601234567893215AbC123456789\x1d93abcd"
    const second = first.replace("5A", "5B")
    async function scan(code: string) {
      await input.fill(code)
      await input.press("Enter")
    }
    await scan(first)
    await expect(page.getByText(/Продажа заблокирована/)).toBeVisible()
    expect(probes).toHaveLength(0)
    await page.locator("#bench-only").click()
    await scan(first)
    await expect.poll(() => probes.length).toBe(1)
    await scan(second)
    await expect(page.getByText(/локальный модуль · отказ.*ref-2.*Продажа заблокирована/)).toBeVisible()
    expect(probes[1].marking).toMatchObject({ code: second, unit: "112", quantityScaled: 10000 })
    await scan(first)
    await expect(page.getByText(/онлайн · тестовое разрешение.*ref-3.*Продажа заблокирована/)).toBeVisible()
    await page.getByLabel("Цена строка 1").fill("1200")
    await expect(page.getByText(/ref-3/)).toHaveCount(0)
    expect(checkoutBodies).toHaveLength(0)
    expect(pageErrors).toEqual([])
    return
  }
  await page.getByLabel("Цена строка 1").fill("1200")
  await page.getByLabel("Наличные").fill("500")
  await page.getByLabel("Карта").fill("700")
  await page.getByRole("button", { name: "Пробить чек продажи" }).click()
  await expect(page.getByText("ЧК-2026-00001")).toBeVisible()

  // 4. Pay work order via SBP without goods
  await page.getByRole("tab", { name: "Оплата заказ-наряда" }).click()
  await page.locator("#pos-work-order").click()
  await page.getByText("ЗН-2026-00010").click()
  await page.getByLabel("СБП").fill("3000")
  await page.getByRole("button", { name: "Пробить оплату наряда" }).click()
  await expect(page.getByText("ЧК-2026-00002")).toBeVisible()
  // Verify payload sent to checkout for work_order_payment has no goods
  expect(checkoutBodies[1].operation).toBe("work_order_payment")
  expect(checkoutBodies[1].goods).toBeUndefined()

  // 5. Reconcile totals in sidebar & close shift
  await expect(page.getByText("Сверка итогов смены № КС-2026-00001")).toBeVisible()
  await page.getByRole("button", { name: "Закрыть смену" }).click()
  await expect(page.getByText("Закрыть кассовую смену № КС-2026-00001?")).toBeVisible()
  await page.getByRole("button", { name: "Подтвердить закрытие смены" }).click()
  await expect(page.getByText("Смена не открыта")).toBeVisible()

  // A store without the workshop option keeps the same POS.
  workOrders = false
  shiftOpen = true
  await page.reload()
  await expect(page.getByRole("tab", { name: "Розничная продажа" })).toBeVisible()
  await expect(page.getByRole("tab", { name: "Оплата заказ-наряда" })).toHaveCount(0)

  // Recover a paid draft after a new visit. The cashier can only look up the receipt.
  connected = true
  shiftOpen = true
  receipts[0].posted = false
  await page.reload()
  await expect(page.getByText(/Оплата принята. Проверьте чек/)).toBeVisible()
  await expect(page.getByRole("button", { name: "Закрыть смену" })).toBeDisabled()
  await expect(page.getByRole("button", { name: "Списать с карты" })).toHaveCount(0)
  await expect(page.getByRole("button", { name: "Пробить чек" })).toHaveCount(0)
  await expect(page.getByRole("button", { name: "Чек пробит вне системы" })).toHaveCount(0)
  await page.getByRole("button", { name: "Найти чек" }).press("Enter")
  await expect(page.getByRole("button", { name: "Отразить в учёте" })).toBeVisible()
  await expect(page.getByText(/ФД 113/).first()).toBeVisible()
  expect(steps).toEqual(["check_receipt"])
  expect(pageErrors).toEqual([])
}

test("РМК с опцией складских ячеек: выбор ячейки при продаже и возврате", async ({ page }) => {
  test.setTimeout(120000)
  const pageErrors: string[] = []
  page.on("pageerror", (e) => pageErrors.push(e.message))

  const binA = "01950000-0000-7000-8000-000000000901"
  const binB = "01950000-0000-7000-8000-000000000902"
  const saleReceiptId = "01950000-0000-7000-8000-000000000991"

  const permissions = [
    "processing:retail_pos:run",
    "catalog:pos_register:read",
    "catalog:item:read",
    "catalog:storage_bin:read",
    "catalog:counterparty:read",
    "catalog:employee:read",
    "catalog:cash_desk:read",
    "document:retail_shift:read",
    "document:retail_receipt:read",
    "document:retail_receipt:create",
    "document:retail_receipt:post",
  ]

  const meta: ProcessingMetadataResponse = {
    key,
    label: "Рабочее место кассира",
    description: "Розничные продажи и смены ККМ",
    subsystem: "Продажи",
    url: path,
    fields: [],
    tableParts: [],
    type: "processing",
    permission: "processing:retail_pos:run",
    commands: [
      { key: "state", label: "Состояние", mode: "view", preview: true, sensitive: false, permission: "processing:retail_pos:run" },
      { key: "checkout", label: "Пробить чек", mode: "sync", preview: false, sensitive: false, permission: "processing:retail_pos:run" },
    ],
  }

  const receipts: JsonObject[] = []
  const checkoutBodies: JsonObject[] = []
  const binLookupQueries: string[] = []

  await installSession(page, user)
  await page.route("**/api/v1/**", (route) => {
    const req = route.request()
    const url = new URL(req.url())
    const { pathname } = url
    if (pathname === "/api/v1/auth/me/permissions") return json(route, { items: permissions })
    if (pathname === "/api/v1/options") {
      return json(route, ["retail", "storage_bins"].map((k) => ({ key: k, label: k, enabled: true, enabledByDefault: false, layer: "base", dependsOn: [] })))
    }
    if (pathname === "/api/v1" + path) return json(route, meta)
    if (pathname === "/api/v1/catalog/items" || pathname === "/api/v1/catalog/items/lookup") {
      return json(route, { items: [{ id: itemId, code: "FLT-1", name: "Фильтр масляный" }], hasMore: false })
    }
    if (pathname === `/api/v1/catalog/items/${itemId}`) {
      return json(route, { id: itemId, code: "FLT-1", name: "Фильтр масляный" })
    }
    if (pathname === "/api/v1/catalog/storage-bins" || pathname === "/api/v1/catalog/storage-bins/lookup") {
      binLookupQueries.push(url.search)
      return json(route, {
        items: [
          { id: binA, code: "Б-01", name: "Ячейка Б-01" },
          { id: binB, code: "Б-02", name: "Ячейка Б-02" },
        ],
        hasMore: false,
      })
    }
    if (pathname === `/api/v1/catalog/storage-bins/${binA}`) {
      return json(route, { id: binA, code: "Б-01", name: "Ячейка Б-01" })
    }
    if (pathname === `/api/v1/catalog/storage-bins/${binB}`) {
      return json(route, { id: binB, code: "Б-02", name: "Ячейка Б-02" })
    }
    if (pathname === "/api/v1/catalog/counterparties" || pathname === "/api/v1/catalog/counterparties/lookup") {
      return json(route, { items: [{ id: customerId, code: "RC-1", name: "Розничный покупатель" }], hasMore: false })
    }
    if (pathname === `/api/v1/catalog/counterparties/${customerId}`) {
      return json(route, { id: customerId, code: "RC-1", name: "Розничный покупатель" })
    }
    if (pathname.startsWith("/api/v1" + path + "/commands/")) {
      const cmd = pathname.split("/").at(-2)
      if (cmd === "state") {
        const body = req.postDataJSON() as JsonObject
        return json(route, {
          message: "Состояние рабочего места кассира",
          data: {
            connected: false,
            registers: [{
              id: posId, code: "ККМ-000001", name: "Касса ККМ №1",
              organizationId: orgId, currencyId, currencyCode: "RUB", currencyDecimalPlaces: 2,
              warehouseId, warehouseName: "Склад розницы", cashDeskId,
              retailCustomerId: customerId, retailCustomerName: "Розничный покупатель", active: true,
            }],
            selectedRegisterId: posId,
            openShift: {
              id: shiftId, number: "КС-2026-00001", version: 1, posRegisterId: posId,
              organizationId: orgId, currencyId, status: "open", openedAt: "2026-12-28T08:00:00Z",
              openingCash: 0, closingCash: 0, liveCashBalance: 0,
              salesCash: 0, salesCard: 0, salesSbp: 0, returnsCash: 0, returnsCard: 0, returnsSbp: 0,
              workOrderCash: 0, workOrderCard: 0, workOrderSbp: 0, workOrderRefundCash: 0, workOrderRefundCard: 0, workOrderRefundSbp: 0,
              cashIn: 0, cashOut: 0, totalCash: 0, totalCard: 0, totalSbp: 0, totalAmount: 0,
              receiptCount: receipts.length, draftCount: 0,
            },
            receipts,
            cashOperations: [],
            ...(body.originalReceiptId === saleReceiptId
              ? {
                  originalCustomerId: customerId,
                  returnableLines: [{
                    itemId, itemName: "Фильтр масляный",
                    binId: binA, binName: "Ячейка Б-01",
                    unit: "шт", soldQuantity: 2, remainingQuantity: 2, price: 55000,
                  }],
                }
              : {}),
          },
        })
      }
      if (cmd === "checkout") {
        const body = req.postDataJSON() as JsonObject
        checkoutBodies.push(body)
        if (body.operation === "sale") {
          receipts.unshift({
            id: saleReceiptId, number: "ЧК-2026-00001", date: "2026-12-28T09:00:00Z",
            operation: "sale", posted: true, customerId, customerName: "Розничный покупатель",
            totalAmount: 110000, cashAmount: 110000, cardAmount: 0, sbpAmount: 0,
          })
        }
        return json(route, { result: { message: "Чек проведён", data: { id: saleReceiptId } } })
      }
    }
    return json(route, commonAPIResponse(pathname, user) ?? [])
  })

  await page.goto(path)

  // 1. Sale tab shows bin column and sends binId filtered by warehouseId.
  await page.locator("#pos-item-0").click()
  await page.getByText("Фильтр масляный").click()
  await expect(page.locator("#pos-bin-0")).toBeVisible({ timeout: 5000 })
  await page.locator("#pos-bin-0").click()
  await page.getByText("Ячейка Б-01").click()
  await page.getByLabel("Количество строка 1").fill("2")
  await page.getByLabel("Цена строка 1").fill("550")
  await page.getByLabel("Наличные").fill("1100")
  await page.getByRole("button", { name: "Пробить чек продажи" }).click()
  await expect(page.getByText("ЧК-2026-00001")).toBeVisible()

  expect(binLookupQueries.some((q) => q.includes(warehouseId))).toBe(true)
  expect((checkoutBodies[0].goods as JsonObject[])[0].binId).toBe(binA)

  // 2. Return tab pre-fills bin from returnableLines and lets cashier send it (or override).
  await page.getByRole("tab", { name: "Возврат по чеку" }).click()
  await page.locator("#pos-return-receipt").click()
  await page.getByRole("option", { name: /ЧК-2026-00001/ }).click()
  await expect(page.locator("#pos-return-bin-0")).toContainText("Ячейка Б-01")
  await page.getByLabel("Вернуть Фильтр масляный").fill("1")
  await page.getByLabel("Наличные").fill("550")
  await page.getByRole("button", { name: "Оформить возврат" }).click()

  expect(checkoutBodies).toHaveLength(2)
  expect(checkoutBodies[1].operation).toBe("return")
  expect((checkoutBodies[1].goods as JsonObject[])[0].binId).toBe(binA)
  expect(pageErrors).toEqual([])
})
