/**
 * Loading a supplier's price list (docs/automotive/price-lists.md): the
 * parameters the form edits, how the file's headers suggest their columns,
 * and the report a check or a load leaves.
 */
import { z } from "zod"
import type { JsonObject, JsonValue } from "@/lib/json-value"

export const PRICE_LIST_KEY = "load_price_list"

/** What a column of the file may hold, in the order the form asks, with the headers suppliers use. */
export const COLUMNS = [
  { name: "articleColumn", required: true, header: /артикул|каталожн|код детали|номер детали|^арт|article|part.?(no|number)|^oem|^sku/i },
  { name: "brandColumn", required: false, header: /бренд|бр[еэ]нд|производител|изготовител|марка|brand|manufacturer|maker|vendor/i },
  { name: "nameColumn", required: false, header: /наименован|назван|описан|номенклатур|товар|name|description|title/i },
  { name: "priceColumn", required: true, header: /цена|стоимость|прайс|price|cost/i },
  { name: "stockColumn", required: false, header: /остат|налич|кол-?во|количеств|склад|stock|quantity|qty|available/i },
  { name: "deliveryColumn", required: false, header: /срок|дн[иейя]|доставк|поставк|delivery|days|lead/i },
  { name: "multiplicityColumn", required: false, header: /кратн|упаков|мин.*(парт|кол)|multipl|pack|moq/i },
  { name: "probabilityColumn", required: false, header: /вероятн|надежн|надёжн|probab|reliab/i },
] as const

const sampleSchema = z.object({ fileName: z.string(), headers: z.array(z.string()), rows: z.array(z.array(z.string())).nullable() })
export type PriceListSample = z.infer<typeof sampleSchema>

export function priceListSample(data: JsonValue | undefined): PriceListSample | undefined {
  return sampleSchema.safeParse(data).data
}

const text = (value: JsonValue | undefined) => (typeof value === "string" ? value : "")

/**
 * The columns for these headers: what the user has chosen stays while the file
 * has it, the rest is suggested. A header is taken once, by the first column
 * it fits.
 */
export function mapColumns(values: JsonObject, headers: string[]): JsonObject {
  const mapping: JsonObject = {}
  const free = new Set(headers)
  for (const { name } of COLUMNS) {
    const chosen = text(values[name])
    mapping[name] = free.delete(chosen) ? chosen : ""
  }
  for (const { name, header } of COLUMNS) {
    if (mapping[name] || (name === "brandColumn" && values.brandId)) continue
    const found = headers.find((item) => free.has(item) && header.test(item.trim()))
    if (!found) continue
    free.delete(found)
    mapping[name] = found
  }
  return mapping
}

/** What the form still lacks to check the price list. */
export function missingParameters(values: JsonObject): string[] {
  const missing: string[] = []
  if (!values.supplierId) missing.push("поставщика")
  if (!values.currencyId) missing.push("валюту")
  if (!values.articleColumn) missing.push("колонку артикула")
  if (!values.priceColumn) missing.push("колонку цены")
  if (!values.brandColumn && !values.brandId) missing.push("колонку бренда или один бренд на весь прайс")
  return missing
}

/** The parameters as the server takes them: a brand column excludes the brand of the whole list, an empty rate is none. */
export function priceListParams(values: JsonObject): JsonObject {
  return {
    ...values,
    brandId: values.brandColumn ? null : (values.brandId ?? null),
    rate: text(values.rate).trim() || null,
    deliveryDays: Number(values.deliveryDays) || 0,
    maxChange: Number(values.maxChange) || 0,
    brands: brandDecisions(values.brands),
  }
}

const decisionSchema = z.object({ name: z.string(), brandId: z.string().nullable(), create: z.boolean() })
/** What an unknown spelling is: a new brand, or another way to write brandId. */
export type BrandDecision = z.infer<typeof decisionSchema>

export function brandDecisions(value: JsonValue | undefined): BrandDecision[] {
  return z.array(decisionSchema).safeParse(value).data ?? []
}

/** A decision to use an existing brand is complete once the brand is chosen. */
export function decided(decision: BrandDecision): boolean {
  return decision.create || !!decision.brandId
}

const count = z.number().int()
const reportSchema = z.object({
  lines: count, added: count, changed: count, same: count, removed: count, held: count, skipped: count, unbranded: count, recurrency: count,
  brands: z.array(z.object({ name: z.string(), lines: count, example: z.string() })).nullable().transform((rows) => rows ?? []),
  brandCount: count,
  deviations: z.array(z.object({
    line: count, article: z.string(), brand: z.string(), name: z.string(), oldPrice: z.union([z.string(), count]).transform(String), newPrice: z.union([z.string(), count]).transform(String),
  })).nullable().transform((rows) => rows ?? []),
  deviationCount: count,
  currency: z.string(), decimalPlaces: count,
  rate: z.string().optional(), documentId: z.string().optional(), documentNumber: z.string().optional(),
})
export type PriceListReport = z.infer<typeof reportSchema>

export function priceListReport(data: JsonValue | undefined): PriceListReport | undefined {
  return reportSchema.safeParse(data).data
}

/** How far a price moved, in percent of the old one: "+25 %". */
export function priceChange(oldPrice: string, newPrice: string): string {
  const old = BigInt(oldPrice)
  if (old === BigInt(0)) return ""
  const percent = Number(((BigInt(newPrice) - old) * BigInt(1000)) / old) / 10
  return `${percent > 0 ? "+" : ""}${percent.toLocaleString("ru-RU")} %`
}
