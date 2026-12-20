import { z } from "zod"
import Decimal from "decimal.js"

const MIN_INT64 = -9223372036854775808n
const MAX_INT64 = 9223372036854775807n
const canonicalInteger = /^(?:0|-[1-9]\d*|[1-9]\d*)$/

/** HTTP amounts are canonical, checked int64 strings, never JavaScript numbers. */
export const minorUnitsSchema = z.string().max(20).regex(canonicalInteger).refine(
  value => canonicalInteger.test(value) && value.length <= 20 && BigInt(value) >= MIN_INT64 && BigInt(value) <= MAX_INT64,
  "Сумма выходит за допустимый диапазон",
).brand<"MinorUnits">()
export type MinorUnits = z.infer<typeof minorUnitsSchema>
/** Separate contract for non-negative raw asset amounts (NUMERIC, not BIGINT). */
export const rawUnitsSchema = z.string().regex(/^(?:0|[1-9]\d*)$/).brand<"RawUnits">()
export type RawUnits = z.infer<typeof rawUnitsSchema>

export function minorUnits(value: string | bigint): MinorUnits {
  const result = minorUnitsSchema.safeParse(typeof value === "bigint" ? value.toString() : value)
  if (!result.success) throw new Error("Сумма должна быть целым числом минимальных единиц в диапазоне int64")
  return result.data
}

export function checkCurrencyScale(scale: number): void {
  if (!Number.isInteger(scale) || scale < 0 || scale > 18) throw new Error("Недопустимая точность валюты")
}

/** Exact conversion for user input. Extra fractional digits are rejected, never rounded. */
export function majorToMinor(text: string, scale: number): MinorUnits {
  checkCurrencyScale(scale)
  const normalized = text.trim().replace(",", ".")
  const match = /^(-?)(\d+)(?:\.(\d+))?$/.exec(normalized)
  if (!match || normalized.length > 64) throw new Error("Введите сумму в десятичной записи")
  const fraction = match[3] ?? ""
  if (fraction.length > scale) throw new Error(`Допустимо знаков после запятой: ${scale}`)
  const raw = BigInt(match[2] + fraction.padEnd(scale, "0"))
  return minorUnits(match[1] ? -raw : raw)
}

/** Decimal string for forms and exports. Integer arithmetic also supports MinInt64. */
export function minorToMajor(value: MinorUnits, scale: number): string {
  return rawMinorToMajor(value, scale)
}

/** Unbounded raw integer variant for raw asset amounts and sums of multiple valid int64 values. */
export function rawMinorToMajor(value: string, scale: number): string {
  checkCurrencyScale(scale)
  if (!canonicalInteger.test(value)) throw new Error("Некорректная сумма")
  const negative = value.startsWith("-")
  const digits = (negative ? value.slice(1) : value).padStart(scale + 1, "0")
  const major = scale === 0 ? digits : `${digits.slice(0, -scale)}.${digits.slice(-scale)}`
  return negative ? `-${major}` : major
}

export function formatRawMinor(value: string, scale: number, style: string = "space"): string {
  const [integer, fraction] = rawMinorToMajor(value, scale).split(".")
  const sign = integer.startsWith("-") ? "-" : ""
  const digits = sign ? integer.slice(1) : integer
  const group = style === "comma" ? "," : "\u00a0"
  const grouped = style === "none" ? digits : digits.replace(/\B(?=(\d{3})+(?!\d))/g, group)
  return `${sign}${grouped}${fraction === undefined ? "" : `${style === "comma" ? "." : ","}${fraction}`}`
}

// Independent precision/rounding, unaffected by other widgets' Decimal settings.
export const MoneyDecimal = Decimal.clone({ precision: 80, rounding: Decimal.ROUND_HALF_UP })
