import { expect, test } from "@playwright/test"
import { getDynamicNavItems } from "@/lib/command-nav-items"
import { entryAllowed } from "@/lib/navigation-access"
import { missingFields, recordPayload, recordText, recorderUrl, registerColumns } from "@/lib/register-records"
import type { MetadataField } from "@/lib/schemas/metadata"
import type { EntityMeta } from "@/types/metadata"

const currency = "20000000-0000-4000-8000-000000000001"
const order = "20000000-0000-4000-8000-000000000002"
const fields: MetadataField[] = [
  { name: "period", label: "Период", type: "date", required: true },
  { name: "recorder", label: "Регистратор", type: "typed_ref" },
  { name: "currencyId", label: "Валюта", type: "reference", referenceType: "currency", required: true },
  { name: "quantity", label: "Количество", type: "number" },
  { name: "amount", label: "Сумма", type: "money", unitField: "currencyId" },
  { name: "active", label: "Действует", type: "boolean", required: true },
]
const row = {
  id: "key", period: "2026-10-12", quantity: "1234.5", amount: "150000", active: false, currencyId: currency,
  currency: { id: currency, name: "Иена", symbol: "¥", decimalPlaces: 0 },
  recorder: { refType: "Order", refId: order }, recorderDisplay: { id: order, name: "Заказ №7" },
}
const without = (name: keyof typeof row) => Object.fromEntries(Object.entries(row).filter(([key]) => key !== name))
const text = (name: string, from: Parameters<typeof recordText>[1] = row) =>
  recordText(fields.find((f) => f.name === name)!, from, fields).replace(/\s/g, " ")

test("a record shows names, days and amounts in the currency of the record", () => {
  expect(["period", "recorder", "currencyId", "quantity", "amount", "active"].map((name) => text(name)))
    .toEqual(["12.10.2026", "Заказ №7", "Иена", "1 234,5", "150 000 ¥", "Нет"])
})

test("an object the reader may not see is not taken for an empty value", () => {
  expect(text("recorder", without("recorderDisplay"))).toBe("Объект недоступен")
  expect(text("recorder", {})).toBe("—")
  expect(text("amount", without("currency"))).toBe("—")
})

test("the register is ordered by its period only, amounts are summed in their currency", () => {
  const columns = registerColumns(fields)
  expect(columns.filter((c) => c.sortable).map((c) => c.key)).toEqual(["period"])
  expect(columns.map((c) => c.key)).toEqual(["period", "recorderDisplay", "currency", "quantity", "amount", "active"])
  const amount = columns.find((c) => c.key === "amount")?.summary?.(row)
  expect(String(amount?.value)).toBe("150000")
  expect(amount?.unit).toBe("¥")
})

test("a record opens the document that wrote it only for those who may see it", () => {
  const byName = { Order: { key: "order", name: "Order", type: "document", routePrefix: "order" } as EntityMeta }
  expect(recorderUrl(row, byName)).toBe(`/documents/orders/${order}`)
  expect(recorderUrl(without("recorderDisplay"), byName)).toBeUndefined()
  expect(recorderUrl(without("recorder"), byName)).toBeUndefined()
})

test("a change sends the stored values without the names beside them", () => {
  expect(recordPayload(row, fields)).toEqual({
    period: "2026-10-12", recorder: row.recorder, currencyId: currency, quantity: "1234.5", amount: "150000", active: false,
  })
  expect(recordPayload({ period: null, quantity: "", amount: "0" }, fields)).toEqual({ amount: "0" })
  expect(missingFields({ period: "2026-10-12" }, fields)).toEqual(["Валюта"])
})

test("registers are offered to those who may read at least one", () => {
  const stock = { key: "stock", name: "stock", type: "register", presentation: { singular: "Запасы", plural: "Запасы" }, readPermission: "register:stock:read" } as EntityMeta
  const item = { lists: "register" as const }
  expect(entryAllowed(item, [stock], (code) => code === "register:stock:read")).toBe(true)
  expect(entryAllowed(item, [stock], () => false)).toBe(false)
  expect(entryAllowed(item, [], () => true)).toBe(false)
  const [entry] = getDynamicNavItems([stock])
  expect(entry).toMatchObject({ url: "/registers/stock", label: "Регистр: Запасы", permission: "register:stock:read" })
})
