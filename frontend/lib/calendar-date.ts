import { format, isValid, parseISO } from "date-fns"

/**
 * Dates on the wire: a calendar day is "2026-12-31" and names the same day
 * everywhere; a moment is an ISO timestamp with an offset. `new Date("2026-12-31")`
 * reads a day as midnight in UTC, the day before in the Americas, so dates from
 * the API are read here.
 */

/** A day as its local midnight, a timestamp as its moment; undefined when it is neither. */
export function parseWireDate(text: string): Date | undefined {
    const date = parseISO(text)
    return isValid(date) ? date : undefined
}

/** The local calendar day of a date as YYYY-MM-DD. */
export function calendarDay(date: Date): string {
    return format(date, "yyyy-MM-dd")
}
