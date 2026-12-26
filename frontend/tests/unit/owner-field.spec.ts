import { expect, test } from "@playwright/test"
import { fieldOwner, ownerFilter, ownerHint, withoutOwned } from "@/lib/owner-field"
import type { JsonObject } from "@/lib/json-value"
import type { MetadataField } from "@/lib/schemas/metadata"

const field = (name: string, rest: Partial<MetadataField> = {}): MetadataField => ({ name, type: "reference", ...rest })
const warehouse = field("warehouseId", { label: "Склад", referenceType: "warehouse" })
const bin = field("binId", { referenceType: "storage_bin", ownerField: "warehouseId" })
const item = field("itemId", { referenceType: "item" })

test("a picker offers the records of the chosen owner and waits for it", () => {
  expect(fieldOwner(item, [warehouse], { warehouseId: "w1" })).toBeUndefined()
  expect(ownerFilter(undefined)).toBeUndefined()
  expect(ownerHint(undefined)).toBeUndefined()

  const chosen = fieldOwner(bin, [warehouse], { warehouseId: "w1" })
  expect(ownerFilter(chosen)).toEqual([{ field: "ownerId", operator: "eq", value: "w1" }])
  expect(ownerHint(chosen)).toBeUndefined()

  const missing = fieldOwner(bin, [warehouse], { warehouseId: null })
  expect(ownerFilter(missing)).toBeUndefined()
  expect(ownerHint(missing)).toBe("Сначала заполните «Склад»")
})

test("another owner empties what was chosen among the records of the previous one", () => {
  const parts = [{ name: "goods", columns: [item, bin] }, { name: "services", columns: [item] }]
  const values: JsonObject = {
    warehouseId: "w2", mainBinId: "b0",
    goods: [{ itemId: "i1", binId: "b1", bin: { id: "b1", name: "А-01" } }, { itemId: "i2", binId: null }],
    services: [{ itemId: "i3" }],
  }
  expect(withoutOwned("warehouseId", [warehouse, { ...bin, name: "mainBinId" }], parts, values)).toEqual({
    mainBinId: null,
    goods: [{ itemId: "i1", binId: null, bin: null }, { itemId: "i2", binId: null }],
  })
  expect(withoutOwned("organizationId", [warehouse], parts, values)).toEqual({})
  expect(withoutOwned("warehouseId", [warehouse], parts, { goods: [{ itemId: "i2" }] })).toEqual({})
})
