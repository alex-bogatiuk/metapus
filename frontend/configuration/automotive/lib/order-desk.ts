import { useCallback, useEffect, useState } from "react"
import { z } from "zod"
import { processingsApi } from "@/lib/api/processings"
import type { JsonObject } from "@/lib/json-value"

export const ORDER_DESK_KEY = "order_desk"

const allocationSchema = z.object({
  supplierOrderId: z.string(),
  supplierOrderNumber: z.string(),
  version: z.number(),
  posted: z.boolean(),
  status: z.string(),
  supplierId: z.string(),
  supplierName: z.string().optional(),
  supplierLineId: z.string(),
  supplierLineCode: z.number(),
  quantity: z.number(),
  refused: z.number(),
  cancelled: z.number(),
  awaited: z.number(),
  received: z.number(),
  externalNumber: z.string().optional(),
  expectedDate: z.string().optional(),
  supplierStatus: z.string().optional(),
  supplierStatusLabel: z.string().optional(),
  substituteArticle: z.string().optional(),
  refusalReason: z.string().optional(),
})

const pickBinSchema = z.object({
  binId: z.string().optional(),
  binCode: z.string().optional(),
  binName: z.string(),
  zone: z.string().optional(),
  zoneLabel: z.string().optional(),
  location: z.string().optional(),
  barcode: z.string().optional(),
  quantity: z.number(),
})

const rowSchema = z.object({
  customerOrderId: z.string(),
  customerOrderNumber: z.string(),
  customerOrderDate: z.string(),
  customerOrderVersion: z.number(),
  organizationId: z.string(),
  warehouseId: z.string(),
  warehouseName: z.string().optional(),
  customerId: z.string(),
  customerName: z.string().optional(),
  vehicleDisplay: z.string().optional(),
  orderReadiness: z.enum(["waiting", "partial", "ready", "shipped"]),
  orderReadinessLabel: z.string(),

  lineId: z.string(),
  lineNo: z.number(),
  lineCode: z.number(),
  itemId: z.string(),
  itemName: z.string(),
  brandName: z.string().optional(),
  article: z.string().optional(),
  requestedArticle: z.string().optional(),
  originLineCode: z.number().optional(),
  fitmentChecked: z.boolean(),
  unit: z.string().optional(),
  price: z.string().optional(),
  currencyCode: z.string().optional(),

  ordered: z.number(),
  shipped: z.number(),
  awaited: z.number(),
  reserved: z.number(),
  placed: z.number(),
  received: z.number(),
  lacking: z.number(),
  readiness: z.enum(["needs_order", "partial_supply", "in_supply", "partial_ready", "ready", "shipped"]),
  readinessLabel: z.string(),

  lastStatus: z.string().optional(),
  lastStatusCode: z.string().optional(),
  lastEventAt: z.string().optional(),
  lastReason: z.string().optional(),
  externalNumber: z.string().optional(),
  expectedDate: z.string().optional(),
  allocations: z.array(allocationSchema),
  pickBins: z.array(pickBinSchema),
})

export const boardSchema = z.object({
  binsEnabled: z.boolean(),
  summary: z.object({
    total: z.number(),
    needsOrder: z.number(),
    inSupply: z.number(),
    ready: z.number(),
    refused: z.number(),
    shipped: z.number(),
  }),
  rows: z.array(rowSchema),
})

const historyEntrySchema = z.object({
  period: z.string(),
  orderLine: z.string(),
  status: z.string(),
  statusLabel: z.string(),
  supplierOrderId: z.string().optional(),
  supplierOrderNumber: z.string().optional(),
  supplierLine: z.string().optional(),
  externalNumber: z.string().optional(),
  expectedDate: z.string().optional(),
  originalArticle: z.string().optional(),
  substituteArticle: z.string().optional(),
  itemId: z.string().optional(),
  itemName: z.string().optional(),
  refusalReason: z.string().optional(),
  author: z.string().optional(),
})

export const historySchema = z.object({
  entries: z.array(historyEntrySchema),
})

export const pickIssuePlanSchema = z.object({
  customerOrderId: z.string(),
  customerOrderNumber: z.string(),
  warehouseId: z.string(),
  binsEnabled: z.boolean(),
  lines: z.array(z.object({
    orderLine: z.number(),
    itemId: z.string(),
    itemName: z.string(),
    article: z.string().optional(),
    requestedArticle: z.string().optional(),
    quantity: z.number(),
    fromReserve: z.number(),
    binId: z.string().optional(),
    binName: z.string().optional(),
    zoneLabel: z.string().optional(),
    location: z.string().optional(),
  })),
})

export const createIssueResultSchema = z.object({
  goodsIssueId: z.string(),
  number: z.string(),
})

export type OrderDeskBoard = z.infer<typeof boardSchema>
export type OrderDeskRow = z.infer<typeof rowSchema>
export type SupplierAllocation = z.infer<typeof allocationSchema>
export type OrderLineHistoryEntry = z.infer<typeof historyEntrySchema>
export type PickIssuePlan = z.infer<typeof pickIssuePlanSchema>

export interface OrderDeskFilters {
  organizationId: string
  warehouseId: string
  customerId: string
  customerOrderId: string
  supplierId: string
  readiness: string
  query: string
  includeClosed: boolean
}

export const defaultOrderDeskFilters: OrderDeskFilters = {
  organizationId: "",
  warehouseId: "",
  customerId: "",
  customerOrderId: "",
  supplierId: "",
  readiness: "",
  query: "",
  includeClosed: false,
}

export function formatQty(raw: number): string {
  return raw.toLocaleString("ru-RU", { maximumFractionDigits: 4 })
}

export function parseQtyInput(input: string): number {
  const cleaned = input.replace(",", ".").trim()
  const num = Number(cleaned)
  if (!Number.isFinite(num) || num <= 0) return 0
  return Math.round(num * 10000) / 10000
}

function buildFilterParams(f: OrderDeskFilters): JsonObject {
  const params: JsonObject = {}
  if (f.organizationId) params.organizationId = f.organizationId
  if (f.warehouseId) params.warehouseId = f.warehouseId
  if (f.customerId) params.customerId = f.customerId
  if (f.customerOrderId) params.customerOrderId = f.customerOrderId
  if (f.supplierId) params.supplierId = f.supplierId
  if (f.readiness) params.readiness = f.readiness
  if (f.query.trim()) params.query = f.query.trim()
  if (f.includeClosed) params.includeClosed = true
  return params
}

export function useOrderDesk(initialFilters?: Partial<OrderDeskFilters>) {
  const [filters, setFilters] = useState<OrderDeskFilters>({ ...defaultOrderDeskFilters, ...initialFilters })
  const [board, setBoard] = useState<OrderDeskBoard | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)

  const load = useCallback(async (current: OrderDeskFilters) => {
    setLoading(true)
    setError(null)
    try {
      const res = await processingsApi.preview(ORDER_DESK_KEY, "board", buildFilterParams(current))
      setBoard(boardSchema.parse(res.data))
    } catch (err) {
      setError(err instanceof Error ? err.message : "Не удалось загрузить стол заказов")
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    void load(filters)
  }, [filters, load])

  const refresh = useCallback(() => load(filters), [filters, load])

  return { filters, setFilters, board, loading, error, refresh }
}

export async function loadOrderLineHistory(customerOrderId: string, orderLine: number): Promise<OrderLineHistoryEntry[]> {
  const res = await processingsApi.preview(ORDER_DESK_KEY, "history", { customerOrderId, orderLine })
  return historySchema.parse(res.data).entries
}

export async function previewOrderIssue(customerOrderId: string, onlyReady: boolean): Promise<PickIssuePlan> {
  const res = await processingsApi.preview(ORDER_DESK_KEY, "pick_issue", { customerOrderId, onlyReady })
  return pickIssuePlanSchema.parse(res.data)
}

export async function previewOrderLabels(params: JsonObject): Promise<{ message: string; page: string }> {
  const res = await processingsApi.preview(ORDER_DESK_KEY, "labels", params)
  return { message: res.message ?? "Этикетки заказов", page: res.page ?? "" }
}

export async function runOrderDeskCommand(command: string, params: JsonObject) {
  return processingsApi.run(ORDER_DESK_KEY, command, params)
}
