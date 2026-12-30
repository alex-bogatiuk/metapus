import { expect, test, type Route } from "@playwright/test"
import type { EntityMetadataResponse, OptionResponse, ProcessingMetadataResponse } from "@/types/generated/http-contracts"
import { commonAPIResponse, erpUser, ids, installSession, json } from "./helpers"

const admin = { ...erpUser, isAdmin: true }

const ORG_ID = "01960000-0000-7000-8000-000000000010"
const WH_ID = "01960000-0000-7000-8000-000000000011"
const ITEM_ID = "01960000-0000-7000-8000-000000000012"
const CHAR_A_ID = "01960000-0000-7000-8000-000000000013"
const SERIES_1_ID = "01960000-0000-7000-8000-000000000014"
const SERIES_2_ID = "01960000-0000-7000-8000-000000000015"
const RECEIPT_ID = "01960000-0000-7000-8000-000000000016"
const ISSUE_ID = "01960000-0000-7000-8000-000000000017"
const RETURN_ID = "01960000-0000-7000-8000-000000000018"

const capabilities: EntityMetadataResponse["capabilities"] = {
  list: true, read: true, create: true, update: true, delete: false, setDeletionMark: false,
  post: true, unpost: true, repost: true, copy: true, batchAction: false, batchActionByFilter: false,
  exportList: false, printForms: false, relatedDocuments: false, movements: false,
}

function makeGoodsIssueMeta(charsOn: boolean, seriesOn: boolean): EntityMetadataResponse {
  const columns: NonNullable<EntityMetadataResponse["tableParts"]>[number]["columns"] = [
    { name: "itemId", type: "reference", referenceType: "item", label: "Номенклатура", required: true },
    ...(charsOn
      ? [{ name: "characteristicId", type: "reference" as const, referenceType: "item_characteristic", label: "Характеристика", ownerField: "itemId" }]
      : []),
    ...(seriesOn
      ? [{ name: "seriesId", type: "reference" as const, referenceType: "item_series", label: "Серия / партия", ownerField: "itemId" }]
      : []),
    { name: "quantity", type: "number", valueScale: 10000, label: "Количество" },
  ]
  const disabledFields: string[] = [
    ...(!charsOn ? ["goods.characteristicId"] : []),
    ...(!seriesOn ? ["goods.seriesId"] : []),
  ]
  return {
    key: "goods_issue",
    name: "GoodsIssue",
    type: "document",
    routePrefix: "goods-issue",
    capabilities,
    disabledFields,
    presentation: { singular: "Расходная накладная", plural: "Расходные накладные" },
    fields: [
      { name: "number", type: "string", label: "Номер" },
      { name: "date", type: "datetime", label: "Дата" },
      { name: "organizationId", type: "reference", referenceType: "organization", label: "Организация", required: true },
      { name: "warehouseId", type: "reference", referenceType: "warehouse", label: "Склад", required: true },
      { name: "customerId", type: "reference", referenceType: "counterparty", label: "Покупатель", required: true },
      { name: "currencyId", type: "reference", referenceType: "currency", label: "Валюта", required: true },
    ],
    tableParts: [{ name: "goods", label: "Товары и услуги", columns }],
  }
}

const itemSeriesMeta: EntityMetadataResponse = {
  key: "item_series",
  name: "ItemSeries",
  type: "catalog",
  routePrefix: "item-series",
  option: "item_series",
  presentation: { singular: "Серия (партия)", plural: "Серии (партии)" },
  fields: [
    { name: "code", type: "string", label: "Код" },
    { name: "name", type: "string", label: "Наименование", required: true },
    { name: "batchNumber", type: "string", label: "№ партии" },
    { name: "ownerId", type: "reference", referenceType: "item", label: "Номенклатура", required: true },
  ],
}

const catalogMeta = (key: string, name: string, routePrefix: string, plural: string): EntityMetadataResponse => ({
  key,
  name,
  type: "catalog",
  routePrefix,
  presentation: { singular: plural, plural },
  fields: [{ name: "code", type: "string", label: "Код" }, { name: "name", type: "string", label: "Наименование", required: true }],
})

const orgMeta = catalogMeta("organization", "Organization", "organizations", "Организации")
const whMeta = catalogMeta("warehouse", "Warehouse", "warehouses", "Склады")
const itemMeta = catalogMeta("item", "Item", "items", "Номенклатура")
const charMeta: EntityMetadataResponse = { ...catalogMeta("item_characteristic", "ItemCharacteristic", "item-characteristics", "Характеристики"), option: "item_characteristics" }

const seriesTraceProcessingMeta: ProcessingMetadataResponse = {
  key: "series_trace",
  label: "Прослеживание партий и подбор остатков",
  description: "История движения партии и остатки по характеристикам и сериям",
  subsystem: "Закупки и склад",
  url: "/processings/series_trace",
  type: "processing",
  permission: "processing:series_trace:run",
  fields: [],
  tableParts: [],
  commands: [
    { key: "trace", label: "История партии", mode: "view", preview: true, sensitive: false, permission: "processing:series_trace:run" },
    { key: "document_batches", label: "Партии документа", mode: "view", preview: true, sensitive: false, permission: "processing:series_trace:run" },
    { key: "available", label: "Доступные остатки", mode: "view", preview: true, sensitive: false, permission: "processing:series_trace:run" },
  ],
}

const tracePayload = {
  series: {
    id: SERIES_1_ID,
    code: "001",
    name: "Партия 001",
    itemId: ITEM_ID,
    itemName: "Шина всесезонная",
    characteristicId: CHAR_A_ID,
    characteristicName: "Характеристика A",
    serialNumber: false,
    productionDate: "2026-01-01",
    expiryDate: "2028-01-01",
    originDocument: {
      type: "GoodsReceipt",
      id: RECEIPT_ID,
      name: "ПН-2026-00001",
      url: `/documents/goods-receipt/${RECEIPT_ID}`,
    },
  },
  totalStock: 3,
  totalWorkshop: 0,
  warehouses: [
    {
      organizationId: ORG_ID,
      organizationName: "ООО Торг",
      warehouseId: WH_ID,
      warehouseName: "Основной склад",
      quantity: 3,
    },
  ],
  bins: [],
  workshop: [],
  history: [
    {
      period: "2026-02-05T10:00:00Z",
      register: "stock",
      registerLabel: "Склад",
      recordType: "receipt",
      document: { type: "GoodsReceipt", id: RECEIPT_ID, name: "ПН-2026-00001", url: `/documents/goods-receipt/${RECEIPT_ID}` },
      organizationId: ORG_ID,
      warehouseId: WH_ID,
      warehouseName: "Основной склад",
      delta: 10,
      stockBalance: 10,
      workshopBalance: 0,
    },
    {
      period: "2026-02-10T10:00:00Z",
      register: "stock",
      registerLabel: "Склад",
      recordType: "expense",
      document: { type: "GoodsIssue", id: ISSUE_ID, name: "РН-2026-00001", url: `/documents/goods-issue/${ISSUE_ID}` },
      organizationId: ORG_ID,
      warehouseId: WH_ID,
      warehouseName: "Основной склад",
      delta: -10,
      stockBalance: 0,
      workshopBalance: 0,
    },
    {
      period: "2026-02-12T10:00:00Z",
      register: "stock",
      registerLabel: "Склад",
      recordType: "receipt",
      document: { type: "SalesReturn", id: RETURN_ID, name: "ВП-2026-00001", url: `/documents/sales-returns/${RETURN_ID}` },
      organizationId: ORG_ID,
      warehouseId: WH_ID,
      warehouseName: "Основной склад",
      delta: 3,
      stockBalance: 3,
      workshopBalance: 0,
    },
  ],
}

const availablePayload = {
  organizationId: ORG_ID,
  warehouseId: WH_ID,
  itemId: ITEM_ID,
  itemName: "Шина всесезонная",
  useCharacteristics: true,
  useSeries: true,
  serialNumbers: false,
  useBins: false,
  totalFree: 25,
  totalReserved: 0,
  rows: [
    {
      characteristicId: CHAR_A_ID,
      characteristicName: "Характеристика A",
      seriesId: SERIES_1_ID,
      seriesName: "Партия 001",
      expiryDate: "2028-01-01",
      freeQty: 10,
      reservedQty: 0,
      totalAvailable: 10,
    },
    {
      characteristicId: CHAR_A_ID,
      characteristicName: "Характеристика A",
      seriesId: SERIES_2_ID,
      seriesName: "Партия 002",
      expiryDate: "2028-06-01",
      freeQty: 15,
      reservedQty: 0,
      totalAvailable: 15,
    },
  ],
}

function makeOptions(charsOn: boolean, seriesOn: boolean): OptionResponse[] {
  return [
    { key: "item_characteristics", label: "Характеристики номенклатуры", layer: "base", enabled: charsOn, enabledByDefault: false, dependsOn: [] },
    { key: "item_series", label: "Серии и партии номенклатуры", layer: "base", enabled: seriesOn, enabledByDefault: false, dependsOn: [] },
  ]
}

function serveCommon(call: Route, charsOn: boolean, seriesOn: boolean) {
  const { pathname } = new URL(call.request().url())
  const giMeta = makeGoodsIssueMeta(charsOn, seriesOn)
  const catalogs = [itemSeriesMeta, orgMeta, whMeta, itemMeta, charMeta]
  if (pathname === "/api/v1/options") return json(call, makeOptions(charsOn, seriesOn))
  if (pathname === "/api/v1/meta/entities") {
    return json(call, [
      { ...giMeta, readPermission: "document:goods_issue:read" },
      ...catalogs.map((c) => ({ ...c, readPermission: `catalog:${c.key}:read` })),
    ])
  }
  if (pathname === "/api/v1/meta/GoodsIssue" || pathname === "/api/v1/meta/goods_issue") return json(call, giMeta)
  const catMatch = catalogs.find((c) => pathname === `/api/v1/meta/${c.key}` || pathname === `/api/v1/meta/${c.name}`)
  if (catMatch) return json(call, catMatch)
  if (pathname === "/api/v1/meta/processings") return json(call, [seriesTraceProcessingMeta])
  if (pathname === "/api/v1/processings/series_trace") return json(call, seriesTraceProcessingMeta)
  if (pathname === "/api/v1/catalog/organizations" || pathname === "/api/v1/catalog/organizations/lookup") {
    return json(call, { items: [{ id: ORG_ID, code: "ORG-1", name: "ООО Торг", isDefault: true, version: 1, deletionMark: false }], hasMore: false, hasPrev: false, totalCount: 1 })
  }
  if (pathname === "/api/v1/catalog/warehouses" || pathname === "/api/v1/catalog/warehouses/lookup") {
    return json(call, { items: [{ id: WH_ID, code: "WH-1", name: "Основной склад", version: 1, deletionMark: false }], hasMore: false, hasPrev: false, totalCount: 1 })
  }
  if (pathname === "/api/v1/catalog/items" || pathname === "/api/v1/catalog/items/lookup") {
    return json(call, { items: [{ id: ITEM_ID, code: "IT-1", name: "Шина всесезонная", version: 1, deletionMark: false }], hasMore: false, hasPrev: false, totalCount: 1 })
  }
  if (pathname === `/api/v1/catalog/item-series/${SERIES_1_ID}`) {
    return json(call, { id: SERIES_1_ID, code: "001", name: "Партия 001", batchNumber: "LOT-2026-001", ownerId: ITEM_ID, version: 1, deletionMark: false })
  }
  if (pathname === "/api/v1/catalog/item-series" || pathname === "/api/v1/catalog/item-series/lookup") {
    return json(call, {
      items: [
        { id: SERIES_1_ID, code: "001", name: "Партия 001", batchNumber: "LOT-2026-001", ownerId: ITEM_ID, version: 1, deletionMark: false },
        { id: SERIES_2_ID, code: "002", name: "Партия 002", batchNumber: "LOT-2026-002", ownerId: ITEM_ID, version: 1, deletionMark: false },
      ],
      hasMore: false,
      hasPrev: false,
      totalCount: 2,
    })
  }
  if (pathname === "/api/v1/catalog/item-characteristics" || pathname === "/api/v1/catalog/item-characteristics/lookup") {
    return json(call, {
      items: [{ id: CHAR_A_ID, code: "A", name: "Характеристика A", ownerId: ITEM_ID, version: 1, deletionMark: false }],
      hasMore: false,
      hasPrev: false,
      totalCount: 1,
    })
  }
  if (pathname === "/api/v1/processings/series_trace/commands/trace/preview") {
    return json(call, { message: "История партии", data: tracePayload })
  }
  if (pathname === "/api/v1/processings/series_trace/commands/available/preview") {
    return json(call, { message: "Доступные остатки", data: availablePayload })
  }
  if (pathname === "/api/v1/processings/series_trace/commands/document_batches/preview") {
    return json(call, {
      message: "Партии документа",
      data: {
        document: { type: "GoodsIssue", id: ISSUE_ID, name: "РН-2026-00001", url: `/documents/goods-issue/${ISSUE_ID}` },
        batches: [
          {
            seriesId: SERIES_1_ID, code: "001", name: "Партия 001", itemId: ITEM_ID, itemName: "Шина всесезонная",
            characteristicId: CHAR_A_ID, characteristicName: "Характеристика A", serialNumber: false,
            originDocument: { type: "GoodsReceipt", id: RECEIPT_ID, name: "ПН-2026-00001", url: `/documents/goods-receipt/${RECEIPT_ID}` },
            movedQty: -10, remainingStock: 3, remainingWorkshop: 0,
          },
          {
            seriesId: SERIES_2_ID, code: "002", name: "Партия 002", itemId: ITEM_ID, itemName: "Шина всесезонная",
            characteristicId: CHAR_A_ID, characteristicName: "Характеристика A", serialNumber: false,
            originDocument: { type: "GoodsReceipt", id: RECEIPT_ID, name: "ПН-2026-00001", url: `/documents/goods-receipt/${RECEIPT_ID}` },
            movedQty: -2, remainingStock: 13, remainingWorkshop: 0,
          },
        ],
      },
    })
  }
  if (pathname === "/api/v1/processings/closing_documents/commands/state/preview") {
    return json(call, { message: "Нет закрывающих", data: null }, 404)
  }
  if (pathname === `/api/v1/document/goods-issue/${ISSUE_ID}`) {
    return json(call, {
      id: ISSUE_ID, number: "РН-2026-00001", date: "2026-02-10T10:00:00Z", posted: true, postedVersion: 1,
      version: 1, deletionMark: false, basis: null, organizationId: ORG_ID, warehouseId: WH_ID,
      customerId: ids.merchant, currencyId: ids.token, vatMode: "none", allocationMode: "auto", totalAmount: "18000",
      goods: [
        {
          lineId: ids.address, lineNo: 1, itemId: ITEM_ID, characteristicId: CHAR_A_ID, seriesId: SERIES_1_ID,
          itemKind: "goods", unit: "шт.", timeNorm: 0, tariff: "0", quantity: 10, reserve: 0,
          price: "1500", amount: "15000", vatAmount: "0", total: "15000", markingCodes: "",
        },
        {
          lineId: ids.outflow, lineNo: 2, itemId: ITEM_ID, characteristicId: CHAR_A_ID, seriesId: SERIES_2_ID,
          itemKind: "goods", unit: "шт.", timeNorm: 0, tariff: "0", quantity: 2, reserve: 0,
          price: "1500", amount: "3000", vatAmount: "0", total: "3000", markingCodes: "",
        },
      ],
    })
  }
  return json(call, commonAPIResponse(pathname, admin) ?? [])
}

test("when both options are OFF, batch picker and analytics columns stay hidden", async ({ page }) => {
  await installSession(page, admin)
  await page.route("**/api/v1/**", (call) => serveCommon(call, false, false))
  await page.goto("/documents/goods-issue/new")
  await expect(page.getByRole("columnheader", { name: "Номенклатура" })).toBeVisible()
  await expect(page.getByRole("button", { name: "Подобрать по остаткам и партиям" })).toHaveCount(0)
  await expect(page.getByRole("columnheader", { name: "Характеристика" })).toHaveCount(0)
  await expect(page.getByRole("columnheader", { name: "Серия / партия" })).toHaveCount(0)
})

test("ItemSeries card displays chronological batch trace with origin receipt link", async ({ page }) => {
  await installSession(page, admin)
  await page.route("**/api/v1/**", (call) => serveCommon(call, true, true))
  await page.goto(`/catalogs/item-series/${SERIES_1_ID}`)
  await expect(page.getByLabel("№ партии")).toHaveValue("LOT-2026-001")
  const main = page.locator("#main-content")
  await expect(main.getByText("Прослеживание партии и текущие остатки")).toBeVisible()
  await expect(main.getByRole("link", { name: "ПН-2026-00001" }).first()).toHaveAttribute("href", `/documents/goods-receipt/${RECEIPT_ID}`)
  await expect(main.getByRole("link", { name: "РН-2026-00001" })).toHaveAttribute("href", `/documents/goods-issue/${ISSUE_ID}`)
  await expect(main.getByRole("link", { name: "ВП-2026-00001" })).toHaveAttribute("href", `/documents/sales-returns/${RETURN_ID}`)
  await expect(main.getByText("+10")).toBeVisible()
  await expect(main.getByText("-10")).toBeVisible()
  await expect(main.getByText("+3")).toBeVisible()
})

test("GoodsIssue detail opens DocumentBatchesPanel showing all moved batches and origin receipts", async ({ page }) => {
  await installSession(page, admin)
  await page.route("**/api/v1/**", (call) => serveCommon(call, true, true))
  await page.goto(`/documents/goods-issue/${ISSUE_ID}`)
  const panel = page.locator("details", { hasText: "Прослеживание партий документа" })
  await expect(panel).toBeVisible()
  await panel.locator("summary").click()
  await expect(panel.getByRole("link", { name: "Партия 001" })).toHaveAttribute("href", `/catalogs/item-series/${SERIES_1_ID}`)
  await expect(panel.getByRole("link", { name: "Партия 002" })).toHaveAttribute("href", `/catalogs/item-series/${SERIES_2_ID}`)
  await expect(panel.getByRole("link", { name: "ПН-2026-00001" }).first()).toHaveAttribute("href", `/documents/goods-receipt/${RECEIPT_ID}`)
})

test("GoodsIssue FEFO stock batch picker splits 12 units across batch 001 (10) and batch 002 (2)", async ({ page }) => {
  await installSession(page, admin)
  await page.route("**/api/v1/**", (call) => serveCommon(call, true, true))
  await page.goto("/documents/goods-issue/new")

  // Pick Organization & Warehouse in the document header just like a user.
  await page.locator('[data-field="organizationId"]').getByRole("combobox").click()
  await page.getByRole("option", { name: /ООО Торг/ }).click()
  await page.locator('[data-field="warehouseId"]').getByRole("combobox").click()
  await page.getByRole("option", { name: /Основной склад/ }).click()

  const openBtn = page.getByRole("button", { name: "Подобрать по остаткам и партиям" })
  await expect(openBtn).toBeEnabled()
  await openBtn.click()

  const dialog = page.getByRole("dialog")
  await expect(dialog.getByText("Подбор по остаткам и партиям")).toBeVisible()
  await dialog.locator("#batch-picker-item").click()
  await page.getByRole("option", { name: /Шина всесезонная/ }).click()
  await expect(dialog.getByText("Партия 001")).toBeVisible()
  await expect(dialog.getByText("Партия 002")).toBeVisible()

  await dialog.locator("#batch-picker-qty").fill("12")
  await dialog.getByRole("button", { name: "Распределить по сроку (FEFO)" }).click()
  await expect(dialog.getByLabel("Выбрать по строке 1")).toHaveValue("10")
  await expect(dialog.getByLabel("Выбрать по строке 2")).toHaveValue("2")
  await dialog.getByRole("button", { name: "Перенести в документ" }).click()
  await expect(dialog).toBeHidden()
  await expect(page.getByText("2 строки")).toBeVisible()
})

test("SeriesTrace processing displays batch history and stock availability tabs", async ({ page }) => {
  await installSession(page, admin)
  await page.route("**/api/v1/**", (call) => serveCommon(call, true, true))
  await page.goto("/processings/series_trace")
  await expect(page.getByRole("tab", { name: "История партии" })).toBeVisible()
  await expect(page.getByRole("tab", { name: "Остатки по характеристикам и партиям" })).toBeVisible()

  await page.locator("#trace-series-field").click()
  await page.getByRole("option", { name: /Партия 001/ }).click()
  await expect(page.getByText("Хронология движений партии")).toBeVisible()
  await expect(page.getByRole("link", { name: "ПН-2026-00001" }).first()).toBeVisible()
  await expect(page.getByRole("link", { name: "РН-2026-00001" })).toBeVisible()
  await expect(page.getByRole("link", { name: "ВП-2026-00001" })).toBeVisible()
})
