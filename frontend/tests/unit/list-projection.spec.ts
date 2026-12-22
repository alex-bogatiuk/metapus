import { expect, test } from "@playwright/test"
import { collectPickerFields, collectTableFields, MAX_LIST_URL_LENGTH, normalizeListFields } from "../../lib/list-projection"
import { buildListQS } from "../../lib/api/core"
import { withReferenceListParams } from "../../lib/reference-utils"

test("normalizeListFields deduplicates, sorts deterministically, and rejects invalid keys", () => {
  expect(normalizeListFields(["date", "number", "customer", "date", ""])).toEqual(["customer", "date", "number"])
  expect(normalizeListFields(["number", "date"])).toEqual(normalizeListFields(["date", "number"]))
  expect(normalizeListFields(["attributes.color", "number"])).toEqual(["attributes", "number"])
  expect(normalizeListFields(["bad key", "1digit", "a;DROP"])).toBeUndefined()
  expect(normalizeListFields([])).toBeUndefined()
})

test("collectTableFields uses requiredFields, adds currency for money, and stays order-invariant", () => {
  const colsA = [
    { key: "number", type: "string" },
    { key: "amount", type: "money", requiredFields: ["amount", "currency"] },
    { key: "basisDisplay", type: "reference", requiredFields: ["basisDisplay", "basis"] },
  ]
  const colsB = [colsA[2], colsA[0], colsA[1]]
  expect(collectTableFields(colsA)).toEqual(["amount", "basis", "basisDisplay", "currency", "number"])
  expect(collectTableFields(colsB)).toEqual(collectTableFields(colsA))
  expect(collectTableFields([{ key: "totalAmount", type: "money" }])).toEqual(["currency", "totalAmount"])
})

test("collectPickerFields includes document/catalog identity and hierarchy dependencies", () => {
  expect(collectPickerFields([{ key: "article", type: "string" }], { isDocument: false, hasGroups: true }))
    .toEqual(["article", "code", "isFolder", "name", "parentId"])
  expect(collectPickerFields([{ key: "customer", type: "reference" }], { isDocument: true }))
    .toEqual(["customer", "date", "number"])
})

test("buildListQS and withReferenceListParams serialize sorted fields and respect URL length guard", () => {
  expect(buildListQS({ limit: 100, skipCount: true, fields: ["date", "number", "customer"] }))
    .toBe("?limit=100&skipCount=true&fields=customer%2Cdate%2Cnumber")
  expect(buildListQS({ limit: 100, fields: [] })).toBe("?limit=100")

  const hugeFilter = [{ field: "description", operator: "eq" as const, value: "x".repeat(MAX_LIST_URL_LENGTH) }]
  expect(buildListQS({ filter: hugeFilter, fields: ["number", "date"] })).not.toContain("fields=")

  expect(withReferenceListParams("/catalog/items", { limit: 50, skipCount: true, fields: ["name", "code", "article"] }))
    .toBe("/catalog/items?limit=50&skipCount=true&fields=article%2Ccode%2Cname")
})
