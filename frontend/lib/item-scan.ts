import { apiFetch } from "@/lib/api"
import type { JsonObject, JsonValue } from "@/lib/json-value"
import { MoneyDecimal } from "@/lib/money"
import { resolveEntityFromEndpoint, withReferenceListParams } from "@/lib/reference-utils"
import type { MetadataField } from "@/lib/schemas/metadata"
import type { PickTarget } from "@/lib/pick-lines"
import { ROW_KEY, isEditableColumn, newRowKey, referenceDisplayKey, rowKey } from "@/lib/table-part-rows"
import type { CursorListResponse } from "@/types/common"
import type { ScanCell, ScanResponse } from "@/types/generated/http-contracts"

/** An item a scanned code may mean and how many of it one scan adds. */
export interface ScannedItem {
    id: string
    name: string
    code?: string
    /** A canonical decimal in the item's unit. */
    quantity: string
    /** What the code is on, such as «Коробка». */
    note: string
    /** Values for other columns of the line. */
    cells: ScanCell[]
}

/** Item fields a scanned code is matched against in a catalog without GET /scan, the most specific first. */
const SCAN_FIELDS = ["barcode", "ean", "gtin", "code", "sku", "article", "vendorCode"]

/** Every item of the catalog the code may mean. The user chooses when there are several. */
export async function findScanned(endpoint: string, code: string): Promise<ScannedItem[]> {
    if (resolveEntityFromEndpoint(endpoint)?.entity.scan) {
        const path = `${endpoint}/scan`
        const answer = await apiFetch<ScanResponse>(`${path}?code=${encodeURIComponent(code)}`)
        return answer.items.map((item) => ({ ...item, code: item.code || undefined, name: item.name || item.code || code, quantity: String(item.quantity) }))
    }
    const wanted = code.trim().toLowerCase()
    const { items } = await apiFetch<CursorListResponse<JsonObject & { id: string }>>(withReferenceListParams(endpoint, { search: code, limit: 10 }))
    const ranked = (items ?? []).filter((item) => item.isFolder !== true)
        .map((item) => ({ item, rank: SCAN_FIELDS.findIndex((field) => {
            const value = item[field]
            return typeof value === "string" && value.trim().toLowerCase() === wanted
        }) }))
        .filter(({ rank }) => rank !== -1)
    const best = Math.min(...ranked.map(({ rank }) => rank))
    return ranked.filter(({ rank }) => rank === best).map(({ item }) => ({
        id: item.id, name: String(item.name ?? item.code ?? code), code: typeof item.code === "string" ? item.code : undefined, quantity: "1", note: "", cells: [],
    }))
}

const NUMERIC = new Set(["integer", "number", "decimal"])
const blank = (value: JsonValue | undefined) => value === undefined || value === null || value === ""
const decimal = (value: JsonValue | undefined) => new MoneyDecimal(typeof value === "number" || (typeof value === "string" && value !== "") ? value : 0)

/**
 * Adds a scanned item to the part. It joins the line that holds the same item
 * in the same package; otherwise a new line goes to the end. Where the part
 * has no columns for the package, or the user may not fill them, only the
 * quantity in the item's unit is added.
 */
export function addScanned(rows: readonly JsonObject[], item: ScannedItem, target: PickTarget, columns: readonly MetadataField[], writable: readonly string[] | null, defaults: JsonObject = {}): { rows: JsonObject[]; touched: string } {
    const known = item.cells.map((cell) => ({ cell, column: columns.find(({ name }) => name === cell.column) }))
    const fits = known.every(({ column }) => column && (column.from || isEditableColumn(column, writable, false)))
    const cells = fits ? known.map(({ cell, column }) => ({ cell, column: column! })) : []
    // A number the user may type counts scans; a reference and its shown field tell lines apart.
    const counts = cells.filter(({ column }) => NUMERIC.has(column.type) && !column.from)
    const belonging = columns.filter((column) => column.type === "reference" && column.ownerField === target.item.name)
    const same = (row: JsonObject) => row[target.item.name] === item.id
        && belonging.every(({ name }) => {
            const wanted = cells.find(({ cell }) => cell.column === name)?.cell.value
            return wanted === undefined ? blank(row[name]) : row[name] === wanted
        })
        // A line keeps the ratio its package had, so a new ratio starts a new line.
        && cells.every(({ cell, column }) => !column.from || decimal(row[column.name]).equals(cell.value))
    const { quantity } = target
    const scanned = quantity?.type === "integer" ? new MoneyDecimal(item.quantity).ceil() : new MoneyDecimal(item.quantity)
    const plus = (row: JsonObject, name: string, value: InstanceType<typeof MoneyDecimal>) => {
        const total = decimal(row[name]).plus(value)
        return { ...row, [name]: typeof row[name] === "string" ? total.toFixed() : total.toNumber() }
    }
    const count = (row: JsonObject) => counts.reduce((line, { cell }) => plus(line, cell.column, new MoneyDecimal(cell.value)),
        quantity ? plus(row, quantity.name, scanned) : row)

    const index = quantity ? rows.findIndex(same) : -1
    if (index !== -1) {
        const next = [...rows]
        next[index] = count(next[index])
        return { rows: next, touched: rowKey(next[index], index) }
    }
    const reference = (name: string, id: string, shown: JsonObject): JsonObject => {
        const display = referenceDisplayKey(name)
        return { [name]: id, ...(display ? { [display]: { id, ...shown } } : {}) }
    }
    const line: JsonObject = { ...defaults, [ROW_KEY]: newRowKey(), ...reference(target.item.name, item.id, item.code ? { name: item.name, code: item.code } : { name: item.name }) }
    // A default quantity is not a scan.
    for (const name of [quantity?.name, ...counts.map(({ cell }) => cell.column)]) if (name) delete line[name]
    for (const { cell, column } of cells) {
        if (column.type === "reference") Object.assign(line, reference(cell.column, cell.value, { name: cell.name }))
        else if (column.from) line[cell.column] = column.type === "decimal" ? cell.value : Number(cell.value)
    }
    const added = count(line)
    return { rows: [...rows, added], touched: rowKey(added, rows.length) }
}
