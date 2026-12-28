import { expect, test, type Page } from "@playwright/test"
import { commonAPIResponse, erpUser, ids, installSession, json } from "./helpers"
import type { EntityMetadataResponse } from "@/types/generated/http-contracts"
import type { JsonObject } from "@/lib/json-value"

const workOrderId = ids.wallet
const workOrderPath = `/documents/work-orders/${workOrderId}`

const catalogMeta = (key: string, name: string, routePrefix: string, label: string): EntityMetadataResponse => ({
  key, name, routePrefix, type: "catalog",
  presentation: { singular: label, plural: label },
  fields: [{ name: "name", label: "Наименование", type: "string" }],
})

const workOrderMeta: EntityMetadataResponse = {
  key: "work_order",
  name: "WorkOrder",
  type: "document",
  routePrefix: "work-order",
  option: "work_orders",
  presentation: { singular: "Заказ-наряд", plural: "Заказ-наряды" },
  fields: [
    { name: "number", label: "Номер", type: "string", readOnly: true },
    { name: "date", label: "Дата", type: "datetime" },
    { name: "organizationId", label: "Организация", type: "reference", referenceType: "organization" },
    { name: "warehouseId", label: "Склад", type: "reference", referenceType: "warehouse" },
    { name: "customerId", label: "Покупатель", type: "reference", referenceType: "counterparty" },
    { name: "currencyId", label: "Валюта", type: "reference", referenceType: "currency" },
    { name: "vehicleId", label: "Автомобиль", type: "reference", referenceType: "vehicle" },
    { name: "status", label: "Этап", type: "string", readOnly: true },
  ],
  tableParts: [
    {
      name: "works",
      label: "Работы и услуги",
      columns: [
        { name: "workCode", label: "Код работы", type: "integer" },
        { name: "itemId", label: "Номенклатура", type: "reference", referenceType: "item" },
        { name: "quantity", label: "Количество", type: "number", valueScale: 10000 },
        { name: "price", label: "Цена", type: "money" },
      ],
    },
    {
      name: "goods",
      label: "Товары",
      columns: [
        { name: "code", label: "Код строки", type: "integer", readOnly: true },
        { name: "itemId", label: "Номенклатура", type: "reference", referenceType: "item" },
        { name: "quantity", label: "Количество", type: "number", valueScale: 10000 },
        { name: "price", label: "Цена", type: "money" },
        { name: "requestedArticle", label: "Запрошенный артикул", type: "string" },
      ],
    },
    {
      name: "materials",
      label: "Включённые материалы",
      columns: [
        { name: "code", label: "Код строки", type: "integer", readOnly: true },
        { name: "workCode", label: "Код работы", type: "integer" },
        { name: "itemId", label: "Номенклатура", type: "reference", referenceType: "item" },
        { name: "quantity", label: "Количество", type: "number", valueScale: 10000 },
        { name: "requestedArticle", label: "Запрошенный артикул", type: "string" },
      ],
    },
  ],
  capabilities: {
    list: true, read: true, create: true, update: true, delete: false, setDeletionMark: true,
    post: true, unpost: true, repost: true, copy: true, batchAction: false, batchActionByFilter: false,
    exportList: false, printForms: false, relatedDocuments: false, movements: false,
  },
}

const initialWorkOrder: JsonObject = {
  id: workOrderId,
  number: "ЗН-2026-00011",
  date: "2026-12-28T09:00:00Z",
  version: 2,
  posted: true,
  postedVersion: 2,
  deletionMark: false,
  status: "in_progress",
  vatMode: "included",
  workshopStock: true,
  appliedAdvance: "0",
  organizationId: ids.network,
  organization: { id: ids.network, name: "Автосервис" },
  warehouseId: ids.address,
  warehouse: { id: ids.address, name: "Склад СТО" },
  customerId: ids.merchant,
  customer: { id: ids.merchant, name: "Петров П.П." },
  currencyId: ids.token,
  currency: { id: ids.token, name: "RUB" },
  vehicleId: ids.outflow,
  vehicle: { id: ids.outflow, name: "VW Golf" },
  mileage: 45000,
  repairRequest: null,
  totalAmount: "35000",
  works: [
    { lineId: ids.adjustment, lineNo: 1, workCode: 1, itemId: ids.network, item: { id: ids.network, name: "Замена фильтра двигателя" }, itemKind: "work", timeNorm: 1, coefficient: 1, tariff: "20000", unit: "шт.", quantity: 1, price: "20000", amount: "20000", vatAmount: "0", total: "20000" },
    { lineId: ids.merchant, lineNo: 2, workCode: 2, itemId: ids.address, item: { id: ids.address, name: "Замена фильтра АКПП" }, itemKind: "work", timeNorm: 1, coefficient: 1, tariff: "25000", unit: "шт.", quantity: 1, price: "25000", amount: "25000", vatAmount: "0", total: "25000" },
  ],
  goods: [
    { lineId: ids.token, lineNo: 1, code: 1, itemId: ids.adjustment, item: { id: ids.adjustment, name: "Фильтр OC90" }, unit: "шт.", quantity: 1, price: "15000", amount: "15000", vatAmount: "0", total: "15000", supplied: 0, reserve: 0, requestedArticle: "OC-90", fitmentChecked: true, originLineCode: 0 },
  ],
  materials: [
    { lineId: ids.outflow, lineNo: 1, code: 2, workCode: 2, itemId: ids.adjustment, item: { id: ids.adjustment, name: "Фильтр OC90" }, quantity: 1, supplied: 0, reserve: 0, requestedArticle: "OC-90", fitmentChecked: true, originLineCode: 0 },
  ],
}

async function setupPage(page: Page, state: { wo: JsonObject; blocked: boolean; appliedPayload: JsonObject | null; transferPayload: JsonObject | null }) {
  const me = {
    ...erpUser,
    isAdmin: true,
    permissions: [
      "document:work_order:read", "document:work_order:update", "document:work_order:post",
      "processing:part_pick:run", "processing:part_pick:offers", "processing:part_pick:transfer", "processing:part_lookup:run",
      "processing:work_substitute:run", "processing:work_substitute:apply",
      "catalog:item:read", "catalog:item:create", "catalog:vehicle:read", "catalog:counterparty:read",
      "catalog:organization:read", "catalog:warehouse:read", "catalog:currency:read", "catalog:price_type:read",
    ],
  }
  await installSession(page, me)
  const entities = [
    catalogMeta("organization", "Organization", "organizations", "Организация"),
    catalogMeta("warehouse", "Warehouse", "warehouses", "Склад"),
    catalogMeta("counterparty", "Counterparty", "counterparties", "Покупатель"),
    catalogMeta("currency", "Currency", "currencies", "Валюта"),
    catalogMeta("vehicle", "Vehicle", "vehicles", "Автомобиль"),
    catalogMeta("item", "Item", "items", "Номенклатура"),
    workOrderMeta,
  ]
  await page.route("**/api/v1/**", async route => {
    const url = new URL(route.request().url())
    const apiPath = url.pathname.replace(/^\/api\/v1/, "")
    const method = route.request().method()

    if (apiPath === "/auth/me") return json(route, me)
    if (apiPath === "/auth/me/permissions") return json(route, { items: me.permissions })
    if (apiPath === "/options") {
      return json(route, [
        { key: "work_orders", label: "Заказ-наряды", enabled: true, enabledByDefault: false, layer: "base", dependsOn: [] },
        { key: "auto_service", label: "Автосервис", enabled: true, enabledByDefault: false, layer: "addon", dependsOn: ["work_orders"] },
        { key: "workshop_stock", label: "Цеховой учёт", enabled: true, enabledByDefault: false, layer: "base", dependsOn: ["work_orders"] },
        { key: "storage_bins", label: "Ячеистый склад", enabled: true, enabledByDefault: false, layer: "base", dependsOn: [] },
      ])
    }
    if (apiPath === "/meta/entities") {
      return json(route, entities.map(({ fields: _f, tableParts: _tp, ...summary }) => ({
        ...summary,
        readPermission: `${summary.type}:${summary.key}:read`,
      })))
    }
    for (const meta of entities) {
      if (apiPath === `/meta/${meta.key}` || apiPath === `/meta/${meta.name}`) return json(route, meta)
    }
    if (apiPath === `/document/work-order/${workOrderId}` && method === "GET") return json(route, state.wo)
    if (apiPath === "/catalog/items/lookup" && method === "GET") {
      return json(route, {
        items: [
          { id: ids.adjustment, code: "P1", name: "Фильтр OC90" },
          { id: ids.wallet, code: "P2", name: "Фильтр W712/75" },
        ],
        hasMore: false,
      })
    }
    if (apiPath.endsWith("/lookup") && method === "GET") {
      return json(route, { items: [{ id: ids.outflow, code: "V1", name: "VW Golf" }], hasMore: false })
    }
    if (apiPath === "/resolve-refs" && method === "POST") {
      const { refs }: { refs: { refId: string; refType: string }[] } = route.request().postDataJSON()
      return json(route, refs.map(ref => ({
        ...ref,
        presentation: ref.refId === ids.wallet ? "Фильтр W712/75" : ref.refId === ids.outflow ? "VW Golf" : "RUB",
        currencyCode: "RUB",
        decimalPlaces: 2,
        entityType: "catalog",
        number: "",
        date: "",
        posted: false,
        deletionMark: false,
      })))
    }
    if (apiPath === "/catalog/items" && method === "GET") {
      return json(route, {
        items: [
          { id: ids.adjustment, code: "P1", name: "Фильтр OC90", article: "OC-90", kind: "goods", unit: "шт." },
          { id: ids.wallet, code: "P2", name: "Фильтр W712/75", article: "W712/75", kind: "goods", unit: "шт." },
        ],
        nextCursor: "",
        hasMore: false,
      })
    }
    if (apiPath === `/catalog/items/${ids.wallet}` && method === "GET") {
      return json(route, { id: ids.wallet, code: "P2", name: "Фильтр W712/75", article: "W712/75", kind: "goods", unit: "шт." })
    }
    if (apiPath === `/catalog/vehicles/${ids.outflow}` && method === "GET") {
      return json(route, { id: ids.outflow, code: "V1", name: "VW Golf", vin: "WVWZZZ1JZXW000999" })
    }
    if (apiPath === "/catalog/currencies" || apiPath === `/catalog/currencies/${ids.token}`) {
      return json(route,
        apiPath.endsWith(ids.token)
          ? { id: ids.token, code: "RUB", isoCode: "RUB", name: "Российский рубль", symbol: "₽", decimalPlaces: 2 }
          : { items: [{ id: ids.token, code: "RUB", isoCode: "RUB", name: "Российский рубль", symbol: "₽", decimalPlaces: 2 }], hasMore: false },
      )
    }
    if (apiPath === "/processings/part_pick/commands/offers/preview" && method === "POST") {
      return json(route, {
        message: "Подбор автозапчастей",
        data: [{
          fromBrand: ids.network,
          fromArticle: "OC90",
          origin: "BOSCH",
          brandId: ids.address,
          brand: "MANN-FILTER",
          article: "W71275",
          name: "Фильтр W712/75",
          itemId: ids.wallet,
          kind: "Аналог",
          priority: 1,
          fitment: { status: "fits", note: "Подходит к Golf" },
          supplierId: ids.merchant,
          supplier: "Поставщик Авто",
          delivery: 2,
          multiple: 1,
          stock: 8,
          price: "15400",
          inOrder: 0,
        }],
      })
    }
    if (apiPath === "/processings/part_pick/commands/transfer/run" && method === "POST") {
      state.transferPayload = route.request().postDataJSON() as JsonObject
      state.wo = { ...state.wo, version: Number(state.wo.version) + 1 }
      return json(route, {
        operation: { id: ids.outflow, status: "completed" },
        result: { message: "Корзина перенесена в заказ-наряд", data: { id: workOrderId } },
      })
    }
    if (apiPath === "/processings/work_substitute/commands/plan/preview" && method === "POST") {
      return json(route, {
        message: state.blocked ? "Замена заблокирована" : "Последствия замены рассчитаны",
        data: {
          workOrder: { id: workOrderId, number: "ЗН-2026-00011", version: Number(state.wo.version), status: "in_progress", workshopStock: true },
          target: { lineId: ids.token, lineNo: 1, code: 1, part: "goods", itemId: ids.adjustment, itemName: "Фильтр OC90", article: "OC-90", requestedArticle: "OC-90", quantity: 1, price: "15000", total: "15000" },
          replacement: { itemId: ids.wallet, itemName: "Фильтр W712/75", brandName: "MANN-FILTER", article: "W712/75", price: "15400", total: "15400", freeStock: 0, fitment: { status: "fits", note: "Подходит к Golf" } },
          replaceQty: 1,
          keepQty: 0,
          fullReplace: true,
          blocked: state.blocked,
          toReturn: state.blocked
            ? { required: true, issuedQuantity: 1, returnQuantity: 1, issues: [{ id: ids.outflow, number: "ВЦ-001", warehouseId: ids.address, warehouseName: "Склад СТО", quantity: 1 }] }
            : { required: false, issuedQuantity: 0, returnQuantity: 0, issues: [] },
          toReallocate: {
            hasSupplyOrder: true,
            supplyOrderId: ids.merchant,
            supplyOrderNumber: "ЗП-2026-00011",
            supplyOrderLineCode: 10,
            reduceOldSupplyQty: 1,
            newSupplyQty: 1,
            otherLinesNeed: 1,
            orderReserveTotal: 0,
            reassignedReserve: 0,
            autoReleasedReserve: 0,
            receiptReserveExcess: 0,
            newReserveFromFree: 0,
            newToOrder: 1,
            reserveTransfers: [],
            supplierRefusals: [{
              supplierOrderId: ids.address,
              supplierOrderNumber: "ЗС-001",
              lineCode: 1,
              supplierId: ids.merchant,
              supplierName: "Поставщик Авто",
              available: 2,
              refuseQty: 1,
              keepQty: 1,
            }],
            untouchedSameItemLines: [{ code: 2, part: "materials", workCode: 2, quantity: 1 }],
          },
          toReagree: {
            required: true,
            repairRequestId: ids.network,
            repairRequestNumber: "ЗР-2026-00011",
            oldPrice: "15000",
            newPrice: "15400",
            oldTotal: "15000",
            newTotal: "15400",
            priceDelta: "400",
            reason: "Наряд связан с заявкой на ремонт: требуется согласование замены клиентом с обновлением сметы",
          },
        },
      })
    }
    if (apiPath === "/processings/work_substitute/commands/apply/run" && method === "POST") {
      state.appliedPayload = route.request().postDataJSON() as JsonObject
      state.wo = {
        ...state.wo,
        version: Number(state.wo.version) + 1,
        postedVersion: Number(state.wo.version) + 1,
        goods: [{ lineId: ids.wallet, lineNo: 1, code: 3, itemId: ids.wallet, item: { id: ids.wallet, name: "Фильтр W712/75" }, unit: "шт.", quantity: 1, price: "15400", amount: "15400", vatAmount: "0", total: "15400", supplied: 0, reserve: 0, requestedArticle: "OC-90", fitmentChecked: true, originLineCode: 1 }],
      }
      return json(route, {
        operation: { id: ids.outflow, status: "completed" },
        result: {
          message: "Согласованная замена в заказ-наряде выполнена",
          data: { workOrderId, workOrderNumber: "ЗН-2026-00011", oldLineCode: 1, newLineCode: 3, newItemId: ids.wallet, requestedArticle: "OC-90", refusedSuppliersCount: 1 },
        },
      })
    }
    if (apiPath.startsWith("/processings/") && apiPath.endsWith("/preview")) {
      return json(route, { message: "ok", data: {} })
    }
    const common = commonAPIResponse(apiPath, me)
    if (common !== undefined) return json(route, common)
    return json(route, { items: [], hasMore: false })
  })
}

test.describe("Подбор и согласованная замена запчастей в заказ-наряде (A11)", () => {
  test("подбор автозапчастей переносит позицию в заказ-наряд с выбором раздела", async ({ page }) => {
    const state = { wo: structuredClone(initialWorkOrder), blocked: false, appliedPayload: null as JsonObject | null, transferPayload: null as JsonObject | null }
    await setupPage(page, state)

    await page.goto(workOrderPath)
    await expect(page.getByRole("button", { name: "Подбор автозапчастей" })).toBeVisible()
    await page.getByRole("button", { name: "Подбор автозапчастей" }).click()

    const dialog = page.getByRole("dialog")
    await expect(dialog.getByText("Подбор автозапчастей в заказ-наряд")).toBeVisible()
    await dialog.getByLabel("Артикул, штрихкод или наименование").fill("OC-90")
    await dialog.getByRole("button", { name: "Найти запчасти" }).click()

    await expect(dialog.getByText("Фильтр W712/75")).toBeVisible()
    await dialog.getByRole("button", { name: "В корзину" }).click()
    await dialog.getByRole("button", { name: "Добавить в заказ-наряд" }).click()

    await expect(dialog).toBeHidden()
    expect(state.transferPayload).toMatchObject({
      workOrderId,
      targetPart: "goods",
    })
  })

  test("замена запчасти показывает блокировку возврата из цеха, затем выполняет согласованную замену", async ({ page }) => {
    const state = { wo: structuredClone(initialWorkOrder), blocked: true, appliedPayload: null as JsonObject | null, transferPayload: null as JsonObject | null }
    await setupPage(page, state)

    await page.goto(workOrderPath)
    await page.getByRole("button", { name: "Замена запчасти" }).click()

    const dialog = page.getByRole("dialog")
    await expect(dialog.getByText("Согласованная замена запчасти в ремонте")).toBeVisible()

    // Select replacement item via ReferenceField.
    await dialog.getByRole("combobox", { name: "Новый товар (аналог или замена)" }).click()
    await page.getByRole("option", { name: /Фильтр W712\/75/ }).first().click()

    // 1. Blocked state (needs workshop return): button "Выполнить замену" stays disabled!
    await dialog.getByRole("button", { name: "Рассчитать последствия" }).click()
    await expect(dialog.getByText("Требуется возврат: 1")).toBeVisible()
    await expect(dialog.getByText("Выдача № ВЦ-001")).toBeVisible()
    await expect(dialog.getByText("Другие строки наряда с той же деталью останутся без изменений: строка 2 (работа 2) — 1.")).toBeVisible()
    await expect(dialog.getByRole("button", { name: "Выполнить замену" })).toBeDisabled()

    // 2. After workshop return: unblocked, requires client agreement checkbox, then executes!
    state.blocked = false
    await dialog.getByRole("button", { name: "Рассчитать последствия" }).click()
    await expect(dialog.getByText("Возврат не требуется")).toBeVisible()
    await expect(dialog.getByText("Заказ поставщику № ЗС-001 (Поставщик Авто), строка 1: отказ 1, останется в работе 1.")).toBeVisible()
    await expect(dialog.getByText("№ ЗР-2026-00011")).toBeVisible()
    await expect(dialog.getByRole("button", { name: "Выполнить замену" })).toBeDisabled()

    await dialog.getByLabel("Клиент согласовал замену и стоимость").check()
    await expect(dialog.getByRole("button", { name: "Выполнить замену" })).toBeEnabled()
    await dialog.getByRole("button", { name: "Выполнить замену" }).click()

    await expect(dialog).toBeHidden()
    expect(state.appliedPayload).toMatchObject({
      workOrderId,
      lineCode: 1,
      newItemId: ids.wallet,
      clientAgreed: true,
    })
  })
})
