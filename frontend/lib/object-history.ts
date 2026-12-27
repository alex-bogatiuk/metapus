import { format, isSameYear, parseISO } from "date-fns"
import { ru } from "date-fns/locale"
import { fmtDate, fmtRawAmount } from "@/lib/format"
import { plural } from "@/lib/marked-objects"
import type * as Contract from "@/types/generated/http-contracts"

type Value = Contract.ObjectHistoryValue
type Change = Contract.ObjectHistoryChange
type Line = Contract.ObjectHistoryLine

const numbers = new Intl.NumberFormat("ru-RU", { maximumFractionDigits: 20 })

/** A value of the history by the person's settings: the server gives names and labels ready. */
export function historyValueText(value: Value): string {
    switch (value.kind) {
        case "money":
            return fmtRawAmount(value.text, value.decimalPlaces)
        case "number":
            return numbers.format(value.text as Intl.StringNumericLiteral)
        case "date":
            return fmtDate(value.text)
        case "datetime":
            return `${fmtDate(value.text)} ${format(parseISO(value.text), "HH:mm")}`
        default:
            return value.text
    }
}

/** «25 декабря», with the year when it is not the current one. */
export function historyDay(at: string): string {
    const date = parseISO(at)
    return format(date, isSameYear(date, new Date()) ? "d MMMM" : "d MMMM yyyy", { locale: ru })
}

export function historyTime(at: string): string {
    return format(parseISO(at), "HH:mm")
}

/** «Ставка НДС» goes on a sentence as «ставка НДС», «НДС» stays as it is. */
function inSentence(label: string): string {
    return /^\p{Lu}\p{Lu}/u.test(label) ? label : label.charAt(0).toLowerCase() + label.slice(1)
}

function valuesText({ hidden, old, new: now }: Change): string {
    if (hidden) return "значение изменено"
    if (!old || !now) return [old, now].map((value) => (value ? historyValueText(value) : "")).join("")
    return `${historyValueText(old)} → ${historyValueText(now)}`
}

const changeText = (change: Change): string => `${change.label}: ${valuesText(change)}`

function lineText(line: Line): string | undefined {
    const place = line.title ? `: ${line.title}` : ` № ${line.no}`
    if (line.kind === "added") return `Добавлена строка${place}`
    if (line.kind === "removed") return `Удалена строка${place}`
    // What the new object brought along, its price among it, is in the table.
    if (line.was) return `Замена: ${historyValueText(line.was)} → ${line.title || `строка № ${line.no}`}`
    return undefined
}

function lineValuesText(line: Line, derived: boolean): string | undefined {
    const changes = line.changes.filter((change) => change.derived === derived)
    if (changes.length === 0) return undefined
    return `${line.title || `Строка № ${line.no}`}: ${changes.map((change) => `${inSentence(change.label)} ${valuesText(change)}`).join(", ")}`
}

const isText = (text: string | undefined): text is string => text !== undefined

/**
 * What a write did, a phrase for each field and line. The list shows the first
 * ones, so lines that came, went or were replaced go before edited values.
 * Amounts that only follow from the others come up when there is nothing else.
 */
export function historyPhrases(record: Contract.ObjectHistoryRecord): string[] {
    const lines = record.parts.flatMap((part) => part.lines)
    const edited = lines.filter((line) => lineText(line) === undefined)
    const omitted = record.parts.reduce((sum, part) => sum + part.omitted, 0)
    const phrases = [
        ...lines.map(lineText),
        ...record.fields.map(changeText),
        ...edited.map((line) => lineValuesText(line, false)),
        ...(omitted > 0 ? [`Ещё ${omitted} ${plural(omitted, "строка изменена", "строки изменены", "строк изменено")}`] : []),
    ].filter(isText)
    if (phrases.length > 0) return phrases
    const derived = edited.map((line) => lineValuesText(line, true)).filter(isText)
    return derived.length > 0 ? derived : record.totals.map(changeText)
}
