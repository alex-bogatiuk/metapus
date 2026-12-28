import { expect, test } from "@playwright/test"
import { addScanned, type ScannedItem } from "../../lib/item-scan"
import type { JsonObject } from "../../lib/json-value"
import { pickTarget } from "../../lib/pick-lines"
import type { MetadataField } from "../../lib/schemas/metadata"

const quantity = { type: "number", valueScale: 10000 } as const
const columns = [
    { name: "itemId", type: "reference", referenceType: "item", required: true },
    { name: "quantity", ...quantity },
    { name: "packageId", type: "reference", referenceType: "item_package", ownerField: "itemId" },
    { name: "packages", ...quantity },
    { name: "packageRatio", ...quantity, readOnly: true, from: "packageId.ratio" },
] as MetadataField[]
const writable = columns.filter((column) => !column.readOnly).map((column) => column.name)
const one: ScannedItem = { id: "oil", name: "Масло", code: "M-1", quantity: "1", note: "", cells: [] }
const box = (ratio = "12"): ScannedItem => ({ ...one, quantity: ratio, note: "Коробка", cells: [
    { column: "packageId", value: "box", name: "Коробка" }, { column: "packages", value: "1", name: "" }, { column: "packageRatio", value: ratio, name: "" },
] })
const scan = (rows: JsonObject[], item: ScannedItem, part = columns, accepts = writable, defaults: JsonObject = {}) =>
    addScanned(rows, item, pickTarget(part, accepts)!, part, accepts, defaults).rows

test("a code read again adds to its line, and a package keeps a line of its own", () => {
    let rows = scan(scan([], one), one)
    expect(rows).toHaveLength(1)
    expect(rows[0]).toMatchObject({ itemId: "oil", item: { id: "oil", name: "Масло", code: "M-1" }, quantity: 2 })
    rows = scan(scan(rows, box()), box())
    expect(rows).toHaveLength(2)
    expect(rows[1]).toMatchObject({ packageId: "box", package: { id: "box", name: "Коробка" }, packages: 2, packageRatio: 12, quantity: 24 })
    expect(scan(rows, one)[0]).toMatchObject({ quantity: 3 })
    // The box has changed since the line was entered: the old line keeps its ratio.
    expect(scan(rows, box("10")).map((row) => row.quantity)).toEqual([2, 24, 10])
})

test("a part without packages takes the quantity in the item's unit", () => {
    const plain = columns.slice(0, 2)
    const rows = scan(scan([], box(), plain), one, plain)
    expect(rows).toHaveLength(1)
    expect(rows[0]).toMatchObject({ quantity: 13 })
    expect(rows[0]).not.toHaveProperty("packageId")
    // The same when the user may not fill the package.
    expect(scan([], box(), columns, ["itemId", "quantity"])[0]).not.toHaveProperty("packages")
    // Whole numbers only: a part of a unit takes a whole label.
    const labels = [columns[0], { name: "quantity", type: "integer", default: "1" }] as MetadataField[]
    expect(scan([], box("2.5"), labels, writable, { quantity: 1 })[0]).toMatchObject({ quantity: 3 })
})

test("a decimal sent as text stays text, and fractions add exactly", () => {
    expect(scan([{ itemId: "oil", quantity: "0.1" }], { ...one, quantity: "0.2" })[0].quantity).toBe("0.3")
    expect(scan([{ itemId: "oil", quantity: 0.1 }], { ...one, quantity: "0.2" })[0].quantity).toBe(0.3)
})
