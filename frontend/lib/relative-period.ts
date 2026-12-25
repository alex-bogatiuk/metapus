import {
  endOfMonth, endOfQuarter, endOfWeek, endOfYear, startOfMonth, startOfQuarter, startOfWeek, startOfYear, subMonths,
} from "date-fns"

/** Periods told by their meaning, not by their dates: the dates are those of the day they are read. */
export const RELATIVE_PERIODS = {
  today: { label: "Сегодня", days: (now: Date) => [now, now] },
  current_week: { label: "Эта неделя", days: (now: Date) => [startOfWeek(now, { weekStartsOn: 1 }), endOfWeek(now, { weekStartsOn: 1 })] },
  current_month: { label: "Этот месяц", days: (now: Date) => [startOfMonth(now), endOfMonth(now)] },
  last_month: { label: "Прошлый месяц", days: (now: Date) => [startOfMonth(subMonths(now, 1)), endOfMonth(subMonths(now, 1))] },
  current_quarter: { label: "Этот квартал", days: (now: Date) => [startOfQuarter(now), endOfQuarter(now)] },
  current_year: { label: "Этот год", days: (now: Date) => [startOfYear(now), endOfYear(now)] },
} satisfies Record<string, { label: string; days: (now: Date) => [Date, Date] }>

export type RelativePeriod = keyof typeof RELATIVE_PERIODS

export const relativePeriods = Object.keys(RELATIVE_PERIODS).filter(isRelativePeriod)

export function isRelativePeriod(value: string): value is RelativePeriod {
  return Object.hasOwn(RELATIVE_PERIODS, value)
}
