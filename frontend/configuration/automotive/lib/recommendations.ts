import useSWR from "swr"
import { z } from "zod"
import { processingsApi } from "@/lib/api/processings"
import { getSessionGeneration } from "@/lib/auth-scope"
import { isRow } from "@/lib/http-contracts"
import type { JsonObject, JsonValue } from "@/lib/json-value"
import { newRowKey, ROW_KEY } from "@/lib/table-part-rows"

export const RECOMMENDATIONS_KEY = "car_recommendations"

const link = z.object({ label: z.string(), url: z.string().optional() })
const recommendation = z.object({
  id: z.string().uuid(), state: z.enum(["actual", "offered", "agreed", "done", "declined"]), stateLabel: z.string(),
  vehicle: link.optional(), reasonId: z.string().uuid().optional(), reason: z.string().default(""),
  itemId: z.string().uuid().optional(), item: z.string().default(""), description: z.string().default(""),
  quantity: z.number(), done: z.number(), urgent: z.boolean(), since: z.string(), source: link, document: link.optional(),
  refusalReason: z.string().default(""), comment: z.string().default(""), taken: z.boolean(), offerable: z.boolean(),
  remindOn: z.string().nullable().optional(),
})
const list = z.object({ rows: z.array(recommendation), more: z.boolean(), carKnown: z.boolean() })
const history = z.object({ rows: z.array(z.object({
  at: z.string().datetime({ offset: true }), actor: z.string().default(""), manual: z.boolean(), state: z.string(), done: z.number(),
  document: link.optional(), refusalReason: z.string().default(""), comment: z.string().default(""),
})) })

export type Recommendation = z.infer<typeof recommendation>
export type RecommendationLink = z.infer<typeof link>

/** The filter without what is not chosen: the server refuses an empty reference or date. */
export function recommendationParams(filter: JsonObject): JsonObject {
  return Object.fromEntries(Object.entries(filter).filter(([, value]) => value !== null && value !== "" && value !== false && value !== undefined))
}

/** The recommendations by a filter; a null filter reads nothing. The revision is the version of the document they are shown in. */
export function useRecommendations(filter: JsonObject | null, revision?: JsonValue) {
  const params = filter && recommendationParams(filter)
  return useSWR(params && [getSessionGeneration(), RECOMMENDATIONS_KEY, "list", params, revision ?? null],
    async () => list.parse((await processingsApi.preview(RECOMMENDATIONS_KEY, "list", params!)).data), { shouldRetryOnError: false, keepPreviousData: true })
}

export function useRecommendationHistory(id: string | undefined) {
  return useSWR(id ? [getSessionGeneration(), RECOMMENDATIONS_KEY, "history", id] : null,
    async () => history.parse((await processingsApi.preview(RECOMMENDATIONS_KEY, "history", { recommendationId: id! })).data), { shouldRetryOnError: false })
}

/** What is suggested, in one line. */
export function recommendationText(row: Pick<Recommendation, "item" | "reason" | "description">): string {
  return [row.item, row.reason, row.description].filter(Boolean).join(" · ") || "Нет доступа к содержанию"
}

export const rowsOf = (value: JsonValue | undefined): JsonObject[] => Array.isArray(value) ? value.filter(isRow) : []

/** The recommendations the lines and the reasons of a request carry out. */
export function takenRecommendations(request: JsonObject): Set<string> {
  return new Set([...rowsOf(request.lines), ...rowsOf(request.reasons)].flatMap(row => typeof row.recommendationId === "string" ? [row.recommendationId] : []))
}

/** The code of a removed reason is not given to another one in the same edit. */
function nextCode(...requests: JsonObject[]): number {
  return 1 + Math.max(0, ...requests.flatMap(request => rowsOf(request.reasons)).map(reason => Number(reason.reasonCode) || 0))
}

/**
 * Puts recommendations into the estimate: one with an item becomes a line of
 * the chosen reason, one without it becomes a reason itself. With no reason
 * chosen each of them gets its own.
 */
export function offerRows(chosen: readonly Recommendation[], reasonCode: number | null, saved: JsonObject, draft: JsonObject): Record<"reasons" | "lines", JsonObject[]> {
  let code = nextCode(saved, draft)
  const reasons: JsonObject[] = []
  const lines: JsonObject[] = []
  for (const row of chosen) {
    let target = reasonCode
    if (!row.itemId || target === null) {
      target = code++
      reasons.push({
        [ROW_KEY]: newRowKey(), reasonCode: target, source: "recommendation", complaint: row.description || (row.reasonId ? "" : row.item || "Рекомендация"),
        ...(row.reasonId ? { reasonId: row.reasonId, reason: { id: row.reasonId, name: row.reason } } : {}),
        ...(row.itemId ? {} : { recommendationId: row.id }),
      })
    }
    if (row.itemId) {
      lines.push({
        [ROW_KEY]: newRowKey(), reasonCode: target, itemId: row.itemId, item: { id: row.itemId, name: row.item }, decision: "pending",
        quantity: row.quantity > row.done ? Number((row.quantity - row.done).toFixed(4)) : 1, price: "0", recommendationId: row.id,
      })
    }
  }
  return { reasons, lines }
}

/** The stored lines with an item that the draft no longer has. */
export function removedLines(saved: JsonObject, draft: JsonObject, part: string): JsonObject[] {
  const left = new Set(rowsOf(draft[part]).map(row => row.lineId))
  return rowsOf(saved[part]).filter(row => typeof row.itemId === "string" && !left.has(row.lineId))
}
