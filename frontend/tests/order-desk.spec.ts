import { expect, test, type Page } from "@playwright/test"
import { commonAPIResponse, ids, installSession, json } from "./helpers"
import type { JsonObject } from "@/lib/json-value"
import type { ProcessingMetadataResponse } from "@/types/generated/http-contracts"

const path = "/processings/order_desk"

const menu: ProcessingMetadataResponse = {
  key: "order_desk",
  label: "Стол заказов",
  description: "",
  type: "processing",
  subsystem: "Продажи",
  url: path,
  fields: [],
  tableParts: [],
  permission: "processing:order_desk:run",
  commands: [
    "board", "history", "update_line", "refuse", "reorder",
    "substitute", "pick_issue", "create_issue", "labels", "notify_ready",
  ].map(key => ({
    key,
    label: key,
    mode: ["board", "history", "pick_issue", "labels"].includes(key) ? "view" : "atomic",
    sensitive: false,
    permission: `processing:order_desk:${key}`,
    preview: ["board", "history", "pick_issue", "labels"].includes(key),
  })),
}

const sampleBoard = {
  binsEnabled: true,
  summary: { total: 2, needsOrder: 1, inSupply: 0, ready: 1, refused: 1, shipped: 0 },
  rows: [
    {
      customerOrderId: ids.wallet,
      customerOrderNumber: "ЗП-2026-00010",
      customerOrderDate: "2026-12-28T09:00:00Z",
      customerOrderVersion: 2,
      organizationId: ids.network,
      warehouseId: ids.address,
      warehouseName: "Основной склад",
      customerId: ids.merchant,
      customerName: "Иванов И.И.",
      vehicleDisplay: "VW Golf · WVWZZZ1JZXW000777",
      orderReadiness: "partial",
      orderReadinessLabel: "Частично готов",
      lineId: ids.token,
      lineNo: 1,
      lineCode: 1,
      itemId: ids.adjustment,
      itemName: "Фильтр масляный W712/75",
      brandName: "MANN-FILTER",
      article: "W712/75",
      requestedArticle: "OC-90",
      originLineCode: 1,
      fitmentChecked: true,
      unit: "шт.",
      ordered: 2,
      shipped: 0,
      awaited: 2,
      reserved: 2,
      placed: 0,
      received: 2,
      lacking: 0,
      readiness: "ready",
      readinessLabel: "Готово к выдаче",
      lastStatus: "Готово к выдаче",
      lastStatusCode: "ready",
      lastReason: "Готово к выдаче",
      allocations: [
        {
          supplierOrderId: ids.outflow,
          supplierOrderNumber: "ЗС-2026-00001",
          version: 2,
          posted: true,
          status: "in_progress",
          supplierId: ids.merchant,
          supplierName: "Поставщик Авто",
          supplierLineId: ids.address,
          supplierLineCode: 1,
          quantity: 2,
          refused: 0,
          cancelled: 0,
          awaited: 0,
          received: 2,
          externalNumber: "EXT-500",
          expectedDate: "2026-12-29",
          supplierStatus: "confirmed",
          supplierStatusLabel: "Подтверждён",
        },
      ],
      pickBins: [
        {
          binId: ids.address,
          binCode: "P-01",
          binName: "Полка выдачи 1",
          zone: "pickup",
          zoneLabel: "Выдача заказов",
          location: "ст. A, р. 1, п. 2",
          quantity: 2,
        },
      ],
    },
    {
      customerOrderId: ids.wallet,
      customerOrderNumber: "ЗП-2026-00010",
      customerOrderDate: "2026-12-28T09:00:00Z",
      customerOrderVersion: 2,
      organizationId: ids.network,
      warehouseId: ids.address,
      warehouseName: "Основной склад",
      customerId: ids.merchant,
      customerName: "Иванов И.И.",
      vehicleDisplay: "VW Golf · WVWZZZ1JZXW000777",
      orderReadiness: "partial",
      orderReadinessLabel: "Частично готов",
      lineId: ids.outflow,
      lineNo: 2,
      lineCode: 2,
      itemId: ids.token,
      itemName: "Свеча зажигания BKR6E",
      brandName: "NGK",
      article: "BKR6E",
      requestedArticle: "BKR6E",
      fitmentChecked: true,
      unit: "шт.",
      ordered: 4,
      shipped: 0,
      awaited: 4,
      reserved: 0,
      placed: 2,
      received: 0,
      lacking: 2,
      readiness: "partial_supply",
      readinessLabel: "Частично заказано",
      allocations: [
        {
          supplierOrderId: ids.outflow,
          supplierOrderNumber: "ЗС-2026-00001",
          version: 2,
          posted: true,
          status: "in_progress",
          supplierId: ids.merchant,
          supplierName: "Поставщик Авто",
          supplierLineId: ids.token,
          supplierLineCode: 2,
          quantity: 4,
          refused: 2,
          cancelled: 0,
          awaited: 2,
          received: 0,
          externalNumber: "EXT-501",
          expectedDate: "2026-12-30",
          supplierStatus: "refused",
          supplierStatusLabel: "Отказ поставщика",
          refusalReason: "Нет на складе поставщика",
        },
      ],
      pickBins: [],
    },
  ],
}

async function mountOrderDesk(page: Page, permissions: string[]) {
  const calls: { url: string; body: JsonObject }[] = []
  const errors: string[] = []
  page.on("pageerror", e => errors.push(e.message))
  page.on("console", e => { if (e.type() === "error") errors.push(e.text()) })

  await installSession(page)
  await page.route("**/api/v1/**", route => {
    const req = route.request()
    const { pathname } = new URL(req.url())
    const url = pathname.slice("/api/v1".length)
    if (url === "/auth/me/permissions") return json(route, { items: permissions })
    if (url === "/options" || url === "/meta/entities") return json(route, [])
    if (url === "/processings") return json(route, [menu])
    if (url === path) return json(route, menu)
    if (url.endsWith("/lookup")) {
      return json(route, { items: [{ id: ids.merchant, name: "Поставщик 2", code: "SUP2" }], hasMore: false })
    }
    if (url === "/processings/order_desk/commands/board/preview") {
      calls.push({ url, body: req.postDataJSON() })
      return json(route, { message: "Строк в столе заказов: 2", data: sampleBoard })
    }
    if (url === "/processings/order_desk/commands/history/preview") {
      calls.push({ url, body: req.postDataJSON() })
      return json(route, {
        message: "Записей в истории: 1",
        data: {
          entries: [{
            period: "2026-12-28T09:15:00Z",
            orderLine: "1",
            status: "substituted",
            statusLabel: "Замена артикула",
            supplierOrderNumber: "ЗС-2026-00001",
            externalNumber: "EXT-500",
            originalArticle: "OC-90",
            substituteArticle: "W712/75",
            refusalReason: "Согласована замена",
            author: "Менеджер",
          }],
        },
      })
    }
    if (url === "/processings/order_desk/commands/pick_issue/preview") {
      calls.push({ url, body: req.postDataJSON() })
      return json(route, {
        message: "Подобрано строк к выдаче: 1",
        data: {
          customerOrderId: ids.wallet,
          customerOrderNumber: "ЗП-2026-00010",
          warehouseId: ids.address,
          binsEnabled: true,
          lines: [{
            orderLine: 1,
            itemId: ids.adjustment,
            itemName: "Фильтр масляный W712/75",
            article: "W712/75",
            requestedArticle: "OC-90",
            quantity: 2,
            fromReserve: 2,
            binId: ids.address,
            binName: "Полка выдачи 1",
            zoneLabel: "Выдача заказов",
            location: "ст. A, р. 1, п. 2",
          }],
        },
      })
    }
    if (url === "/processings/order_desk/commands/labels/preview") {
      calls.push({ url, body: req.postDataJSON() })
      return json(route, { message: "Этикетки заказов: 2", page: "<html><body>Заказ № ЗП-2026-00010</body></html>" })
    }
    if (url.endsWith("/run")) {
      const body = req.postDataJSON()
      calls.push({ url, body })
      if (url.includes("/create_issue/run")) {
        return json(route, { result: { message: "Создана расходная накладная № РН-2026-00001", data: { goodsIssueId: ids.outflow, number: "РН-2026-00001" } } })
      }
      return json(route, { result: { message: "Выполнено", data: { ok: true } } })
    }
    return json(route, commonAPIResponse(pathname) ?? { items: [], hasMore: false, hasPrev: false, totalCount: 0 })
  })

  await page.goto(path)
  await expect(page.getByRole("table", { name: "Стол заказов" })).toBeVisible()
  return { calls, errors }
}

test("manager inspects substituted line history, refuses with mandatory reason, picks bins for issue and notifies", async ({ page }) => {
  const managerPerms = [
    "processing:order_desk:run",
    "processing:order_desk:update_line",
    "processing:order_desk:refuse",
    "processing:order_desk:reorder",
    "processing:order_desk:substitute",
    "processing:order_desk:create_issue",
    "processing:order_desk:notify_ready",
    "document:customer_order:read",
    "document:customer_order:update",
    "document:supplier_order:read",
    "document:supplier_order:create",
    "document:supplier_order:update",
    "document:supplier_order:post",
    "document:goods_issue:create",
    "catalog:warehouse:read",
    "catalog:counterparty:read",
  ]
  const { calls, errors } = await mountOrderDesk(page, managerPerms)

  // Original requested article and storage zone are visible.
  await expect(page.getByText("Исходный запрос:")).toBeVisible()
  await expect(page.getByText("OC-90")).toBeVisible()
  await expect(page.getByText("Полка выдачи 1")).toBeVisible()
  await expect(page.getByText("Выдача заказов")).toBeVisible()

  // Open history dialog and check substitution lineage.
  await page.getByRole("button", { name: "История" }).first().click()
  await expect(page.getByRole("table", { name: "История строки заказа" })).toBeVisible()
  await expect(page.getByText("OC-90 →")).toBeVisible()
  await page.getByRole("button", { name: "Закрыть" }).first().click()

  // Open refusal dialog: confirm button disabled until reason is entered.
  await page.getByRole("button", { name: "Отказ", exact: true }).first().click()
  const confirmRefuse = page.getByRole("button", { name: "Зафиксировать отказ" })
  await expect(confirmRefuse).toBeDisabled()
  await page.getByLabel("Причина отказа").fill("Повреждена упаковка")
  await expect(confirmRefuse).toBeEnabled()
  await confirmRefuse.click()
  await expect.poll(() => calls.some(c => c.url.endsWith("/refuse/run"))).toBe(true)
  expect(calls.find(c => c.url.endsWith("/refuse/run"))?.body).toMatchObject({
    supplierOrderId: ids.outflow,
    supplierLineCode: 2,
    quantity: 2,
    refusalReason: "Повреждена упаковка",
  })

  // Open issue picker dialog: shows storage zone pickup bin before creating GoodsIssue.
  await page.getByRole("button", { name: "Выдать" }).first().click()
  await expect(page.getByRole("table", { name: "Лист подбора к выдаче" })).toBeVisible()
  await expect(page.getByRole("button", { name: "Создать расходную накладную" })).toBeEnabled()
  await page.getByRole("button", { name: "Отмена" }).click()

  // Send readiness notification.
  await page.getByRole("button", { name: "Уведомить" }).first().click()
  await expect.poll(() => calls.some(c => c.url.endsWith("/notify_ready/run"))).toBe(true)

  expect(errors).toEqual([])
})

test("accountant has read-only view without mutation buttons", async ({ page }) => {
  const { errors } = await mountOrderDesk(page, [
    "processing:order_desk:run",
    "document:customer_order:read",
  ])
  await expect(page.getByRole("button", { name: "История" }).first()).toBeVisible()
  await expect(page.getByRole("button", { name: "Отказ", exact: true })).toHaveCount(0)
  await expect(page.getByRole("button", { name: "Перезаказ" })).toHaveCount(0)
  await expect(page.getByRole("button", { name: "Замена" })).toHaveCount(0)
  await expect(page.getByRole("button", { name: "Уведомить" })).toHaveCount(0)
  expect(errors).toEqual([])
})
