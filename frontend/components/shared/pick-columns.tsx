import React from "react"
import { Button } from "@/components/ui/button"
import type { DocumentCurrency } from "@/hooks/useDocumentCurrency"
import type { usePickColumns } from "@/hooks/usePickColumns"
import { moneyText } from "@/lib/grid-paste"
import type { JsonObject } from "@/lib/json-value"
import type { MetadataField } from "@/lib/metadata-columns"
import { formatSummaryNumber } from "@/lib/selection-summary"
import { cn } from "@/lib/utils"

// The document's own columns beside the items (usePickColumns): the free
// stock, the price. «Каталог» of the form and the «Подбор» window show the same.

type PickedColumns = ReturnType<typeof usePickColumns>

interface PickCellsProps {
    picked: PickedColumns
    currency: DocumentCurrency | null
}

/**
 * The catalog's column they follow: the name, so that a narrow list shows what
 * decides the pick before it scrolls.
 */
export function pickColumnsAfter(columns: readonly { key: string }[]): string | undefined {
    return columns.some((column) => column.key === "name") ? "name" : columns.at(-1)?.key
}

/** "—" is known to be empty, "" is not known yet. */
function cellText(row: JsonObject | undefined, column: MetadataField, currency: DocumentCurrency | null): string {
    if (!row) return ""
    const value = row[column.name]
    if (value === undefined || value === null) return "—"
    if (column.type !== "money") return typeof value === "number" ? formatSummaryNumber(String(value)) : String(value)
    // Without the currency's scale the amount is not known yet.
    return currency ? formatSummaryNumber(moneyText(value, currency.scale).replace(",", ".")) : ""
}

export function PickColumnHeads({ picked, currency }: PickCellsProps) {
    return picked.columns.map((column) => (
        <th key={column.name} className={cn("truncate px-3 py-1.5 text-right font-medium", column.type === "money" ? "w-28" : "w-24")}>
            {column.label ?? column.name}
            {column.type === "money" && currency?.code && <span className="ml-1 font-normal text-muted-foreground/70">{currency.code}</span>}
        </th>
    ))
}

export function PickColumnCells({ picked, currency, itemId }: PickCellsProps & { itemId: string }) {
    const row = picked.rowOf(itemId)
    return picked.columns.map((column) => (
        <td key={column.name} data-pick={column.name} className="truncate px-3 py-1.5 text-right tabular-nums">
            {cellText(row, column, currency)}
        </td>
    ))
}

/** What to fill in to see the values, or that they did not load. */
export function PickColumnsNote({ picked }: { picked: PickedColumns }) {
    if (!picked.failed && !picked.notes.length) return null
    return (
        <div role="status" className="flex flex-wrap items-center gap-x-3 border-b px-3 py-1.5 text-xs text-muted-foreground">
            {picked.failed ? (
                <>
                    <span>Не удалось загрузить: {picked.columns.map((column) => `«${column.label ?? column.name}»`).join(", ")}</span>
                    {/* The search keeps the focus. */}
                    <Button type="button" variant="link" size="sm" className="h-auto p-0 text-xs"
                        onMouseDown={(event) => event.preventDefault()} onClick={picked.retry}>Повторить</Button>
                </>
            ) : picked.notes.map((note) => <span key={note}>{note}</span>)}
        </div>
    )
}
