import { endOfMonth, format, startOfMonth } from "date-fns"
import type { JsonValue } from "@/lib/json-value"

/** The parameters every report over a period names its first and last day by. */
export const PERIOD_FROM = "from_date"
export const PERIOD_TO = "to_date"

interface PeriodFilter {
    key: string
    type: string
}

/** Whether a report is formed for a period: a first and a last day. */
export function hasReportPeriod(filters: readonly PeriodFilter[]): boolean {
    return [PERIOD_FROM, PERIOD_TO].every((key) => filters.some((filter) => filter.key === key && filter.type === "date"))
}

function currentMonth(now: Date) {
    return { [PERIOD_FROM]: format(startOfMonth(now), "yyyy-MM-dd"), [PERIOD_TO]: format(endOfMonth(now), "yyyy-MM-dd") }
}

/** Whether the report's period is exactly the month of `now`. */
export function isCurrentMonth(values: Record<string, JsonValue | undefined>, filters: readonly PeriodFilter[], now = new Date()): boolean {
    const month = currentMonth(now)
    return hasReportPeriod(filters) && values[PERIOD_FROM] === month[PERIOD_FROM] && values[PERIOD_TO] === month[PERIOD_TO]
}

/** The saved values of a variant that always opens on the current month: its dates are this month's. */
export function onCurrentMonth<T extends Record<string, JsonValue | undefined>>(values: T, now = new Date()): T {
    return { ...values, ...currentMonth(now) }
}

/**
 * Starts a report on a period with the current month. A period given in part
 * stays as it is: an open end means "all time" on that side.
 */
export function withCurrentMonth<T extends Record<string, JsonValue | undefined>>(values: T, filters: readonly PeriodFilter[], now = new Date()): T {
    if (!hasReportPeriod(filters) || PERIOD_FROM in values || PERIOD_TO in values) return values
    return onCurrentMonth(values, now)
}
