export function validTimezone(timezone: string): boolean {
  try { new Intl.DateTimeFormat("en", { timeZone: timezone }).format(); return !!timezone }
  catch { return false }
}

/** The IANA zones to choose from: UTC, the current one, then the browser's list. */
export function timezones(current: string): string[] {
  const zones = typeof Intl.supportedValuesOf === "function" ? Intl.supportedValuesOf("timeZone") : ["Europe/Moscow", "Europe/London", "America/New_York", "Asia/Dubai"]
  return [...new Set(["UTC", ...(validTimezone(current) ? [current] : []), ...zones])]
}
