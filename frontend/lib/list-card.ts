/**
 * A list row as a card on a phone, made of the columns the list shows: the same
 * «Настройка списка» decides what a row says on a computer and on a phone.
 */

import { isValidElement, type ReactNode } from "react"
import type { Column } from "@/components/shared/data-table"
import type { JsonObject } from "@/lib/json-value"
import { getFieldValue } from "@/lib/metadata-columns"
import { getStatusColorClass } from "@/lib/status-colors"

/** Which columns take the special places of a card. The others follow in their order. */
export interface ListCardHints<T> {
    /** Columns that may name the row, the best first: the first one with a value does. */
    title?: readonly string[]
    /** Columns the second line starts with; a date among them needs no label. */
    lead?: readonly string[]
    /** Column shown as the coloured label. */
    badge?: string
    /** The status column: it colours the badge, or is the badge itself. */
    status?: string
    statusLabel?: (item: T) => string
}

export interface ListCardField {
    key: string
    content: ReactNode
    /** Said before the value, which alone would not tell what it is. */
    label?: string
}

export interface ListCard {
    title: ListCardField | null
    amount: ListCardField | null
    /** Without a className the content brings its own look. */
    badge: (ListCardField & { className?: string }) | null
    details: ListCardField[]
}

const DEFAULT_TITLE = ["name"]
const DEFAULT_LEAD = ["number", "date", "period"]

const partnerTypes = new Set(["counterparty"])

/** Adds the catalogs a configuration keeps its counterparties in: they name documents on a phone. */
export function registerPartnerTypes(types: readonly string[]): void {
    for (const type of types) partnerTypes.add(type)
}

export function isPartnerType(referenceType: string | undefined): boolean {
    return referenceType !== undefined && partnerTypes.has(referenceType)
}

/**
 * The columns a document's card starts with: those of the table and what a
 * document is told by, its counterparty, amount and status, when the table
 * shows none of the kind. They hold until the person chooses the columns.
 */
export function withCardKeys(
    keys: readonly string[],
    columns: readonly { key: string; type?: string }[],
    partnerKeys: readonly string[],
    statusKey: string | undefined,
): string[] {
    const wanted: ((column: { key: string; type?: string }) => boolean)[] = [
        ({ key }) => partnerKeys.includes(key),
        ({ type }) => type === "money",
        ({ key }) => key === statusKey,
    ]
    return wanted.reduce((shown, fits) => {
        const found = columns.filter(fits)
        return found.length === 0 || found.some(({ key }) => shown.includes(key)) ? shown : [...shown, found[0].key]
    }, [...keys])
}

/** The text a rendered cell consists of; null when a component draws it in its own way. */
export function nodeText(node: ReactNode): string | null {
    if (node === null || node === undefined || typeof node === "boolean") return ""
    if (typeof node === "string" || typeof node === "number" || typeof node === "bigint") return String(node)
    if (Array.isArray(node)) {
        const parts = node.map(nodeText)
        return parts.includes(null) ? null : parts.join("")
    }
    if (!isValidElement<{ children?: ReactNode }>(node)) return null
    const { children } = node.props
    if (children === undefined) return typeof node.type === "string" ? "" : null
    return typeof children === "function" ? null : nodeText(children)
}

const EMPTY = new Set(["", "—"])

/** What a card shows for the column, null when there is nothing to show. */
function cellContent<T extends { id: string }>(item: T, column: Column<T>): ReactNode {
    const value = getFieldValue(item as JsonObject, column.key)
    if (column.kind === "boolean") return value ? column.label : null
    const node = column.render ? column.render(item) : String(value ?? "")
    const text = nodeText(node)
    if (text === null) return node
    return EMPTY.has(text.trim()) ? null : text.trim()
}

export function listCard<T extends { id: string }>(
    item: T,
    columns: readonly Column<T>[],
    hints: ListCardHints<T> = {},
): ListCard {
    const titles = hints.title ?? DEFAULT_TITLE
    const lead = hints.lead ?? DEFAULT_LEAD
    const content = new Map<string, ReactNode>()
    for (const column of columns) {
        const node = cellContent(item, column)
        if (node !== null) content.set(column.key, node)
    }
    const filled = columns.filter((column) => content.has(column.key))
    const names = (column: Column<T>) => column.kind === "string" || column.kind === "reference" || (!column.kind && column.align !== "right")
    const title = titles.find((key) => content.has(key))
        ?? (filled.find((column) => names(column) && !lead.includes(column.key) && column.key !== hints.badge && column.key !== hints.status) ?? filled[0])?.key
    const amount = filled.find((column) => column.kind === "money" && column.key !== title)?.key
    const badge = [hints.badge, hints.status].find((key) => key !== undefined && key !== title && content.has(key))

    const field = (column: Column<T>): ListCardField => {
        const named = column.kind === "boolean"
            || (names(column) && !(titles.includes(column.key) && !lead.includes(column.key)))
            || lead.includes(column.key)
        return { key: column.key, content: content.get(column.key), label: named ? undefined : column.label }
    }
    const plain = (key: string | undefined): ListCardField | null =>
        key === undefined ? null : { key, content: content.get(key) }

    const taken = new Set([title, amount, badge])
    // The colour of the badge already tells the status it belongs to.
    if (badge !== undefined && badge !== hints.status) taken.add(hints.status)
    const rest = filled.filter((column) => !taken.has(column.key))
    const place = (column: Column<T>) => lead.includes(column.key) ? lead.indexOf(column.key) : lead.length
    rest.sort((a, b) => place(a) - place(b))

    const badgeField = plain(badge)
    const badgeText = nodeText(badgeField?.content)
    return {
        title: plain(title),
        amount: plain(amount),
        badge: badgeField && {
            ...badgeField,
            className: badgeText === null
                ? undefined
                : getStatusColorClass(badge === hints.status ? badgeText : hints.statusLabel?.(item) ?? badgeText),
        },
        details: rest.map(field),
    }
}
