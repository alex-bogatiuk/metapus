/**
 * Filter utilities for building backend-compatible filter items
 * from the frontend sidebar widget state.
 *
 * Each filter entry carries an explicit operator (ComparisonOperator)
 * and a typed value, enabling per-field comparison type selection.
 */

import { isRelativePeriod, RELATIVE_PERIODS } from "@/lib/relative-period"
import type { AdvancedFilterItem, ComparisonOperator } from "@/types/common"
import type { FieldType, FilterFieldMeta } from "@/types/filter"
import type { FilterValue, FilterEntry, FilterValues } from "@/lib/schemas/filters"
export type { FilterValue, FilterEntry, FilterValues } from "@/lib/schemas/filters"

/**
 * Reserved FilterValues key used by the built-in period range picker.
 * Must match the constant exported from filter-sidebar.tsx.
 */
export const PERIOD_FILTER_KEY = "__period__"

/** The dates of a period filter; undefined for no period or one this version does not know. */
export function periodRange(value: FilterValue, now = new Date()): { from?: string; to?: string } | undefined {
    if (typeof value === "string") {
        if (!isRelativePeriod(value)) return undefined
        const [from, to] = RELATIVE_PERIODS[value].days(now)
        return { from: formatLocalYYYYMMDD(from), to: formatLocalYYYYMMDD(to) }
    }
    return value ? value as { from?: string; to?: string } : undefined
}

const PATH_SEPARATOR = " → "

/** The field's own name, without the references that lead to it. */
export function shortFieldLabel(field: FilterFieldMeta): string {
    return field.label.split(PATH_SEPARATOR).at(-1) ?? field.label
}

/** Index the fields and, as `parent.child`, the loaded fields behind their references. */
export function indexFilterFields(fields: FilterFieldMeta[]): Map<string, FilterFieldMeta> {
    const map = new Map<string, FilterFieldMeta>()
    const add = (items: FilterFieldMeta[], parent?: FilterFieldMeta) => {
        for (const item of items) {
            const field = parent ? { ...item, key: `${parent.key}.${item.key}`, label: parent.label + PATH_SEPARATOR + item.label } : item
            map.set(field.key, field)
            if (field.refFields) add(field.refFields, field)
        }
    }
    add(fields)
    return map
}

/** A nested reference whose fields are not loaded yet. */
export function isClosedReference(field: FilterFieldMeta): boolean {
    return !!field.hasRefFields && !field.refFields
}

/** Put the loaded fields behind the reference `path` of the tree. */
export function openReference(fields: FilterFieldMeta[], path: string, refFields: FilterFieldMeta[], prefix = ""): FilterFieldMeta[] {
    return fields.map((field) => {
        const key = prefix + field.key
        if (key === path) return { ...field, refFields }
        if (!field.refFields || !path.startsWith(`${key}.`)) return field
        return { ...field, refFields: openReference(field.refFields, path, refFields, `${key}.`) }
    })
}

/** The references to open before the filters saved under `keys` are known. */
export function closedReferences(fields: FilterFieldMeta[], keys: readonly string[]): string[] {
    const indexed = indexFilterFields(fields)
    const paths = new Set<string>()
    for (const key of keys) {
        const names = key.split(".")
        let closed = false
        for (let i = 1; i < names.length; i++) {
            const path = names.slice(0, i).join(".")
            const field = indexed.get(path)
            closed ||= !!field && isClosedReference(field)
            if (closed) paths.add(path)
        }
    }
    return [...paths]
}

// ── Key Mapping ─────────────────────────────────────────────────────────

/** Convert camelCase to snake_case: "counterpartyId" → "supplier_id" */
export function camelToSnake(key: string): string {
    return key.replace(/[A-Z]/g, (letter) => `_${letter.toLowerCase()}`)
}

/** Format JS Date to "YYYY-MM-DD" using LOCAL time to avoid timezone offset bugs */
export function formatLocalYYYYMMDD(d: Date): string {
    const year = d.getFullYear()
    const month = String(d.getMonth() + 1).padStart(2, "0")
    const day = String(d.getDate()).padStart(2, "0")
    return `${year}-${month}-${day}`
}

// ── Operator definitions per field type ─────────────────────────────────

export interface OperatorOption {
    value: ComparisonOperator
    label: string
}

const REF_OPERATORS: OperatorOption[] = [
    { value: "eq", label: "Равно" },
    { value: "neq", label: "Не равно" },
    { value: "in", label: "В списке" },
    { value: "nin", label: "Не в списке" },
    { value: "null", label: "Не заполнено" },
    { value: "not_null", label: "Заполнено" },
]

// A group holds its subgroups and their items; an empty reference is in none.
const GROUP_OPERATORS: OperatorOption[] = [
    { value: "in_hierarchy", label: "В группе" },
    { value: "nin_hierarchy", label: "Не в группе" },
]

const GROUPED_REF_OPERATORS = [...REF_OPERATORS.slice(0, 4), ...GROUP_OPERATORS, ...REF_OPERATORS.slice(4)]

const STRING_OPERATORS: OperatorOption[] = [
    { value: "contains", label: "Содержит" },
    { value: "ncontains", label: "Не содержит" },
    { value: "eq", label: "Равно" },
    { value: "neq", label: "Не равно" },
    { value: "null", label: "Не заполнено" },
    { value: "not_null", label: "Заполнено" },
]

const NUMBER_OPERATORS: OperatorOption[] = [
    { value: "eq", label: "Равно" },
    { value: "neq", label: "Не равно" },
    { value: "gt", label: "Больше" },
    { value: "gte", label: "Больше или равно" },
    { value: "lt", label: "Меньше" },
    { value: "lte", label: "Меньше или равно" },
    { value: "between", label: "В диапазоне" },
    { value: "null", label: "Не заполнено" },
    { value: "not_null", label: "Заполнено" },
]

const DATE_OPERATORS: OperatorOption[] = [
    { value: "eq", label: "Равно" },
    { value: "neq", label: "Не равно" },
    { value: "gt", label: "После" },
    { value: "gte", label: "Начиная с" },
    { value: "lt", label: "До" },
    { value: "lte", label: "По" },
    { value: "between", label: "В диапазоне" },
    { value: "null", label: "Не заполнено" },
    { value: "not_null", label: "Заполнено" },
]

const BOOLEAN_OPERATORS: OperatorOption[] = [
    { value: "eq", label: "Равно" },
]

const ENUM_OPERATORS: OperatorOption[] = [
    { value: "eq", label: "Равно" },
    { value: "neq", label: "Не равно" },
    { value: "in", label: "В списке" },
    { value: "nin", label: "Не в списке" },
    { value: "null", label: "Не заполнено" },
    { value: "not_null", label: "Заполнено" },
]

/** The operators a field is filtered by; a reference to a hierarchical catalog has those of a group too. */
export function getOperators(field: Pick<FilterFieldMeta, "fieldType" | "refHierarchy">): OperatorOption[] {
    switch (field.fieldType) {
        case "typed_ref": return REF_OPERATORS
        case "reference": return field.refHierarchy ? GROUPED_REF_OPERATORS : REF_OPERATORS
        case "string": return STRING_OPERATORS
        case "number": return NUMBER_OPERATORS
        case "money": return NUMBER_OPERATORS
        case "date": return DATE_OPERATORS
        case "boolean": return BOOLEAN_OPERATORS
        case "enum": return ENUM_OPERATORS
        default: return STRING_OPERATORS
    }
}

/** Get the default operator for a field type. */
export function getDefaultOperator(fieldType: FieldType): ComparisonOperator {
    switch (fieldType) {
        case "typed_ref":
        case "reference": return "eq"
        case "string": return "contains"
        case "number": return "eq"
        case "money": return "eq"
        case "date": return "eq"
        case "boolean": return "eq"
        case "enum": return "eq"
        default: return "contains"
    }
}

/** Operators that require no value input. */
export function isNullaryOperator(op: ComparisonOperator): boolean {
    return op === "null" || op === "not_null"
}

/** Operators that accept a list of values (multi-select). */
export function isListOperator(op: ComparisonOperator): boolean {
    return op === "in" || op === "nin"
}

/** Operators that accept a range of two values (from / to). */
export function isBetweenOperator(op: ComparisonOperator): boolean {
    return op === "between"
}

/** Operators that compare a reference with a group of its catalog. */
export function isGroupOperator(op: ComparisonOperator): boolean {
    return op === "in_hierarchy" || op === "nin_hierarchy"
}

/** Reset the value when the new operator cannot reuse the old one: its shape or, for a group, what is chosen. */
export function valueAfterOperatorChange(
    oldOp: ComparisonOperator,
    newOp: ComparisonOperator,
    currentValue: FilterValue,
): FilterValue {
    if (
        isNullaryOperator(newOp) ||
        isListOperator(newOp) !== isListOperator(oldOp) ||
        isNullaryOperator(oldOp) ||
        isGroupOperator(newOp) !== isGroupOperator(oldOp) ||
        isBetweenOperator(newOp) !== isBetweenOperator(oldOp)
    ) {
        if (isListOperator(newOp)) return []
        if (isBetweenOperator(newOp)) return { from: undefined, to: undefined }
        return undefined
    }
    return currentValue
}

// ── Filter Entry ────────────────────────────────────────────────────────

/**
 * A single filter entry carrying an explicit operator and typed value.
 * This is the unit stored in FilterValues.
 */

/**
 * All filter entries tracked by FilterSidebar.
 * Keyed by the filter field key (camelCase, e.g. "counterpartyId").
 */

/** Whether the entry narrows the list: it has a value or needs none. */
export function isEntryActive(entry: FilterEntry | undefined): boolean {
    if (!entry) return false
    if (isNullaryOperator(entry.operator)) return true
    const v = entry.value
    if (v === undefined || v === null || v === "") return false
    if (Array.isArray(v)) return v.length > 0
    if (typeof v === "object" && v !== null && ("from" in v || "to" in v)) {
        const r = v as { from?: string; to?: string }
        return !!(r.from || r.to)
    }
    if (typeof v === "object" && v !== null && "id" in v) {
        return !!(v as { id: string }).id
    }
    return true
}

export function hasConditions(values: FilterValues): boolean {
    return Object.values(values).some(isEntryActive)
}

/** Whether two sets of filters ask for the same records; a reference is compared by its id. */
export function sameConditions(a: FilterValues, b: FilterValues): boolean {
    return conditionsKey(a) === conditionsKey(b)
}

function conditionsKey(values: FilterValues): string {
    return JSON.stringify(Object.entries(values)
        .filter(([, entry]) => isEntryActive(entry))
        .sort(([x], [y]) => x.localeCompare(y))
        .map(([key, { operator, value }]) => [
            key, operator, isNullaryOperator(operator) ? null : Array.isArray(value) ? value.map(plainValue) : plainValue(value),
        ]))
}

function plainValue(value: FilterValue) {
    if (typeof value !== "object" || value === null || Array.isArray(value)) return value
    if ("id" in value) return value.id
    if ("refId" in value) return [value.refType, value.refId]
    return [value.from, value.to]
}

// ── Builder ─────────────────────────────────────────────────────────────

/**
 * Convert sidebar filter entries into AdvancedFilterItem[] ready for API.
 *
 * - camelCase keys are converted to snake_case
 * - Nullary operators (null/not_null) emit items without value
 * - List operators (in/nin) emit items with array values
 * - Empty / undefined entries are skipped
 * - The reserved __period__ key is mapped to periodField (e.g. "date")
 *
 * @param values      Current filter state from FilterSidebar.
 * @param _fieldsMeta Field metadata (reserved for future use).
 * @param periodField DB column name for the built-in period filter (e.g. "date").
 */
export function buildFilterItems(
    values: FilterValues,
    _fieldsMeta: FilterFieldMeta[],
    periodField?: string,
    report = false,
): AdvancedFilterItem[] {
    const items: AdvancedFilterItem[] = []
    const indexed = indexFilterFields(_fieldsMeta)

    for (const [key, entry] of Object.entries(restoreTypedFilters(values, _fieldsMeta))) {
        if (!entry) continue
        const { operator } = entry
        const value = key === PERIOD_FILTER_KEY ? periodRange(entry.value) : entry.value

        // Map the reserved period key to the actual DB column
        const dbField = key === PERIOD_FILTER_KEY
            ? (periodField ?? "date")
            : report ? key : camelToSnake(key)

        // Look up the field type from metadata
        let fieldType: string | undefined
        if (key === PERIOD_FILTER_KEY) {
            fieldType = "date"
        } else {
            fieldType = indexed.get(key)?.fieldType
        }

        // Nullary operators — no value required
        if (isNullaryOperator(operator)) {
            items.push(fieldType === "typed_ref" ? { field: dbField, operator } : { field: dbField, fieldType, operator })
            continue
        }

        // Skip empty values
        if (value === undefined || value === null || value === "") continue

        if (fieldType === "typed_ref") {
            if (Array.isArray(value) && !value.length) continue
            const byType = typeof value === "string" || (Array.isArray(value) && typeof value[0] === "string")
            items.push({ field: byType ? dbField + "_type" : dbField, operator, value })
            continue
        }

        if (isBetweenOperator(operator)) {
            const range = value as { from?: string | number; to?: string | number }
            if (range.from !== undefined && range.from !== null && range.from !== "") {
                items.push({ field: dbField, fieldType, operator: "gte", value: range.from })
            }
            if (range.to !== undefined && range.to !== null && range.to !== "") {
                items.push({ field: dbField, fieldType, operator: "lte", value: range.to })
            }
            continue
        }

        // List operators — value must be a non-empty array
        if (isListOperator(operator)) {
            if (Array.isArray(value) && value.length > 0) {
                // Extract IDs if value contains {id, name} objects (ReferenceOption[])
                const ids = value.map(v =>
                    typeof v === "object" && v !== null && "id" in v
                        ? (v as { id: string }).id
                        : v
                )
                items.push({ field: dbField, fieldType, operator, value: ids })
            }
            continue
        }

        // Boolean: convert string "true"/"false" to actual boolean
        if (typeof value === "string" && (value === "true" || value === "false")) {
            items.push({ field: dbField, fieldType, operator, value: value === "true" })
            continue
        }
        if (typeof value === "boolean") {
            items.push({ field: dbField, fieldType, operator, value })
            continue
        }

        // Reference single-select: value is { id, name } — extract id
        if (typeof value === "object" && value !== null && "id" in value && "name" in value) {
            const id = (value as { id: string }).id
            if (id) {
                items.push({ field: dbField, fieldType, operator, value: id })
            }
            continue
        }

        // Date period range: value is { from?, to? } — emit two filter items
        if (typeof value === "object" && value !== null && ("from" in value || "to" in value)) {
            const range = value as { from?: string; to?: string }
            if (range.from) {
                items.push({ field: dbField, fieldType, operator: "gte", value: range.from })
            }
            if (range.to) {
                items.push({ field: dbField, fieldType, operator: "lte", value: range.to })
            }
            continue
        }

        // Scalar values (string, number)
        if (typeof value === "string" && value.trim()) {
            items.push({ field: dbField, fieldType, operator, value: value.trim() })
        } else if (typeof value === "number") {
            items.push({ field: dbField, fieldType, operator, value })
        }
    }

    return items
}


// The picker stores a type name or a pair under the same logical field.
export function restoreTypedFilters(values: FilterValues, fields: FilterFieldMeta[]): FilterValues {
    let next = values
    for (const field of fields) {
        if (field.fieldType !== "typed_ref" || next[field.key]) continue
        const synthetic = [field.key, camelToSnake(field.key)]
            .map(key => key + "_type")
            .find(key => next[key] && !fields.some(other => other.key === key))
        if (!synthetic) continue
        if (next === values) next = { ...values }
        next[field.key] = next[synthetic]
        delete next[synthetic]
    }
    return next
}

export function typedFilterLabel(label: string, presentation?: string) {
    return presentation || "объект типа «" + label + "»"
}

export function selectTypedFilter(refType: string, refId?: string) {
    return refId ? { refType, refId } : refType
}
