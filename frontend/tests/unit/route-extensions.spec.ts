// An add-on's route table merges its fields of a base catalog into the
// base's routes (extends): «Автобизнес» adds the brand of an item.
import { expect, test } from "@playwright/test"
import { z } from "zod"
import { httpRoutes as tradeRoutes } from "../../configuration/trade/lib/generated/http-contract-routes"
import { httpRoutes as automotiveRoutes } from "../../configuration/automotive/lib/generated/http-contract-routes"
import { findHTTPContract, formRequestParts, projectFormRequest, registerHTTPRoutes, validateHTTPBody } from "../../lib/http-contracts"
import type { HTTPRouteContract } from "../../lib/http-contract-types"

test.describe.configure({ mode: "serial" })

const brandId = "0196ccfb-e149-7be6-90f3-b3f50e5c97d1"

test("an extension route needs its base route", () => {
  const orphan: HTTPRouteContract[] = [{ scope: "api", method: "POST", path: "/catalog/no-such-catalog", request: null, requestFields: null, response: null, extends: true }]
  expect(() => registerHTTPRoutes(orphan)).toThrow("extends a route that is not registered")
})

test("the add-on's fields join the base's create and update requests", () => {
  registerHTTPRoutes(tradeRoutes)
  registerHTTPRoutes(automotiveRoutes)
  const draft = { code: "IT-1", name: "Фильтр", article: "W 712/75", manufacturer: "", unit: "шт", brandId, normalizedArticle: "W71275", attributes: {} }
  const created = projectFormRequest("POST", "/catalog/items", draft)
  expect(created.brandId).toBe(brandId)
  expect(created.article).toBe("W 712/75")
  expect(created).not.toHaveProperty("normalizedArticle")
  expect(projectFormRequest("PUT", "/catalog/items/0196", { ...draft, version: 3 }).brandId).toBe(brandId)

  const contract = findHTTPContract("api", "POST", "/catalog/items")!
  expect(() => validateHTTPBody(contract, JSON.stringify({ name: "Фильтр", brandId: 7 }))).toThrow()
  expect(() => validateHTTPBody(contract, JSON.stringify({ name: "Фильтр", injected: true }))).toThrow()
  expect(() => validateHTTPBody(contract, JSON.stringify({ name: "Фильтр", brandId }))).not.toThrow()
  expect(contract.extends).toBeUndefined()
})

test("the response carries the add-on's fields", () => {
  const read = findHTTPContract("api", "GET", "/catalog/items/0196")!
  const item = { id: "0196", version: 1, deletionMark: false, code: "IT-1", name: "Фильтр", isFolder: false, attributes: {}, article: "W 712/75", manufacturer: "", unit: "шт", okeiCode: "", kind: "goods", timeNorm: 0, hourly: false, unmarkedRetail: false, useCharacteristics: false, useSeries: false, serialNumbers: false, markingGroup: "", gtin: "", markingCapacity: 0 }
  expect(() => read.response!.parse({ ...item, brandId, normalizedArticle: "W71275" })).not.toThrow()
  expect(() => read.response!.parse(item)).toThrow()
})

test("trade adds the sales price type to the platform's contract routes", () => {
  registerHTTPRoutes(tradeRoutes)
  const uuid = "0196ccfb-e149-7be6-90f3-b3f50e5c97d0"
  const path = "/catalog/contracts"
  const draft = { name: "Договор", counterpartyId: uuid, type: "sale" }
  for (const [method, target, request] of [
    ["POST", path, draft],
    ["PUT", path + "/" + uuid, { ...draft, version: 1 }],
  ] as const) {
    const contract = findHTTPContract("api", method, target)!
    expect(projectFormRequest(method, target, request)).not.toHaveProperty("priceTypeId")
    expect(() => validateHTTPBody(contract, JSON.stringify(request))).not.toThrow()
    for (const priceTypeId of [null, uuid]) {
      const body = { ...request, priceTypeId }
      expect(projectFormRequest(method, target, body)).toMatchObject({ priceTypeId })
      expect(() => validateHTTPBody(contract, JSON.stringify(body))).not.toThrow()
    }
    expect(() => validateHTTPBody(contract, JSON.stringify({ ...request, priceTypeId: "invalid" }))).toThrow()
  }
})

test("the merged request preserves omission and null for an add-on's reference", () => {
  registerHTTPRoutes([{
    scope: "api", method: "PUT", path: "/catalog/items/:id", requestFields: ["seriesId"],
    request: z.strictObject({ seriesId: z.guid().nullable().optional() }),
    response: null, extends: true,
  }])
  const path = "/catalog/items/0196"
  const draft = { name: "Фильтр", brandId, version: 1 }
  expect(projectFormRequest("PUT", path, draft)).not.toHaveProperty("seriesId")
  expect(projectFormRequest("PUT", path, { ...draft, seriesId: null })).toMatchObject({ seriesId: null, brandId })
  expect(() => projectFormRequest("PUT", path, { ...draft, seriesId: "" })).toThrow()
})

test("document row contracts merge the base fields, writable extension fields and both response schemas", () => {
  registerHTTPRoutes(tradeRoutes)
  registerHTTPRoutes(automotiveRoutes)
  const path = "/document/customer-order"
  const contract = findHTTPContract("api", "POST", path)!
  expect(contract.requestParts?.goods).toEqual([
    "lineId", "itemId", "characteristicId", "seriesId", "tariff", "quantity", "reserve", "price", "amount", "vatRateId", "workOrderLine", "requestedArticle", "fitmentChecked",
  ])
  expect(formRequestParts("POST", path).goods).toEqual(contract.requestParts?.goods)

  const header = { date: "2026-11-28T10:00:00Z", customerId: "cu", warehouseId: "wh", currencyId: "rub", vin: "V" }
  const work = { date: header.date, customerId: "cu", currencyId: "rub", vehicleId: brandId, goods: [{ itemId: "labor", quantity: 2, tariff: "12000" }] }
  expect(() => validateHTTPBody(contract, JSON.stringify(work))).not.toThrow()
  expect(projectFormRequest("POST", path, work)).toMatchObject(work)
  const line = { itemId: "it", quantity: 1, requestedArticle: "oc-90", fitmentChecked: true }
  expect(() => validateHTTPBody(contract, JSON.stringify({ ...header, goods: [line] }))).not.toThrow()
  expect(() => validateHTTPBody(contract, JSON.stringify({ ...header, goods: [{ ...line, extra: true }] }))).toThrow()
  expect(() => validateHTTPBody(contract, JSON.stringify({ ...header, goods: [{ ...line, fitmentChecked: 1 }] }))).toThrow()
  expect(() => validateHTTPBody(contract, JSON.stringify({ ...header, goods: [{ ...line, itemId: 1 }] }))).toThrow()

  const part = { ...line, lineId: "l", lineNo: 1, code: 1, itemKind: "goods", unit: "шт", timeNorm: 0, tariff: "0", reserve: 0, price: "0", amount: "0", vatAmount: "0", total: "0", cancelled: 0, released: 0, originLineCode: 0 }
  const doc = { ...header, id: "id", version: 1, deletionMark: false, posted: false, postedVersion: 0, number: "", status: "open", vatMode: "none", totalAmount: "0", mileage: 0 }
  for (const route of [
    findHTTPContract("api", "GET", path + "/id")!,
    findHTTPContract("api", "POST", path + "/id/post")!,
    findHTTPContract("api", "POST", path + "/id/unpost")!,
    findHTTPContract("api", "POST", path + "/id/deletion-mark")!,
  ]) {
    expect(() => route.response!.parse(doc)).not.toThrow()
    expect(() => route.response!.parse({ ...doc, goods: [part] })).not.toThrow()
    expect(() => route.response!.parse({ ...doc, goods: [{ ...part, extra: true }] })).toThrow()
    expect(() => route.response!.parse({ ...doc, goods: [{ ...part, requestedArticle: false }] })).toThrow()
  }
})

test("a route extension cannot add an undeclared table part to a request or a response-only route", () => {
  const extension = {
    scope: "api", path: "/document/customer-order", method: "POST", request: null,
    requestFields: null, response: null, extends: true,
  }
  const schema = z.object({ extra: z.string() })
  expect(() => registerHTTPRoutes([{ ...extension, requestParts: { missing: ["extra"] },
    requestPartSchemas: { missing: schema } }])).toThrow("has no request part missing")
  expect(() => registerHTTPRoutes([{ ...extension, method: "GET", path: extension.path + "/:id",
    responsePartSchemas: { missing: schema } }])).toThrow("has no response part missing")
})

test("the add-on's own part joins document requests and responses", () => {
  registerHTTPRoutes(tradeRoutes)
  registerHTTPRoutes(automotiveRoutes)
  const path = "/document/customer-order"
  const create = findHTTPContract("api", "POST", path)!
  const detail = findHTTPContract("api", "GET", path + "/id")!
  const post = findHTTPContract("api", "POST", path + "/id/post")!
  const list = findHTTPContract("api", "GET", path)!
  expect(formRequestParts("POST", path).recommendations).toEqual(["lineId", "itemId", "description", "quantity", "urgent"])
  const header = { date: "2026-11-28T10:00:00Z", customerId: "cu", warehouseId: "wh", currencyId: "rub", vin: "V" }
  const line = { lineId: "old", itemId: "it", description: "Проверить ремень", quantity: 1, urgent: true }
  const display = { id: "it", name: "Ремень", code: "R-01" }
  const row = { ...line, lineNo: 1, item: display }
  expect(() => validateHTTPBody(create, JSON.stringify({ ...header, recommendations: [line] }))).not.toThrow()
  expect(() => validateHTTPBody(create, JSON.stringify({ ...header, recommendations: [{ ...line, extra: true }] }))).toThrow()
  expect(() => validateHTTPBody(create, JSON.stringify({ ...header, recommendations: null }))).toThrow()
  expect(projectFormRequest("POST", path, { ...header, id: "old-doc", recommendations: [row] })).toEqual({ ...header, recommendations: [line] })

  const doc = { ...header, id: "id", version: 1, deletionMark: false, posted: false, postedVersion: 0, number: "", status: "open", vatMode: "none", totalAmount: "0", mileage: 0 }
  expect(() => detail.response!.parse({ ...doc, recommendations: [] })).not.toThrow()
  expect(() => detail.response!.parse({ ...doc, recommendations: [row] })).not.toThrow()
  expect(() => detail.response!.parse({ ...doc, recommendations: [{ ...row, urgent: "yes" }] })).toThrow()
  expect(() => post.response!.parse({ ...doc, posted: true, postedVersion: 1, recommendations: [row] })).not.toThrow()
  expect(() => list.response!.parse({ items: [doc], hasMore: false, hasPrev: false, totalCount: 1 })).not.toThrow()
  expect(() => list.response!.parse({ items: [{ id: "id", version: 1, deletionMark: false, posted: false, postedVersion: 0 }], hasMore: false, hasPrev: false, totalCount: null })).not.toThrow()
  expect(() => list.response!.parse({ items: [{ ...doc, mileage: "bad" }], hasMore: false, hasPrev: false, totalCount: null })).toThrow()
})
