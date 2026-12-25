import { test, expect } from "@playwright/test"
import { buildFilterItems, closedReferences, hasConditions, sameConditions, indexFilterFields, openReference, shortFieldLabel } from "../../lib/filter-utils"
import { exactFilterEntryError } from "../../lib/filter-numbers"
import { extractFilterValue, isColumnFilterValueReady } from "../../lib/list-column-filter"
import { reportMetaToFilterFieldsMeta } from "../../lib/report-filter-adapter"
import type { FilterFieldMeta } from "../../types/filter"
import type { FieldTreeNode, ReportMeta } from "../../types/report-meta"

const money: FilterFieldMeta = { key: "totalAmount", label: "Сумма", fieldType: "money" }
const quantity: FilterFieldMeta = { key: "quantity", label: "Количество", fieldType: "number", valueScale: 10000 }

test("filter values keep exact money strings across a clicked cell, ranges and HTTP JSON", () => {
    const amount = "9007199254740993"
    expect(extractFilterValue({ totalAmount: amount }, "totalAmount", money)).toBe(amount)
    const entry = { operator: "between", value: { from: "-9223372036854775808", to: "9223372036854775807" } } as const
    expect(exactFilterEntryError(money, entry)).toBeUndefined()
    expect(isColumnFilterValueReady(money, entry.value, entry.operator)).toBe(true)
    const items = buildFilterItems({ totalAmount: entry }, [money])
    expect(JSON.parse(JSON.stringify(items))).toEqual([
        { field: "total_amount", fieldType: "money", operator: "gte", value: entry.value.from },
        { field: "total_amount", fieldType: "money", operator: "lte", value: entry.value.to },
    ])
    for (const value of [9007199254740992, "1.2", "1e2", "01", "-0", "9223372036854775808"]) {
        expect(exactFilterEntryError(money, { operator: "eq", value })).toBeTruthy()
        expect(isColumnFilterValueReady(money, value, "eq")).toBe(false)
    }
})

test("quantity filters preserve decimals and reject precision or range loss", () => {
    for (const value of ["-922337203685477.5808", "922337203685477.5807", "0.0001"]) {
        expect(exactFilterEntryError(quantity, { operator: "eq", value })).toBeUndefined()
        expect(extractFilterValue({ quantity: value }, "quantity", quantity)).toBe(value)
        const items = buildFilterItems({ quantity: { operator: "eq", value } }, [quantity])
        expect(items).toStrictEqual([{ field: "quantity", fieldType: "number", operator: "eq", value }])
    }
    for (const value of ["922337203685477.5808", "0.00001", "1e2", ".1", "1.", " 1"]) {
        expect(exactFilterEntryError(quantity, { operator: "eq", value })).toBeTruthy()
        expect(isColumnFilterValueReady(quantity, value, "eq")).toBe(false)
    }
    expect(exactFilterEntryError(money, { operator: "null" })).toBeUndefined()
})

test("a multiword table part and its reference column use snake case in filters", () => {
    const field: FilterFieldMeta = { key: "visitReasons.itemId", label: "Номенклатура", fieldType: "reference" }
    expect(buildFilterItems({ [field.key]: { operator: "eq", value: "item" } }, [field])).toEqual([
        { field: "visit_reasons.item_id", fieldType: "reference", operator: "eq", value: "item" },
    ])
})

test("a field of the referenced object keeps its type in a header and in a table part", () => {
    const name: FilterFieldMeta = { key: "name", label: "Наименование", fieldType: "string" }
    const fields: FilterFieldMeta[] = [
        { key: "counterpartyId", label: "Контрагент", fieldType: "reference", refFields: [name] },
        { key: "goods.itemId", label: "Номенклатура", fieldType: "reference", refFields: [name] },
    ]
    expect(buildFilterItems({
        "counterpartyId.name": { operator: "contains", value: "Ромашка" },
        "goods.itemId.name": { operator: "null" },
    }, fields)).toEqual([
        { field: "counterparty_id.name", fieldType: "string", operator: "contains", value: "Ромашка" },
        { field: "goods.item_id.name", fieldType: "string", operator: "null" },
    ])
})

test("fields behind nested references open level by level and keep their path, name and type", () => {
    const amount: FilterFieldMeta = { key: "limit", label: "Лимит", fieldType: "money" }
    const customer: FilterFieldMeta = { key: "counterpartyId", label: "Контрагент", fieldType: "reference", hasRefFields: true }
    const parent: FilterFieldMeta = { key: "parentId", label: "Родитель", fieldType: "reference", hasRefFields: true }
    let fields: FilterFieldMeta[] = [
        { key: "contractId", label: "Договор", fieldType: "reference", refFields: [customer] },
        { key: "goods.contractId", label: "Договор", fieldType: "reference", refFields: [customer] },
    ]
    const key = "goods.contractId.counterpartyId.parentId.limit"
    const values = { [key]: { operator: "eq", value: "100" }, "contractId.counterpartyId": { operator: "null" } } as const
    expect(closedReferences(fields, Object.keys(values))).toEqual(["goods.contractId.counterpartyId", "goods.contractId.counterpartyId.parentId"])

    fields = openReference(fields, "goods.contractId.counterpartyId", [parent])
    expect(closedReferences(fields, Object.keys(values))).toEqual(["goods.contractId.counterpartyId.parentId"])
    fields = openReference(fields, "goods.contractId.counterpartyId.parentId", [amount])
    expect(closedReferences(fields, Object.keys(values))).toEqual([])
    expect(closedReferences(fields, ["contractId.counterpartyId.parentId"])).toEqual(["contractId.counterpartyId"])

    const field = indexFilterFields(fields).get(key)
    expect(field).toMatchObject({ key, label: "Договор → Контрагент → Родитель → Лимит", fieldType: "money" })
    expect(shortFieldLabel(field!)).toBe("Лимит")
    expect(buildFilterItems(values, fields)).toEqual([
        { field: "goods.contract_id.counterparty_id.parent_id.limit", fieldType: "money", operator: "eq", value: "100" },
        { field: "contract_id.counterparty_id", fieldType: "reference", operator: "null" },
    ])
    // The reader has no access any more: the answer is empty and nothing is asked for again.
    expect(closedReferences(openReference(fields, "contractId.counterpartyId", []), ["contractId.counterpartyId.parentId"])).toEqual([])
})

test("a report is filtered through as many references as a list", () => {
    const name = { name: "name", label: "Наименование", type: "string", kind: "attribute" }
    const ref = (key: string, label: string, children: FieldTreeNode[]): FieldTreeNode =>
        ({ key, name: key.split(".").at(-1)!, label, type: "ref", kind: "dimension", refCategory: "catalog", refRoute: "x", refPresentation: "name", children })
    const path = "customer_order_id.contractId.counterpartyId"
    const report: ReportMeta = { key: "x", name: "X", filters: [], columns: [], groupBy: [], totals: [], exportFormats: [], availableFields: [] }
    const fields = reportMetaToFilterFieldsMeta({ ...report, availableFields: [ref("customer_order_id", "Заказ", [
        ref("customer_order_id.contractId", "Договор", [ref(path, "Контрагент", [{ ...name, key: `${path}.name` }])]),
    ])] })
    expect(indexFilterFields(fields).get(`${path}.name`)).toMatchObject({ label: "Заказ → Договор → Контрагент → Наименование", fieldType: "string" })
    expect(buildFilterItems({ [`${path}.name`]: { operator: "contains", value: "Альфа" } }, fields, undefined, true)).toEqual([
        { field: `${path}.name`, fieldType: "string", operator: "contains", value: "Альфа" },
    ])
})

test("the same conditions are found whatever their order, empty entries and names of references", () => {
    const id = "20000000-0000-4000-8000-000000000001"
    const view = { status: { operator: "eq", value: "open" }, customerId: { operator: "eq", value: { id, name: "Ромашка" } } } as const
    expect(sameConditions(view, {
        customerId: { operator: "eq", value: { id, name: "Ромашка, ООО" } }, number: { operator: "contains", value: "" }, status: { operator: "eq", value: "open" },
    })).toBe(true)
    expect(sameConditions(view, { ...view, status: { operator: "neq", value: "open" } })).toBe(false)
    expect(sameConditions(view, { status: view.status })).toBe(false)
    expect(sameConditions({ status: { operator: "null", value: "open" } }, { status: { operator: "null", value: undefined } })).toBe(true)
    expect(sameConditions({ __period__: { operator: "gte", value: { from: "2026-12-01" } } }, { __period__: { operator: "gte", value: { from: "2026-12-02" } } })).toBe(false)
    expect(hasConditions({ number: { operator: "contains", value: "" } })).toBe(false)
})
