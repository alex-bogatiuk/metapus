import { expect, test } from "@playwright/test"
import { initialMassEditValue, massEditCellText, massEditOutcomes, massEditParams, massEditPreview, previewedItems } from "../../lib/mass-edit"
import type { MetadataField } from "../../lib/schemas/metadata"

const field = (type: MetadataField["type"], extra: Partial<MetadataField> = {}): MetadataField => ({ name: "f", label: "Р", type, ...extra } as MetadataField)
const item = (id: string, version = 1) => ({ id, name: id, version })

test("the outcome tells skipped, changed and untouched items apart", () => {
    const states = (checkpoint: number, active: boolean) =>
        massEditOutcomes([item("a"), item("b"), item("c")], checkpoint, active, [{ line: 1, message: "Занят" }]).map(row => row.state)
    expect(states(2, true)).toEqual(["skipped", "changed", "waiting"])
    expect(states(2, false)).toEqual(["skipped", "changed", "untouched"])
    expect(states(3, false)).toEqual(["skipped", "changed", "changed"])
})

test("the run takes only the items the preview has shown as changing", () => {
    const row = { code: "", old: [], name: "n" }
    const preview = massEditPreview({ fields: [], rows: [
        { ...row, id: "a", version: 3, state: "change" }, { ...row, id: "b", version: 2, state: "unchanged" }, { ...row, id: "c", version: 0, state: "problem", problem: "нет" },
    ] })
    expect(preview && previewedItems(preview)).toEqual([{ id: "a", name: "n", version: 3 }])
    expect(massEditPreview({ rows: 1 })).toBeUndefined()
    expect(massEditParams({ catalog: "", fields: [] })).toEqual({ catalog: "", items: [], fields: [] })
})

test("only a value that can be cleared starts as a cleared one", () => {
    expect(initialMassEditValue(field("reference"))).toEqual({ field: "f", value: null })
    expect(initialMassEditValue(field("reference", { required: true }))).toEqual({ field: "f" })
    expect(initialMassEditValue(field("integer"))).toEqual({ field: "f" })
    expect(initialMassEditValue(field("boolean"))).toEqual({ field: "f", value: false })
})

test("a value reads as on the item's form", () => {
    expect(massEditCellText({ value: null }, field("date"))).toBe("не заполнено")
    expect(massEditCellText({ value: "x", display: "Опт" }, field("reference"))).toBe("Опт")
    expect(massEditCellText({ value: "sale" }, field("enum", { enumValues: [{ value: "sale", label: "Продажа" }] }))).toBe("Продажа")
    expect(massEditCellText({ value: false }, field("boolean"))).toBe("Нет")
    expect(massEditCellText({ value: 0 }, field("integer"))).toBe("0")
})
