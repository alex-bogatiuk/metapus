import { expect, test } from "@playwright/test"
import { withDocumentDate, withFieldDefaults } from "../../lib/field-defaults"
import { transferPicks } from "../../lib/pick-lines"
import type { MetadataField } from "../../lib/schemas/metadata"
import { ROW_KEY, addRow } from "../../lib/table-part-rows"

const fields: MetadataField[] = [
  { name: "legalForm", type: "enum", default: "company" },
  { name: "isActive", type: "boolean", default: "true" },
  { name: "days", type: "integer", default: "30" },
  { name: "rate", type: "decimal", default: "0.20" },
  { name: "comment", type: "string" },
]

test("defaults take the field's wire type and fill only what is blank", () => {
  expect(withFieldDefaults({}, fields)).toEqual({ legalForm: "company", isActive: true, days: 30, rate: "0.20" })
  expect(withFieldDefaults({ legalForm: "", isActive: false, days: 0, rate: null }, fields))
    .toEqual({ legalForm: "company", isActive: false, days: 0, rate: "0.20" })
})

test("without anything to fill the same object comes back", () => {
  const data = { comment: "" }
  expect(withFieldDefaults(data, fields.slice(-1))).toBe(data)
})

test("calculated fields follow the defaults", () => {
  expect(withFieldDefaults({ price: 5 }, [
    { name: "quantity", type: "integer", default: "2" },
    { name: "price", type: "integer" },
    { name: "total", type: "integer", calc: "quantity*price", readOnly: true },
  ])).toEqual({ price: 5, quantity: 2, total: 10 })
})

test("a new or picked line starts with the defaults; what the pick brings wins", () => {
  expect(addRow([], { quantity: 1 })).toEqual([{ quantity: 1, [ROW_KEY]: expect.any(String) }])
  const item: MetadataField = { name: "itemId", type: "reference", referenceType: "item" }
  const quantity: MetadataField = { name: "quantity", type: "number" }
  const picked = transferPicks([], [{ id: "i-1", name: "Гвозди", quantity: "3" }], { item, quantity }, false, { quantity: 1, unit: "pcs" })
  expect(picked.rows[0]).toMatchObject({ itemId: "i-1", quantity: 3, unit: "pcs" })
})

test("a new document is dated now, a given date stays", () => {
  const moment = { name: "date", type: "datetime" } as MetadataField
  expect(Date.now() - Date.parse(String(withDocumentDate({}, [moment]).date))).toBeLessThan(5000)
  expect(withDocumentDate({ date: "2026-01-05T10:00:00Z" }, [moment]).date).toBe("2026-01-05T10:00:00Z")
  expect(withDocumentDate({}, [{ name: "name", type: "string" } as MetadataField])).toEqual({})
})
