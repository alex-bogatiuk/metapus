/**
 * Shared IANA timezone helpers.
 *
 * Uses the native Temporal API when available and falls back to
 * Intl.DateTimeFormat for DST-safe conversion between UTC instants and
 * wall-clock calendar/time parts in an explicit IANA timezone.
 */

export interface ZonedDateParts {
  year: number
  month: number
  day: number
  hour: number
  minute: number
  second: number
}

interface TemporalZonedLike {
  year: number
  month: number
  day: number
  hour: number
  minute: number
  second: number
  epochMilliseconds: number
}

interface TemporalLike {
  Instant: {
    fromEpochMilliseconds(ms: number): {
      toZonedDateTimeISO(timeZone: string): TemporalZonedLike
    }
  }
  ZonedDateTime: {
    from(
      item: {
        year: number
        month: number
        day: number
        hour: number
        minute: number
        second: number
        timeZone: string
      },
      options?: { disambiguation?: "compatible" | "earlier" | "later" | "reject" },
    ): TemporalZonedLike
  }
}

function getTemporal(): TemporalLike | undefined {
  return (globalThis as { Temporal?: TemporalLike }).Temporal
}

export function validTimezone(timezone: string): boolean {
  try {
    new Intl.DateTimeFormat("en", { timeZone: timezone }).format()
    return !!timezone
  } catch {
    return false
  }
}

export function browserTimeZone(): string | undefined {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone || undefined
  } catch {
    return undefined
  }
}

/** What a clock in the timezone shows at the moment, as a local Date: for reckoning by hours and days, not a moment. */
export function wallClock(timezone: string | undefined, moment = new Date()): Date {
  if (!timezone || !validTimezone(timezone)) return moment
  const p = zonedParts(moment, timezone)
  return new Date(p.year, p.month - 1, p.day, p.hour, p.minute, p.second)
}

/** The IANA zones to choose from: UTC, the current one, then the browser's list. */
export function timezones(current: string): string[] {
  const zones =
    typeof Intl.supportedValuesOf === "function"
      ? Intl.supportedValuesOf("timeZone")
      : ["Europe/Moscow", "Europe/London", "America/New_York", "Asia/Dubai"]
  return [...new Set(["UTC", ...(validTimezone(current) ? [current] : []), ...zones])]
}

function intlZonedParts(date: Date, timeZone: string): ZonedDateParts {
  const parts = new Intl.DateTimeFormat("en-US", {
    timeZone,
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hourCycle: "h23",
  }).formatToParts(date)
  const get = (type: Intl.DateTimeFormatPartTypes) =>
    Number(parts.find((part) => part.type === type)?.value ?? "0")
  const rawHour = get("hour")
  return {
    year: get("year"),
    month: get("month"),
    day: get("day"),
    hour: rawHour === 24 ? 0 : rawHour,
    minute: get("minute"),
    second: get("second"),
  }
}

/** Extracts wall-clock date/time parts of an instant in an IANA timezone. */
export function zonedParts(date: Date, timeZone: string): ZonedDateParts {
  const temporal = getTemporal()
  if (temporal) {
    try {
      const zdt = temporal.Instant.fromEpochMilliseconds(date.getTime()).toZonedDateTimeISO(timeZone)
      return {
        year: zdt.year,
        month: zdt.month,
        day: zdt.day,
        hour: zdt.hour,
        minute: zdt.minute,
        second: zdt.second,
      }
    } catch {
      // Fall back to Intl below.
    }
  }
  return intlZonedParts(date, timeZone)
}

/**
 * Converts wall-clock parts in an IANA timezone to the exact UTC Date instant.
 * Handles positive/negative offsets and DST transitions deterministically.
 */
export function fromZonedParts(
  parts: { year: number; month: number; day: number; hour: number; minute: number; second?: number },
  timeZone: string,
): Date {
  const second = parts.second ?? 0
  const temporal = getTemporal()
  if (temporal) {
    try {
      const zdt = temporal.ZonedDateTime.from(
        {
          year: parts.year,
          month: parts.month,
          day: parts.day,
          hour: parts.hour,
          minute: parts.minute,
          second,
          timeZone,
        },
        { disambiguation: "compatible" },
      )
      return new Date(zdt.epochMilliseconds)
    } catch {
      // Fall back to Intl offset iteration below.
    }
  }

  const targetUtcMs = Date.UTC(parts.year, parts.month - 1, parts.day, parts.hour, parts.minute, second)
  let guess = targetUtcMs
  for (let i = 0; i < 3; i++) {
    const observed = intlZonedParts(new Date(guess), timeZone)
    const observedAsUtcMs = Date.UTC(
      observed.year,
      observed.month - 1,
      observed.day,
      observed.hour,
      observed.minute,
      observed.second,
    )
    const diff = targetUtcMs - observedAsUtcMs
    if (diff === 0) break
    guess += diff
  }
  return new Date(guess)
}

/** Formats a Date as dd.MM.yy HH:mm (or dd.MM.yyyy, HH:mm) in the given IANA timezone. */
export function formatDateTimeInZone(
  date: Date,
  timeZone?: string,
  options?: { shortYear?: boolean; separator?: string },
): string {
  const p =
    timeZone && validTimezone(timeZone)
      ? zonedParts(date, timeZone)
      : {
          year: date.getFullYear(),
          month: date.getMonth() + 1,
          day: date.getDate(),
          hour: date.getHours(),
          minute: date.getMinutes(),
          second: date.getSeconds(),
        }
  const dd = String(p.day).padStart(2, "0")
  const mm = String(p.month).padStart(2, "0")
  const yyyy = options?.shortYear ? String(p.year).slice(-2) : String(p.year).padStart(4, "0")
  const hh = String(p.hour).padStart(2, "0")
  const min = String(p.minute).padStart(2, "0")
  const sep = options?.separator ?? ", "
  return `${dd}.${mm}.${yyyy}${sep}${hh}:${min}`
}
