import { expect, test, type Page } from "@playwright/test"
import { commonAPIResponse, erpUser, installSession, json } from "./helpers"

// The trade's menu follows areas of work, and shows each role its own part of
// it. The permissions are those of configurations/trade/content/roles.go.
const documents = {
  customer_order: ["customer-order", "Заказ покупателя", "Заказы покупателей"], goods_issue: ["goods-issue", "Расходная накладная", "Расходные накладные"],
  supplier_order: ["supplier-order", "Заказ поставщику", "Заказы поставщикам"],
  goods_receipt: ["goods-receipt", "Приходная накладная", "Приходные накладные"], price_setting: ["price-setting", "Установка цен", "Установки цен номенклатуры"],
  sales_return: ["sales-returns", "Возврат от покупателя", "Возвраты от покупателей"], sales_correction: ["sales-corrections", "Корректировка реализации", "Корректировки реализации"],
  purchase_return: ["purchase-returns", "Возврат поставщику", "Возвраты поставщикам"], purchase_correction: ["purchase-corrections", "Корректировка поступления", "Корректировки поступления"],
  bin_transfer: ["bin-transfer", "Перемещение по ячейкам", "Перемещения по ячейкам", "storage_bins"],
  stock_transfer: ["stock-transfer", "Перемещение товаров", "Перемещения товаров"], stock_count: ["stock-count", "Инвентаризация", "Инвентаризации"],
  stock_write_off: ["stock-write-off", "Списание товаров", "Списания товаров"], stock_surplus: ["stock-surplus", "Оприходование товаров", "Оприходования товаров"],
  workshop_issue: ["workshop-issues", "Выдача в цех", "Выдачи в цех", "workshop_stock"], workshop_return: ["workshop-returns", "Возврат из цеха", "Возвраты из цеха", "workshop_stock"],
  cash_receipt: ["cash-receipt", "Приходный кассовый ордер", "Приходные кассовые ордера"], cash_payment: ["cash-payment", "Расходный кассовый ордер", "Расходные кассовые ордера"],
}
const catalogs = {
  counterparty: ["counterparties", "Контрагент", "Контрагенты"], contract: ["contracts", "Договор", "Договоры"], item: ["items", "Номенклатура", "Номенклатура"],
  warehouse: ["warehouses", "Склад", "Склады"], storage_bin: ["storage-bins", "Складская ячейка", "Складские ячейки", "storage_bins"], cash_desk: ["cash-desks", "Касса", "Кассы"], organization: ["organizations", "Организация", "Организации"],
}
const entities = [[documents, "document"], [catalogs, "catalog"]].flatMap(([group, type]) =>
  Object.entries(group as Record<string, string[]>).map(([key, [routePrefix, singular, plural, option]]) => ({
    key, name: key, type, routePrefix, readPermission: `${type}:${key}:read`, presentation: { singular, plural }, option,
    ...(type === "document" ? { capabilities: {
      list: true, read: true, create: true, update: true, delete: false, setDeletionMark: true, post: true, unpost: true, repost: true, copy: false,
      batchAction: true, batchActionByFilter: false, exportList: false, printForms: false, relatedDocuments: false, movements: false,
    } } : {}),
  })))
const processing = (key: string, label: string, subsystem: string) =>
  ({ key, label, description: "", subsystem, url: `/processings/${key}`, permission: `processing:${key}:run`, type: "processing" })
const labels = processing("print_labels", "Печать ценников и этикеток", "Закупки и склад")
const massEdit = processing("change_catalog", "Групповое изменение справочников", "Справочники")
const read = (type: string, ...keys: string[]) => keys.map((key) => `${type}:${key}:read`)

async function open(page: Page, permissions: string[] | null, processings: object[] = [], bins = false, workOrders = false, workshop = false) {
  const user = { ...erpUser, isAdmin: permissions === null }
  await installSession(page, user)
  await page.route("**/api/v1/**", (route) => {
    const path = new URL(route.request().url()).pathname
    if (path === "/api/v1/auth/me/permissions") return json(route, { items: permissions ?? [] })
    if (path === "/api/v1/meta/entities") return json(route, entities)
    if (path === "/api/v1/options") return json(route, [{ key: "storage_bins", label: "Складские ячейки", layer: "base", enabled: bins, enabledByDefault: false, dependsOn: [] },
      { key: "work_orders", label: "Заказ-наряды", layer: "base", enabled: workOrders, enabledByDefault: false, dependsOn: [] },
      { key: "workshop_stock", label: "Выдача деталей в цех", layer: "base", enabled: workshop, enabledByDefault: false, dependsOn: ["work_orders"] }])
    if (path === "/api/v1/processings") return json(route, processings)
    if (/^\/api\/v1\/meta\/.+\/filters$/.test(path) || path.startsWith("/api/v1/me/list-views/")) return json(route, [])
    return json(route, commonAPIResponse(path, user) ?? { items: [], hasMore: false, hasPrev: false, totalCount: 0 })
  })
  await page.goto("/")
}

const areas = ["Продажи", "Закупки и склад", "Деньги", "Учёт"]
const menu = (page: Page) => page.locator('[data-sidebar="menu-button"]')
const section = (page: Page, name: string) => menu(page).filter({ hasText: new RegExp(`^${name}$`) })
const panel = (page: Page, name: string) => page.getByRole("dialog", { name, exact: true })
const pages = (page: Page, name: string) => panel(page, name).getByRole("listitem").locator("a:first-child")
const sections = async (page: Page) => (await menu(page).allInnerTexts()).map((text) => text.trim()).filter((text) =>
  [...areas, "Документы", "Справочники", "Отчёты", "Обработки", "Администрирование"].includes(text))

test("the menu follows the areas of work", async ({ page }) => {
  await open(page, null, [labels, massEdit])
  await expect(section(page, "Продажи")).toBeVisible()
  await expect(section(page, "Администрирование")).toBeVisible()
  expect(await sections(page)).toEqual([...areas, "Администрирование"])

  await section(page, "Закупки и склад").click()
  await expect(pages(page, "Закупки и склад")).toHaveText([
    "Закупочные цены", "Заказы поставщикам", "Приходные накладные", "Возвраты поставщикам", "Корректировки поступления", "Расходные накладные", "Возвраты от покупателей", "Перемещения товаров", "Инвентаризации", "Списания товаров", "Оприходования товаров",
    "Обеспечение заказов покупателей", "Закупки", "Исполнение заказов поставщикам", "Остатки и обороты запасов", "Складские операции", "Печать ценников и этикеток",
    "Номенклатура", "Контрагенты", "Договоры", "Склады",
  ])
  // The processings no area lists are tools over the data.
  await section(page, "Администрирование").click()
  const tools = pages(page, "Администрирование")
  await expect(tools.filter({ hasText: "Все обработки" })).toBeVisible()
  await expect(tools.filter({ hasText: massEdit.label })).toBeVisible()
  await expect(tools.filter({ hasText: labels.label })).toHaveCount(0)
})

test("work order reports follow permissions and the work orders option", async ({ page }) => {
  await open(page, ["report:trade-work-orders:read"], [], false, true)
  await section(page, "Продажи").click()
  const sales = pages(page, "Продажи")
  await expect(sales.filter({ hasText: "Реестр заказ-нарядов" })).toHaveAttribute("href", "/reports/trade-work-orders")
  await expect(sales.filter({ hasText: "Выработка исполнителей" })).toHaveCount(0)
})

test("the storage bins come with their option", async ({ page }) => {
  await open(page, null, [], true)
  await section(page, "Закупки и склад").click()
  await expect(pages(page, "Закупки и склад")).toHaveText([
    "Закупочные цены", "Заказы поставщикам", "Приходные накладные", "Возвраты поставщикам", "Корректировки поступления", "Расходные накладные", "Возвраты от покупателей", "Перемещения товаров", "Перемещения по ячейкам", "Инвентаризации", "Списания товаров", "Оприходования товаров",
    "Обеспечение заказов покупателей", "Закупки", "Исполнение заказов поставщикам", "Остатки и обороты запасов", "Запасы в ячейках", "Складские операции",
    "Номенклатура", "Контрагенты", "Договоры", "Склады", "Складские ячейки",
  ])
})

test("the workshop comes with its option, and a storekeeper creates its documents", async ({ page }) => {
  await open(page, [...read("document", "workshop_issue", "workshop_return"), "document:workshop_issue:create", "report:trade-work-in-progress:read"], [], false, true, true)
  await section(page, "Закупки и склад").click()
  await expect(pages(page, "Закупки и склад")).toHaveText(["Выдачи в цех", "Возвраты из цеха", "Детали в цехе"])
  await expect(panel(page, "Закупки и склад").getByRole("link", { name: "Создать: Возврат из цеха" })).toHaveCount(0)
  await panel(page, "Закупки и склад").getByRole("link", { name: "Создать: Выдача в цех" }).press("Enter")
  await expect(page).toHaveURL("/documents/workshop-issues/new")
})

test("a storekeeper finds what can be issued for a work order among the actions", async ({ page }) => {
  const supply = { ...labels, key: "work_order_supply", label: "Наличие по заказ-наряду", url: "/processings/work_order_supply" }
  await open(page, ["processing:work_order_supply:run"], [supply], false, true)
  await section(page, "Закупки и склад").click()
  await expect(pages(page, "Закупки и склад")).toHaveText(["Наличие по заказ-наряду"])
  await expect(pages(page, "Закупки и склад").first()).toHaveAttribute("href", "/processings/work_order_supply")
})

test("the cost of the workshop is with the closing of the month, for whoever keeps the cost", async ({ page }) => {
  const reports = ["report:trade-workshop-cost:read", "report:trade-workshop-reconciliation:read"]
  await open(page, reports, [], false, true, true)
  await section(page, "Учёт").click()
  await expect(pages(page, "Учёт")).toHaveText(["Стоимость деталей в цехе", "Сверка цеха с продажами"])
  await pages(page, "Учёт").first().click()
  await expect(page).toHaveURL("/reports/trade-workshop-cost")
})

test("without the workshop its cost is not in the menu", async ({ page }) => {
  await open(page, [...read("catalog", "organization"), "report:trade-workshop-cost:read", "report:trade-workshop-reconciliation:read"], [], false, true)
  await section(page, "Учёт").click()
  await expect(pages(page, "Учёт")).toHaveText(["Организации"])
})

test("a cashier has the money and no area that only repeats it", async ({ page }) => {
  await open(page, [...read("catalog", "counterparty", "contract", "organization", "cash_desk"),
    ...["read", "create", "update", "post"].flatMap((action) => [`document:cash_receipt:${action}`, `document:cash_payment:${action}`]),
    "report:trade-customer-settlements:read", "report:trade-supplier-settlements:read"])
  await expect(section(page, "Деньги")).toBeVisible()
  expect(await sections(page)).toEqual(["Деньги", "Учёт"])
  await section(page, "Деньги").click()
  await expect(pages(page, "Деньги")).toHaveText([
    "Приходные кассовые ордера", "Расходные кассовые ордера", "Кассы", "Расчёты с покупателями", "Расчёты с поставщиками", "Контрагенты", "Договоры"])
})

test("a person who may read only a common catalog still finds it", async ({ page }) => {
  await open(page, read("catalog", "counterparty"))
  await expect(section(page, "Продажи")).toBeVisible()
  expect(await sections(page)).toEqual(["Продажи"])
})

test("a storekeeper prints labels in the warehouse and creates only what the role allows", async ({ page }) => {
  await open(page, [...read("catalog", "counterparty", "contract", "item", "warehouse"), ...read("document", "customer_order", "supplier_order", "goods_issue", "goods_receipt"),
    "document:goods_issue:create", "document:goods_receipt:create", "report:trade-stock-balances:read", "processing:print_labels:run"], [labels])
  await expect(section(page, "Закупки и склад")).toBeVisible()
  expect(await sections(page)).toEqual(["Продажи", "Закупки и склад"])
  await section(page, "Продажи").click()
  await expect(panel(page, "Продажи").getByRole("link", { name: /^Создать/ })).toHaveCount(1)
  await section(page, "Закупки и склад").click()
  await expect(panel(page, "Закупки и склад").getByRole("link", { name: "Заказы поставщикам", exact: true })).toBeVisible()
  await expect(panel(page, "Закупки и склад").getByRole("link", { name: "Создать: Заказ поставщику" })).toHaveCount(0)
  await panel(page, "Закупки и склад").getByRole("link", { name: "Создать: Приходная накладная" }).press("Enter")
  await expect(page).toHaveURL("/documents/goods-receipts/new")
  await expect(panel(page, "Закупки и склад")).toHaveCount(0)
})

test("catalogs create from the menu too, and the button waits for the pointer or the focus", async ({ page }) => {
  await open(page, null)
  await section(page, "Продажи").click()
  const create = panel(page, "Продажи").getByRole("link", { name: "Создать: Контрагент", exact: true })
  await expect(create).toHaveCSS("opacity", "0")
  await panel(page, "Продажи").getByRole("link", { name: "Контрагенты", exact: true }).hover()
  await expect(create).toHaveCSS("opacity", "1")
  // A report has nothing to create.
  const report = pages(page, "Продажи").filter({ hasText: "Исполнение заказов покупателей" }).locator("..")
  await expect(report.getByRole("link")).toHaveCount(1)
  await page.mouse.move(0, 0)
  await expect(create).toHaveCSS("opacity", "0")
  await create.focus()
  await expect(create).toHaveCSS("opacity", "1")
  await create.press("Enter")
  await expect(page).toHaveURL("/catalogs/counterparties/new")
})

test("a page several areas list is marked in the one it was opened from", async ({ page }) => {
  await open(page, null)
  const current = page.locator('[data-sidebar="menu-button"][data-active="true"]')
  await section(page, "Деньги").click()
  await panel(page, "Деньги").getByRole("link", { name: "Контрагенты" }).click()
  await expect(page).toHaveURL("/catalogs/counterparties")
  await expect(current).toHaveText(["Деньги"])
  // Opened by its address, it belongs to the first of them.
  await page.reload()
  await expect(current).toHaveText(["Продажи"])
})

test("on a phone an area opens inside the drawer with its create buttons", async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 })
  await open(page, null)
  await page.getByRole("button", { name: /меню/i }).first().click()
  await section(page, "Продажи").click()
  const create = page.getByRole("link", { name: "Создать: Заказ покупателя" })
  const box = await create.boundingBox()
  expect(Math.min(box?.width ?? 0, box?.height ?? 0)).toBeGreaterThanOrEqual(44)
  expect((box?.x ?? 0) + (box?.width ?? 0)).toBeLessThanOrEqual(375)
})
