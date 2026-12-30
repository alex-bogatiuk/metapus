import { expect, test, type Page } from "@playwright/test"
import type { GoodsReceiptResponse, UpdateGoodsReceiptRequest } from "@/configuration/trade/types/generated/http-contracts"
import { minorUnitsSchema } from "@/lib/money"
import type { EntityMetadataResponse, MetadataDocumentCapabilities, ProcessingMetadataResponse, ScanItem } from "@/types/generated/http-contracts"
import { commonAPIResponse, erpUser, ids, installSession, json, press } from "./helpers"

// A scanner finds an item by any of its codes wherever the keyboard is, asks
// when a code is on several items, and counts a package as what it holds.
// Labels are filled with what the receipts accepted.
const admin = { ...erpUser, isAdmin: true }
const money = (value: string) => minorUnitsSchema.parse(value)
const quantity = { type: "number", valueScale: 10000 } as const
const oil = { id: ids.token, code: "M-1", name: "Масло 5W-30" }
const pads = { id: ids.wallet, code: "P-1", name: "Колодки" }
const box = { id: ids.network, code: "UP-1", name: "Коробка", ownerId: oil.id, ratio: 12 }
const capabilities: MetadataDocumentCapabilities = {
  list: true, read: true, create: true, update: true, delete: false, setDeletionMark: true,
  post: false, unpost: false, repost: false, copy: false, batchAction: false, batchActionByFilter: false,
  exportList: false, printForms: false, relatedDocuments: false, movements: false,
}
const receipt: GoodsReceiptResponse = {
  id: ids.outflow, number: "ПН-1", date: "2026-12-20T10:00:00Z", description: "", posted: false, postedVersion: 0, deletionMark: false, version: 3, basis: null,
  supplierId: ids.merchant, warehouseId: ids.address, currencyId: ids.adjustment, vatMode: "none", inputVat: "cost", allocationMode: "auto", totalAmount: money("10000"), prepayment: [],
  goods: [{ markingCodes: "", lineId: "l1", lineNo: 1, itemId: oil.id, item: { id: oil.id, name: oil.name }, quantity: 1, packages: 0, packageRatio: 0,
    price: money("10000"), amount: money("10000"), vatAmount: money("0"), total: money("10000") }],
}
const receiptMeta: EntityMetadataResponse = {
  key: "goods_receipt", name: "GoodsReceipt", type: "document", routePrefix: "goods-receipt", capabilities,
  presentation: { singular: "Приходная накладная", plural: "Приходные накладные" },
  fields: [{ name: "number", type: "string", label: "Номер" }, { name: "date", type: "datetime", label: "Дата" }, { name: "description", type: "string", label: "Комментарий" }],
  tableParts: [{ name: "goods", label: "Товары", columns: [
    { name: "itemId", type: "reference", referenceType: "item", label: "Номенклатура", required: true },
    { name: "markingCodes", type: "string", label: "Коды Data Matrix", noCopy: true },
    { name: "quantity", ...quantity, label: "Количество", recalc: "packages*packageRatio", recalcOn: ["packages", "packageRatio"] },
    { name: "packageId", type: "reference", referenceType: "item_package", label: "Упаковка", ownerField: "itemId" },
    { name: "packages", ...quantity, label: "Упаковок", recalc: "quantity/packageRatio", recalcOn: ["quantity", "packageRatio"], clearOn: ["packageId"], noCopy: true },
    { name: "packageRatio", ...quantity, label: "В упаковке", readOnly: true, noTotal: true, from: "packageId.ratio", noCopy: true },
  ] }],
}
const catalog = (key: string, name: string, routePrefix: string, label: string, rest: object = {}) => ({
  key, name, type: "catalog", routePrefix, presentation: { singular: label, plural: label },
  fields: [{ name: "code", type: "string", label: "Код" }, { name: "name", type: "string", label: "Наименование" }], ...rest,
})
const catalogs = [catalog("item", "Item", "items", "Номенклатура", { scan: true }), catalog("item_package", "ItemPackage", "item-packages", "Упаковки")]
const labelsMeta: ProcessingMetadataResponse = {
  key: "print_labels", label: "Печать ценников и этикеток", subsystem: "Закупки и склад", description: "", url: "/processings/print_labels", permission: "processing:print_labels:run", type: "processing",
  fields: [],
  tableParts: [
    { name: "receipts", label: "Поступления", columns: [{ name: "receiptId", type: "reference", referenceType: "goods_receipt", label: "Приходная накладная", required: true }] },
    { name: "items", label: "Товары", columns: [
      { name: "itemId", type: "reference", referenceType: "item", label: "Номенклатура", required: true },
      { name: "quantity", type: "integer", label: "Экземпляров", default: "1", required: true },
    ] },
  ],
  commands: [
    { key: "layout", label: "Показать макет", preview: true, mode: "view", sensitive: false, permission: "processing:print_labels:run" },
    { key: "fill", label: "Заполнить из поступлений", preview: true, mode: "view", sensitive: false, permission: "processing:print_labels:run" },
  ],
}

const match = (item: typeof oil, rest: Partial<ScanItem> = {}): ScanItem => ({ ...item, quantity: 1, note: "", cells: [], ...rest })
const codes: Record<string, ScanItem[]> = {
  "4006381333931": [match(oil)],
  "0012345": [match(oil)],
  "2000000000008": [match(pads), match(oil)],
  "10614141000415": [match(oil, { quantity: 12, note: box.name, cells: [
    { column: "packageId", value: box.id, name: box.name }, { column: "packages", value: "1", name: "" }, { column: "packageRatio", value: "12", name: "" },
  ] })],
}

async function open(page: Page, url = `/documents/goods-receipts/${receipt.id}`) {
  const saved: UpdateGoodsReceiptRequest[] = []
  const scanned: string[] = []
  const filled: object[] = []
  const lists: string[] = []
  await installSession(page, admin)
  await page.route("**/api/v1/**", async (route) => {
    const request = route.request()
    const { pathname, searchParams, search } = new URL(request.url())
    if (pathname === "/api/v1/meta/entities") return json(route, [receiptMeta, ...catalogs].map(({ fields: _fields, ...summary }) => ({ ...summary, tableParts: undefined })))
    const meta = [receiptMeta, ...catalogs].find(({ key, name }) => [`/api/v1/meta/${key}`, `/api/v1/meta/${name}`].includes(pathname))
    if (meta) return json(route, meta)
    if (pathname === "/api/v1/catalog/items/scan") {
      const code = searchParams.get("code") ?? ""
      scanned.push(code)
      // The first answers last: lines still follow the order of the scans.
      if (scanned.length === 1) await new Promise((resolve) => setTimeout(resolve, 300))
      return json(route, { items: codes[code] ?? [] })
    }
    if (pathname === "/api/v1/catalog/items") return json(route, { items: [oil, pads].map((item) => ({ ...item, version: 1, deletionMark: false, isFolder: false })), hasMore: false, hasPrev: false, totalCount: 2 })
    if (pathname === `/api/v1/catalog/item-packages/${box.id}`) return json(route, { ...box, version: 1, deletionMark: false })
    if (pathname === "/api/v1/catalog/item-packages/lookup") {
      lists.push(decodeURIComponent(search))
      return json(route, { items: [{ id: box.id, code: box.code, name: box.name }], hasMore: false })
    }
    if (pathname === `/api/v1/document/goods-receipt/${receipt.id}`) {
      if (request.method() === "PUT") saved.push(request.postDataJSON())
      return json(route, receipt)
    }
    if (pathname === "/api/v1/processings/print_labels") return json(route, labelsMeta)
    if (pathname === "/api/v1/processings/print_labels/commands/fill/preview") {
      filled.push(request.postDataJSON())
      return json(route, { message: "Товаров: 2, этикеток: 5.", data: {
        items: [{ itemId: oil.id, item: { id: oil.id, name: oil.name }, quantity: 3 }, { itemId: pads.id, item: { id: pads.id, name: pads.name }, quantity: 2 }],
        receipts: [{ receiptId: receipt.id, receipt: { id: receipt.id, name: receipt.number } }],
      } })
    }
    if (pathname === "/api/v1/resolve-refs") return json(route, [])
    return json(route, commonAPIResponse(pathname, admin) ?? [])
  })
  await page.goto(url)
  return { saved, scanned, filled, lists }
}

const cell = (page: Page, line: number, column: string) => page.locator(`td[data-field="goods.${line}.${column}"]`)
const input = (page: Page, line: number, column: string) => cell(page, line, column).locator("input")
/** The names in the part's lines; the last, empty one is the line to fill next. */
const items = (page: Page) => page.locator('td[data-field^="goods."][data-field$=".itemId"]').filter({ hasText: /Масло|Колодки/ })
/** A scanner types a code in a burst, ended by Enter, into whatever has the focus. */
const scan = (page: Page, code: string) => page.evaluate((text) => {
  const started = performance.now()
  for (const key of [...text, "Enter"]) {
    const target = document.activeElement ?? document.body
    const press = new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true })
    // The browser stamps a key when it is pressed, however long the page takes to draw the one before.
    Object.defineProperty(press, "timeStamp", { value: started })
    const pressed = target.dispatchEvent(press)
    if (pressed && key !== "Enter" && target instanceof HTMLInputElement) document.execCommand("insertText", false, key)
  }
}, code)

test("any code of an item adds to its line, twice when read twice", async ({ page }) => {
  const { scanned } = await open(page)
  await expect(input(page, 0, "quantity")).toHaveValue("1")
  await scan(page, "4006381333931")
  await scan(page, "4006381333931")
  await scan(page, "0012345")
  await expect(input(page, 0, "quantity")).toHaveValue("4")
  expect(scanned).toEqual(["4006381333931", "4006381333931", "0012345"])
  await scan(page, "9999999")
  await expect(page.getByText("Штрихкод «9999999» не найден")).toBeVisible()
  await expect(input(page, 0, "quantity")).toHaveValue("4")
})

test("a scan inside a field leaves the field as it was", async ({ page }) => {
  await open(page)
  const comment = page.locator('[data-field="description"] input')
  await comment.fill("Срочно")
  await scan(page, "4006381333931")
  await expect(input(page, 0, "quantity")).toHaveValue("2")
  await expect(comment).toHaveValue("Срочно")
  // And inside the very cell it changes, after what was typed there by hand.
  await input(page, 0, "quantity").focus()
  await scan(page, "4006381333931")
  await expect(input(page, 0, "quantity")).toHaveValue("3")
  await input(page, 0, "quantity").fill("5")
  await scan(page, "4006381333931")
  await expect(input(page, 0, "quantity")).toHaveValue("6")
  await comment.focus()
  await expect(input(page, 0, "quantity")).toHaveValue("6")
})

test("a code of several items asks which, and Escape adds nothing", async ({ page }) => {
  await open(page)
  await expect(input(page, 0, "quantity")).toHaveValue("1")
  await scan(page, "2000000000008")
  const question = page.getByRole("dialog", { name: "Какой товар отсканирован?" })
  await expect(question.getByRole("button", { name: /Колодки/ })).toBeFocused()
  await scan(page, "4006381333931")
  await expect(page.getByText("Сначала выберите товар по прошлому коду")).toBeVisible()
  await page.keyboard.press("Escape")
  await expect(question).toBeHidden()
  await expect(items(page)).toHaveCount(1)
  await expect(input(page, 0, "quantity")).toHaveValue("1")

  await scan(page, "2000000000008")
  await expect(question.getByRole("button", { name: /Колодки/ })).toBeFocused()
  await page.keyboard.press("ArrowDown")
  await page.keyboard.press("Enter")
  await expect(question).toBeHidden()
  await expect(input(page, 0, "quantity")).toHaveValue("2")
})

test("a scanned package is a line with its quantity in the item's unit", async ({ page }) => {
  const { saved } = await open(page)
  await expect(input(page, 0, "quantity")).toHaveValue("1")
  await scan(page, "10614141000415")
  await scan(page, "10614141000415")
  await expect(input(page, 1, "quantity")).toHaveValue("24")
  await expect(input(page, 1, "packages")).toHaveValue("2")
  await expect(cell(page, 1, "packageId")).toContainText("Коробка")
  await input(page, 1, "packages").fill("3")
  await input(page, 1, "packages").press("Tab")
  await expect(input(page, 1, "quantity")).toHaveValue("36")
  await page.getByRole("button", { name: "Записать", exact: true }).click()
  await expect.poll(() => saved.length).toBe(1)
  expect(saved[0].goods?.[1]).toMatchObject({ itemId: oil.id, packageId: box.id, packages: 3, quantity: 36 })
  expect(saved[0].goods?.[1]).not.toHaveProperty("packageRatio")
})

test("a package chosen by hand is one of the line's item and brings its ratio", async ({ page }) => {
  const { lists } = await open(page)
  await input(page, 0, "quantity").fill("18")
  await input(page, 0, "quantity").press("Tab")
  await cell(page, 0, "packageId").getByRole("combobox").click()
  await page.getByRole("option", { name: /Коробка/ }).click()
  await expect(page.locator("tr", { has: cell(page, 0, "packageId") }).getByRole("cell").last()).toHaveText("12")
  await expect(input(page, 0, "packages")).toHaveValue(/^1[.,]5$/)
  await expect(input(page, 0, "quantity")).toHaveValue("18")
  expect(lists.some((search) => search.includes("ownerId") && search.includes(oil.id))).toBe(true)
})

test("a scan in the pick dialog goes to the cart", async ({ page }) => {
  await open(page)
  await page.getByRole("button", { name: /^Подбор/ }).first().click()
  const dialog = page.getByRole("dialog", { name: "Подбор: Товары" })
  await expect(dialog.getByRole("textbox", { name: "Поиск в справочнике" })).toBeFocused()
  await scan(page, "10614141000415")
  await expect(dialog.locator(`input[data-cart-id="${oil.id}"]`)).toHaveValue("12")
  await expect(dialog.getByRole("textbox", { name: "Поиск в справочнике" })).toHaveValue("")
  await scan(page, "2000000000008")
  const question = page.getByRole("dialog", { name: "Какой товар отсканирован?" })
  await question.getByRole("button", { name: /Колодки/ }).click()
  await expect(dialog.locator(`input[data-cart-id="${pads.id}"]`)).toHaveValue("1")
  await expect(items(page)).toHaveCount(1)
})

test("labels are filled with what the receipt accepted", async ({ page }) => {
  const { filled } = await open(page)
  await page.getByRole("button", { name: "Напечатать этикетки на принятый товар" }).click()
  await expect(page).toHaveURL(/\/processings\/print_labels$/)
  const label = (line: number) => page.locator(`td[data-field="items.${line}.quantity"] input`)
  await expect(label(0)).toHaveValue("3")
  await expect(label(1)).toHaveValue("2")
  await expect(page.locator('td[data-field="receipts.0.receiptId"]')).toContainText("ПН-1")
  expect(filled[0]).toMatchObject({ receipts: [{ receiptId: receipt.id }] })
  await expect(page.getByRole("button", { name: "Показать макет" })).toBeVisible()

  // Filling again asks first: the user may have changed the numbers.
  await label(0).fill("1")
  await label(0).press("Tab")
  await press(page, page.getByRole("button", { name: "Заполнить из поступлений" }), 1)
  await page.getByRole("alertdialog").getByRole("button", { name: "Заполнить", exact: true }).click()
  await expect(label(0)).toHaveValue("3")
  expect(filled[1]).toMatchObject({ receipts: [{ receiptId: receipt.id }] })
})

test("Data Matrix stays in the selected row without a barcode lookup or a quantity change", async ({ page }) => {
  const { scanned } = await open(page)
  const code = "0104601234567893215AbC123456789\x1d93abcd"
  const quantityCell = input(page, 0, "quantity")
  await quantityCell.focus()
  await scan(page, code)
  await expect(input(page, 0, "markingCodes")).toHaveValue(code)
  await quantityCell.focus()
  await scan(page, code)
  await expect(page.getByText("Этот код уже есть в документе")).toBeVisible()
  await expect(input(page, 0, "markingCodes")).toHaveValue(code)
  await expect(quantityCell).toHaveValue("1")
  expect(scanned).toEqual([])
})
