import { expect, test } from "@playwright/test"
import { buildDisplayRows } from "../../lib/report-grouping"
import { refListEndpoint, refPagePath, refPresentationPath } from "../../lib/report-ref"
import { groupSecurityEntities } from "../../lib/security-entities"

const id = "10000000-0000-4000-8000-000000000008"

test("a reference in a report is shown by its target's presentation and opens the target's page", () => {
  expect(refPresentationPath("item_id", { refCategory: "catalog", refPresentation: "name" })).toBe("item_id.name")
  expect(refPresentationPath("customer_order_id", { refCategory: "document", refPresentation: "number" })).toBe("customer_order_id.number")
  expect(refPresentationPath("legacy_id")).toBe("legacy_id.name")

  expect(refPagePath("customer-order", id, "document")).toBe(`/documents/customer-orders/${id}`)
  expect(refPagePath("item", id, "catalog")).toBe(`/catalogs/items/${id}`)
  expect(refPagePath("item", "00000000-0000-0000-0000-000000000000", "catalog")).toBeUndefined()
  expect(refPagePath(undefined, id, "catalog")).toBeUndefined()

  expect(refListEndpoint("customer-order", "document")).toBe("/document/customer-order")
  expect(refListEndpoint("item", "catalog")).toBe("/catalog/item")
})

test("security entities are grouped into catalogs, documents and registers", () => {
  const groups = groupSecurityEntities([
    { key: "item", name: "Item", type: "catalog", presentation: { singular: "Номенклатура" } },
    { key: "goods_issue", name: "GoodsIssue", type: "document", presentation: { singular: "Расходная накладная" } },
    { key: "stock", name: "stock", type: "register", presentation: { singular: "Запасы" } },
  ])
  expect(groups.catalogs.map(e => e.value)).toEqual(["item"])
  expect(groups.documents.map(e => e.value)).toEqual(["goods_issue"])
  expect(groups.registers).toEqual([{ value: "stock", label: "Запасы" }])
  expect(groups.labels.stock).toBe("Запасы")
})

test("a reference groups by its ID and is labelled by its presentation", () => {
  const rows = buildDisplayRows([
    { customer_order_id: "a", customer_order_id__number: "ЗК-1", quantity: "1" },
    { customer_order_id: "b", customer_order_id__number: "ЗК-1", quantity: "2" },
    { customer_order_id: "a", customer_order_id__number: "ЗК-1", quantity: "3" },
  ], ["customer_order_id"], [])
  const groups = rows.filter((row) => row.kind === "group")
  expect(groups.map((row) => [row.label, row.count])).toEqual([["ЗК-1", 2], ["ЗК-1", 1]])
})
