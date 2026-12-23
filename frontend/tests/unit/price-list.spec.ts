import { expect, test } from "@playwright/test"
import {
  brandDecisions, decided, mapColumns, missingParameters, priceChange, priceListParams, priceListReport,
} from "../../configuration/automotive/lib/price-list"

test("the headers suppliers use suggest their columns, each once", () => {
  expect(mapColumns({}, ["Каталожный номер", "Производитель", "Наименование товара", "Цена, руб", "Кол-во", "Срок поставки, дн", "Кратность", "Вероятность"])).toEqual({
    articleColumn: "Каталожный номер", brandColumn: "Производитель", nameColumn: "Наименование товара", priceColumn: "Цена, руб",
    stockColumn: "Кол-во", deliveryColumn: "Срок поставки, дн", multiplicityColumn: "Кратность", probabilityColumn: "Вероятность",
  })
  expect(mapColumns({}, ["Part Number", "Brand", "Description", "Price", "Qty"])).toMatchObject({
    articleColumn: "Part Number", brandColumn: "Brand", nameColumn: "Description", priceColumn: "Price", stockColumn: "Qty", deliveryColumn: "",
  })
  expect(mapColumns({}, ["Код", "Значение"])).toMatchObject({ articleColumn: "", priceColumn: "" })
})

test("a corrected file keeps the columns chosen by hand and drops those it lost", () => {
  const values = { articleColumn: "Код", priceColumn: "Опт", nameColumn: "Старое", brandId: "b" }
  expect(mapColumns(values, ["Код", "Артикул", "Опт", "Цена", "Название", "Бренд"])).toMatchObject({
    articleColumn: "Код", priceColumn: "Опт", nameColumn: "Название", brandColumn: "",
  })
})

test("the form names what the check still needs", () => {
  expect(missingParameters({})).toHaveLength(5)
  const values = { supplierId: "s", currencyId: "c", articleColumn: "А", priceColumn: "Ц" }
  expect(missingParameters(values)).toEqual(["колонку бренда или один бренд на весь прайс"])
  expect(missingParameters({ ...values, brandId: "b" })).toEqual([])
})

test("the parameters leave out what the server refuses together", () => {
  expect(priceListParams({ file: "f", brandColumn: "Бренд", brandId: "b", rate: " ", maxChange: "15" })).toEqual({
    file: "f", brandColumn: "Бренд", brandId: null, rate: null, maxChange: 15, deliveryDays: 0, brands: [],
  })
  expect(priceListParams({ brandColumn: "", brandId: "b", rate: "92.5" })).toMatchObject({ brandId: "b", rate: "92.5" })
})

test("a decision on another brand needs the brand", () => {
  expect(decided({ name: "MANN", create: true, brandId: null })).toBe(true)
  expect(decided({ name: "MANN", create: false, brandId: null })).toBe(false)
  expect(brandDecisions([{ name: "MANN", create: false, brandId: "b" }])).toHaveLength(1)
  expect(brandDecisions("broken")).toEqual([])
})

test("prices are compared without floating point", () => {
  expect(priceChange("10000", "15000")).toBe("+50 %")
  expect(priceChange("30000", "20000")).toBe("-33,3 %")
  expect(priceChange("0", "5")).toBe("")
})

test("a report is read whole or not at all", () => {
  const report = {
    lines: 2, added: 1, changed: 0, same: 0, removed: 0, held: 1, skipped: 0, unbranded: 0, recurrency: 0, brands: null, brandCount: 0,
    deviations: [{ line: 3, article: "A", brand: "B", name: "", oldPrice: "100", newPrice: 250 }], deviationCount: 1, currency: "RUB", decimalPlaces: 2,
  }
  expect(priceListReport(report)).toMatchObject({ brands: [], deviations: [{ newPrice: "250" }] })
  expect(priceListReport({ lines: 2 })).toBeUndefined()
})
