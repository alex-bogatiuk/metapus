import { expect, test } from "@playwright/test"
import { mergeListColumns } from "../../lib/metadata-columns"
import { ids } from "../helpers"
import { filterValuesSchema, type FilterValues } from "../../lib/schemas/filters"
import { listViewConfigSchema } from "../../lib/schemas/list-views"
import { reportMetadataSchema } from "../../lib/schemas/report-metadata"
import { restoreVariantState } from "../../lib/schemas/report-variants"
import {
    buildFilterItems,
    getDefaultOperator,
    restoreTypedFilters,
    selectTypedFilter,
    typedFilterLabel,
} from "../../lib/filter-utils"
import { extractFilterValue, resolveFilterFieldFromColumn } from "../../lib/list-column-filter"
import { buildDisplayRows } from "../../lib/report-grouping"
import { reportMetaToFilterFieldsMeta } from "../../lib/report-filter-adapter"

const a = { refType: "A", refId: ids.token }
const b = { refType: "B", refId: ids.token }
const options = ["A", "B"].map(name => ({ name, category: "document", label: name, route: "docs" }))
const field = {
    key: "settlementDoc",
    label: "Документ",
    fieldType: "typed_ref" as const,
    allowedRefTypes: options,
}
const values: FilterValues = {
    settlementDoc: { operator: "eq", value: a },
    other: { operator: "in", value: [a, b] },
}
function variant(state: FilterValues) {
    return {
        id: ids.token,
        datasetKey: "journal",
        name: "Вариант",
        authorId: ids.user,
        visibility: "personal",
        isDefault: false,
        version: 1,
        createdAt: "2026-03-01T00:00:00Z",
        updatedAt: "2026-03-01T00:00:00Z",
        config: {
            selectedFields: [],
            visibleColumns: [],
            groupBy: [],
            sortColumn: null,
            sortDirection: "asc",
            filters: { __advancedState: state },
            advancedFilters: buildFilterItems(state, [field], undefined, true),
        },
    }
}

test("pairs and lists survive views and variant switches", () => {
    expect(filterValuesSchema.parse(values)).toEqual(values)
    expect(
        listViewConfigSchema.parse({ filters: values, columns: [], sortColumn: null, sortDir: "asc" }).filters,
    ).toEqual(values)
    const byType: FilterValues = { settlementDoc_type: { operator: "eq", value: "B" } }
    const delayed = restoreTypedFilters({ settlement_doc_type: byType.settlementDoc_type }, [])
    expect(restoreTypedFilters(delayed, [field])).toEqual({ settlementDoc: byType.settlementDoc_type })
    for (const state of [values, byType, values]) {
        const { advancedState } = restoreVariantState(variant(state))
        expect(advancedState).toEqual(state)
        expect(restoreTypedFilters(advancedState, [field]).settlementDoc.value).toEqual(state === values ? a : "B")
    }
})

test("picker, type change, lists, emptiness and Alt+F", () => {
    const build = (entry: FilterValues[string]) => buildFilterItems({ settlementDoc: entry }, [field])
    expect(build({ operator: "eq", value: selectTypedFilter("A", ids.token) })).toEqual([
        { field: "settlement_doc", operator: "eq", value: a },
    ])
    expect(build({ operator: "eq", value: selectTypedFilter("B") })).toEqual([
        { field: "settlement_doc_type", operator: "eq", value: "B" },
    ])
    expect(build({ operator: "in", value: [a, b] })).toEqual([
        { field: "settlement_doc", operator: "in", value: [a, b] },
    ])
    for (const operator of ["null", "not_null"] as const)
        expect(build({ operator })).toEqual([{ field: "settlement_doc", operator }])
    expect(build({ operator: "eq" })).toEqual([])
    const [column] = mergeListColumns({ entityName: "Payment", fields: [{ name: field.key, type: "typed_ref" }] })
    expect(column.render?.({ settlementDoc: null })).toBe("—")
    expect(column.render?.({ settlementDoc: a })).toBe("Объект недоступен")
    expect(column.render?.({ settlementDoc: a, settlementDocDisplay: { name: "Счёт" } })).toBe("Счёт")
    const meta = resolveFilterFieldFromColumn(column, [field])!
    const value = extractFilterValue(
        { settlementDoc: a, settlementDocDisplay: { name: "Счёт" } },
        "settlementDocDisplay",
        meta,
    )
    expect(build({ operator: getDefaultOperator(meta.fieldType), value })).toEqual([
        { field: "settlement_doc", operator: "eq", value: a },
    ])
    expect(typedFilterLabel("Счёт")).toBe("объект типа «Счёт»")
})

test("report keeps the output alias and groups by pair", () => {
    const node = { key: field.key, label: field.label, type: "typed_ref", allowedRefTypes: options }
    const meta = reportMetadataSchema.parse({
        key: "journal",
        name: "Журнал",
        filters: [],
        columns: [node],
        availableFields: [{ ...node, name: field.key, kind: "dimension" }],
    })
    const fields = reportMetaToFilterFieldsMeta(meta)
    expect(fields[0]).toMatchObject(field)
    expect(buildFilterItems({ settlementDoc: values.settlementDoc }, fields, undefined, true)[0].field).toBe(
        "settlementDoc",
    )
    const rows = buildDisplayRows(
        [a, b, a].map(target => ({ target, targetDisplay: { name: "Счёт" } })),
        ["target"],
        [],
    )
    expect(rows.filter(row => row.kind === "group").map(row => [row.label, row.count])).toEqual([
        ["Счёт", 2],
        ["Счёт", 1],
    ])
})
