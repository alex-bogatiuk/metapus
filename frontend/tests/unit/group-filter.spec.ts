import { expect, test } from "@playwright/test"
import { buildFilterItems, getOperators, valueAfterOperatorChange } from "../../lib/filter-utils"
import { reportMetaToFilterFieldsMeta } from "../../lib/report-filter-adapter"
import { reportMetadataSchema } from "../../lib/schemas/report-metadata"
import type { FilterFieldMeta } from "../../types/filter"

const refHierarchy = { type: "groups_and_items", folderParentOnly: true }
const customer: FilterFieldMeta = { key: "customerId", label: "Покупатель", fieldType: "reference", refEndpoint: "/catalog/counterparties", refHierarchy }

test("only a reference to a hierarchical catalog is filtered by a group", () => {
    const labels = (field: Pick<FilterFieldMeta, "fieldType" | "refHierarchy">) => getOperators(field).map(({ label }) => label)
    const plain = labels({ fieldType: "reference" })
    expect(plain).toEqual(["Равно", "Не равно", "В списке", "Не в списке", "Не заполнено", "Заполнено"])
    expect(labels(customer)).toEqual([...plain.slice(0, 4), "В группе", "Не в группе", ...plain.slice(4)])
    expect(labels({ fieldType: "typed_ref" })).toEqual(plain)
})

test("a chosen group stays between the conditions of a group and leaves with them", () => {
    const group = { id: "g", name: "Дилеры" }
    expect(valueAfterOperatorChange("in_hierarchy", "nin_hierarchy", group)).toEqual(group)
    expect(valueAfterOperatorChange("eq", "in_hierarchy", group)).toBeUndefined()
    expect(valueAfterOperatorChange("in_hierarchy", "eq", group)).toBeUndefined()
    expect(valueAfterOperatorChange("in", "in_hierarchy", [group])).toBeUndefined()
    expect(valueAfterOperatorChange("in_hierarchy", "in", group)).toEqual([])
    expect(buildFilterItems({ customerId: { operator: "in_hierarchy", value: group } }, [customer])).toEqual([
        { field: "customer_id", fieldType: "reference", operator: "in_hierarchy", value: "g" },
    ])
})

test("a report offers a group for its references at any depth", () => {
    const ref = { type: "ref", kind: "attribute", refCategory: "catalog", refPresentation: "name" }
    const [order] = reportMetaToFilterFieldsMeta(reportMetadataSchema.parse({
        key: "r", name: "Отчёт", filters: [], columns: [], availableFields: [{
            ...ref, key: "contract_id", name: "contract_id", label: "Договор", refRoute: "contracts",
            children: [{ ...ref, key: "contract_id.counterpartyId", name: "counterpartyId", label: "Контрагент", refRoute: "counterparties", refHierarchy }],
        }],
    }))
    expect(order.refHierarchy).toBeUndefined()
    expect(order.refFields?.[0]).toMatchObject({ key: "counterpartyId", refEndpoint: "/catalog/counterparties", refHierarchy })
})
