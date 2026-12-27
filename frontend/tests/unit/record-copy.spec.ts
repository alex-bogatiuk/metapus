import { expect, test } from "@playwright/test"
import { withoutSourceValues } from "../../lib/record-copy"

const meta = {
  fields: [
    { name: "stateId", type: "reference", noCopy: true },
    { name: "priority", type: "integer", noCopy: true, default: "3" },
    { name: "customerId", type: "reference" },
  ] as const,
  tableParts: [
    { name: "goods", columns: [
      { name: "itemId", type: "reference" },
      { name: "orderId", type: "reference", noCopy: true },
      { name: "orderLine", type: "integer", noCopy: true },
    ] as const },
    { name: "notes", columns: [{ name: "text", type: "string" }] as const },
  ],
}
const copyOf = (values: Parameters<typeof withoutSourceValues>[0]) =>
  withoutSourceValues(values, { fields: [...meta.fields], tableParts: meta.tableParts.map((part) => ({ ...part, columns: [...part.columns] })) })

test("a copy drops the values of its source with their names and starts them with defaults", () => {
  const source = {
    stateId: "s-1", state: { id: "s-1", name: "Выполнен" }, stateIdDisplay: { name: "Выполнен" }, priority: 1,
    customerId: "c-1", customer: { id: "c-1", name: "Ромашка" },
    goods: [{ lineId: "line-1", lineNo: 1, itemId: "i-1", orderId: "o-1", order: { id: "o-1", name: "ЗК-1" }, orderLine: 7 }],
    notes: [{ lineId: "line-2", lineNo: 1, text: "Позвонить" }],
  }
  const before = structuredClone(source)
  expect(copyOf(source)).toEqual({
    priority: 3, customerId: "c-1", customer: { id: "c-1", name: "Ромашка" },
    goods: [{ itemId: "i-1" }], notes: [{ text: "Позвонить" }],
  })
  expect(source).toEqual(before)
})

test("a part of the source only is left out with all its rows", () => {
  const part = { name: "allocation", noCopy: true, columns: [{ name: "amount", type: "money" as const }] }
  expect(withoutSourceValues({ amount: 700, allocation: [{ amount: 700 }] }, { fields: [], tableParts: [part] })).toEqual({ amount: 700 })
})

test("a table part the user may not see stays absent", () => {
  expect(copyOf({ customerId: "c-1", goods: null })).toEqual({ priority: 3, customerId: "c-1", goods: null })
})
