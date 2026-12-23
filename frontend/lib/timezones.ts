export function validTimezone(timezone: string): boolean {
  try { new Intl.DateTimeFormat("en", { timeZone: timezone }).format(); return !!timezone }
  catch { return false }
}

/** What a clock in the timezone shows at the moment, as a local Date: for reckoning by hours and days, not a moment. */
export function wallClock(timezone: string | undefined, moment = new Date()): Date {
  return timezone && validTimezone(timezone) ? new Date(moment.toLocaleString("sv-SE", { timeZone: timezone }).replace(" ", "T")) : moment
}

/** The IANA zones to choose from: UTC, the current one, then the browser's list. */
export function timezones(current: string): string[] {
  const zones = typeof Intl.supportedValuesOf === "function" ? Intl.supportedValuesOf("timeZone") : ["Europe/Moscow", "Europe/London", "America/New_York", "Asia/Dubai"]
  return [...new Set(["UTC", ...(validTimezone(current) ? [current] : []), ...zones])]
}
